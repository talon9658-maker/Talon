package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
)

func TestArchivePreservesHistoryAcrossRestartAndCorrection(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	const step = 60000
	before := time.UnixMilli(start + step)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, before); err != nil {
		t.Fatal(err)
	}
	initial := market.Bar{OpenAt: start, AvailableAt: start + step, Open: "10", High: "13", Low: "9", Close: "11", BaseVolume: "0.125", QuoteVolume: "1.375", Closed: true}
	latest := initial
	latest.Close, latest.AvailableAt = "12", start+2*step
	if err := store.SaveBars(ctx, 1, step, []market.Bar{initial, latest}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.archiveBars(ctx, before, func() error { return ErrArchiveSpace }); !errors.Is(err, ErrArchiveSpace) {
		t.Fatalf("space rejection: %v", err)
	}
	assertLocalRevisions := func(expected int) {
		t.Helper()
		var count int
		if err := store.db.QueryRow(`SELECT count(*) FROM bar_revision`).Scan(&count); err != nil || count != expected {
			t.Fatalf("local revisions %d: %v", count, err)
		}
	}
	assertLocalRevisions(2)
	if _, err := store.db.Exec(`CREATE TRIGGER reject_archive BEFORE INSERT ON bar_partition BEGIN SELECT RAISE(ABORT,'test commit failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.archiveBars(ctx, before, func() error { return nil }); err == nil {
		t.Fatal("expected failed manifest publication")
	}
	assertLocalRevisions(2)
	files, err := os.ReadDir(filepath.Join(filepath.Dir(path), "market-bars"))
	if err != nil || len(files) != 0 {
		t.Fatalf("failed publication left files: %v %v", files, err)
	}
	if _, err := store.db.Exec(`DROP TRIGGER reject_archive`); err != nil {
		t.Fatal(err)
	}
	if count, err := store.archiveBars(ctx, before, func() error { return nil }); err != nil || count != 2 {
		t.Fatalf("archive: %d %v", count, err)
	}
	assertLocalRevisions(0)
	var staging int
	if err := store.db.QueryRow(`SELECT count(*) FROM bar_stage`).Scan(&staging); err != nil || staging != 0 {
		t.Fatalf("staging rows %d: %v", staging, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := store.BarsAsOf(ctx, 1, step, start, start+step, initial.AvailableAt)
	if err != nil || len(rows) != 1 || rows[0] != initial {
		t.Fatalf("prior version: %+v %v", rows, err)
	}
	latest.AvailableAt += step
	if err := store.SaveBars(ctx, 1, step, []market.Bar{latest}); err != nil {
		t.Fatal(err)
	}
	assertLocalRevisions(0)
	latest.Close = "13"
	if err := store.SaveBars(ctx, 1, step, []market.Bar{latest}); err != nil {
		t.Fatal(err)
	}
	rows, err = store.Bars(ctx, 1, step, start, start+step)
	if err != nil || len(rows) != 1 || rows[0] != latest {
		t.Fatalf("latest version: %+v %v", rows, err)
	}
	rollback := latest
	rollback.Close, rollback.AvailableAt = "12", latest.AvailableAt+step
	if err := store.SaveBars(ctx, 1, step, []market.Bar{rollback}); err != nil {
		t.Fatal(err)
	}
	rows, err = store.Bars(ctx, 1, step, start, start+step)
	if err != nil || len(rows) != 1 || rows[0] != rollback {
		t.Fatalf("reversion to an earlier price: %+v %v", rows, err)
	}
	if count, err := store.archiveBars(ctx, before, func() error { return nil }); err != nil || count != 2 {
		t.Fatalf("archive correction: %d %v", count, err)
	}
	if count, err := store.archiveBars(ctx, before, func() error { return nil }); err != nil || count != 0 {
		t.Fatalf("repeated archive: %d %v", count, err)
	}
	var fragment string
	if err := store.db.QueryRow(`SELECT path FROM bar_partition ORDER BY id LIMIT 1`).Scan(&fragment); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filepath.Join(filepath.Dir(path), filepath.FromSlash(fragment)), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt([]byte("FAIL"), 0); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Bars(ctx, 1, step, start, start+step); err == nil {
		t.Fatal("corrupt archive was accepted")
	}
}
