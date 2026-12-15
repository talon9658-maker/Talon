package storage

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"talon/internal/market"
	"testing"
	"time"
)

func TestRotationKeepsManualPinnedAndNewestVerified(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(ctx, filepath.Join(dir, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	manual, _, err := store.CreateBackup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pinned, _, err := store.createBackup(ctx, base.AddDate(0, 0, -9), true, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backups", pinned, "KEEP"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	var expired string
	for offset := 8; offset > 0; offset-- {
		name, _, err := store.createBackup(ctx, base.AddDate(0, 0, -offset), true, true)
		if err != nil {
			t.Fatal(err)
		}
		if offset == 7 {
			expired = name
		}
	}
	result, err := store.RotateBackups(ctx, base)
	if err != nil || result.Created == "" {
		t.Fatalf("rotation %+v: %v", result, err)
	}
	for _, name := range []string{manual, pinned, result.Created} {
		if _, err := os.Stat(filepath.Join(dir, "backups", name, "talon.db")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "backups", expired)); !os.IsNotExist(err) {
		t.Fatalf("old automatic backup retained: %v", err)
	}
	second, err := store.RotateBackups(ctx, base.Add(time.Hour))
	if err != nil || second.Created != "" || second.Removed != 0 {
		t.Fatalf("duplicate daily snapshot %+v: %v", second, err)
	}
}

func TestArchiveRecoveryPreservesRegisteredFilesAndQuarantinesOrphans(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := Open(ctx, filepath.Join(dir, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	clock := time.Now().Truncate(time.Minute).Add(-time.Hour)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, clock); err != nil {
		t.Fatal(err)
	}
	bar := market.Bar{OpenAt: clock.UnixMilli(), AvailableAt: clock.Add(time.Minute).UnixMilli(), Open: "1", High: "2", Low: "1", Close: "2", BaseVolume: "1", QuoteVolume: "2", Closed: true}
	if err := store.SaveBars(ctx, 1, 60000, []market.Bar{bar}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.archiveBars(ctx, clock.Add(time.Minute), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	var original string
	if err := store.db.QueryRow(`SELECT path FROM bar_partition`).Scan(&original); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "market-bars")
	for _, name := range []string{"2026-12-14-60000-" + rand.Text() + ".parquet.pending", "2026-12-14-60000-" + rand.Text() + ".parquet", "my-notes.txt"} {
		if err := os.WriteFile(filepath.Join(archive, name), []byte("sentinel"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := store.RecoverArchive(ctx)
	if err != nil || result.Quarantined != 2 || result.Missing != 0 {
		t.Fatalf("recovery %+v: %v", result, err)
	}
	rows, err := store.Bars(ctx, 1, 60000, bar.OpenAt, bar.OpenAt+60000)
	if err != nil || len(rows) != 1 || rows[0] != bar {
		t.Fatalf("registered archive %+v: %v", rows, err)
	}
	if _, err := os.Stat(filepath.Join(archive, "my-notes.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(original))); err != nil {
		t.Fatal(err)
	}
	result, err = store.RecoverArchive(ctx)
	if err != nil || result.Missing != 1 || result.Quarantined != 0 {
		t.Fatalf("missing archive %+v: %v", result, err)
	}
}
