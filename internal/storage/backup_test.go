package storage

import (
	"context"
	"os"
	"path/filepath"
	"talon/internal/market"
	"testing"
	"time"
)

func TestBackupRestoresCatalogAndReferencedParquet(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(ctx, filepath.Join(dir, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	start := time.Now().UTC().Truncate(time.Minute).Add(-time.Hour).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(start)); err != nil {
		t.Fatal(err)
	}
	bar := market.Bar{OpenAt: start, AvailableAt: start + 60000, Open: "100", Close: "101", High: "102", Low: "99", BaseVolume: "2", QuoteVolume: "200", Closed: true}
	if err := store.SaveBars(ctx, 1, 60000, []market.Bar{bar}); err != nil {
		t.Fatal(err)
	}
	if count, err := store.archiveBars(ctx, time.UnixMilli(start+60000), func() error { return nil }); err != nil || count != 1 {
		t.Fatalf("archive %d: %v", count, err)
	}
	name, manifest, err := store.CreateBackup(ctx)
	if err != nil || len(manifest.Files) != 2 {
		t.Fatalf("backup: %+v %v", manifest, err)
	}
	backup := filepath.Join(dir, "backups", name)
	restored := filepath.Join(t.TempDir(), "recovered")
	if err := RestoreBackup(ctx, backup, restored); err != nil {
		t.Fatal(err)
	}
	copy, err := Open(ctx, filepath.Join(restored, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	rows, err := copy.Bars(ctx, 1, 60000, start, start+60000)
	if err != nil || len(rows) != 1 || rows[0] != bar {
		t.Fatalf("restored archive: %+v %v", rows, err)
	}
	if err := RestoreBackup(ctx, backup, restored); err == nil {
		t.Fatal("existing workspace was accepted")
	}
	damaged, err := os.OpenFile(filepath.Join(backup, manifest.Files[1].Name), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := damaged.WriteAt([]byte("BAD!"), 0); err != nil {
		t.Fatal(err)
	}
	if err := damaged.Close(); err != nil {
		t.Fatal(err)
	}
	rejected := filepath.Join(t.TempDir(), "rejected")
	if err := RestoreBackup(ctx, backup, rejected); err == nil {
		t.Fatal("corrupt partition was restored")
	}
	if _, err := os.Stat(rejected); !os.IsNotExist(err) {
		t.Fatalf("damaged backup produced a restore directory: %v", err)
	}
	core, manifest, err := store.CreateBackupWithScope(ctx, true)
	if err != nil || manifest.Scope != "core" || len(manifest.Files) != 1 || manifest.Files[0].Name != "talon.db" {
		t.Fatalf("core snapshot %+v %v", manifest, err)
	}
	coreDestination := filepath.Join(t.TempDir(), "core-data")
	if err := RestoreBackup(ctx, filepath.Join(dir, "backups", core), coreDestination); err != nil {
		t.Fatal(err)
	}
	coreStore, err := Open(ctx, filepath.Join(coreDestination, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer coreStore.Close()
	instruments, err := coreStore.Instruments(ctx, market.Spot, 0, 10)
	if err != nil || len(instruments) != 1 || instruments[0].Symbol != "BTCUSDT" {
		t.Fatalf("core catalog %+v %v", instruments, err)
	}
	rows, err = coreStore.Bars(ctx, 1, 60000, start, start+60000)
	if err != nil || len(rows) != 0 {
		t.Fatalf("core snapshot contained stale archive references %+v %v", rows, err)
	}
}
