package storage

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"talon/internal/market"
)

func TestCatalogAndWatchSurviveReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "市场 #1.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	now := time.Now()
	btc := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	eth := market.Listing{AssetKey: "binance:ETH", Ticker: "ETH", Symbol: "ETHUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	save := func(kind market.Kind, stamp time.Time, rows ...market.Listing) {
		t.Helper()
		if err := store.SaveCatalog(ctx, "binance", kind, rows, stamp); err != nil {
			t.Fatal(err)
		}
	}
	list := func() []market.Instrument {
		t.Helper()
		rows, err := store.Instruments(ctx, "", 0, 50)
		if err != nil || len(rows) != 3 {
			t.Fatalf("directory %v: %v", rows, err)
		}
		return rows
	}
	save(market.Spot, now, btc, eth)
	save(market.Perpetual, now, btc)
	rows := list()
	if rows[0].ID == rows[2].ID || rows[0].AssetID != rows[2].AssetID {
		t.Fatalf("bad market/asset identity: %v", rows)
	}
	watch, err := store.SetWatch(ctx, rows[0].AssetID, true, 0)
	if err != nil || !watch.Watched || watch.Revision != 1 {
		t.Fatalf("watch: %+v %v", watch, err)
	}
	if _, err := store.SetWatch(ctx, rows[0].AssetID, false, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("watch without revision check: %v", err)
	}
	if _, err := store.SetWatch(ctx, rows[1].AssetID, true, 0); err != nil {
		t.Fatal(err)
	}
	first, total, err := store.WatchedSymbols(ctx, market.Spot, 1, 0)
	if err != nil || total != 2 || len(first) != 1 {
		t.Fatalf("first watched quote batch: %v / %d / %v", first, total, err)
	}
	second, nextTotal, err := store.WatchedSymbols(ctx, market.Spot, 1, 1)
	if err != nil || nextTotal != total || len(second) != 1 || second[0] == first[0] {
		t.Fatalf("second watched quote batch did not rotate: %v / %d / %v", second, nextTotal, err)
	}
	btc.Tick = "0.1"
	save(market.Spot, now.Add(time.Second), btc)
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{btc, btc}, now.Add(2*time.Second)); err == nil {
		t.Fatal("accepted a duplicate snapshot")
	}
	save(market.Spot, now.Add(1500*time.Millisecond), btc, eth)
	save(market.Spot, now.Add(3*time.Second), btc)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	rows = list()
	if !rows[0].Watched || !rows[2].Watched || rows[0].RuleVersion != 2 || rows[0].Tick != "0.1" || rows[1].Status != "UNKNOWN" || rows[2].Status != "TRADING" {
		t.Fatalf("lost directory state: %v", rows)
	}
}

func TestMigrationRollback(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	paths, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	scripts := fstest.MapFS{}
	for _, path := range paths {
		body, err := migrations.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		scripts[path] = &fstest.MapFile{Data: body}
	}
	const trial = "migrations/9999_test.sql"
	scripts[trial] = &fstest.MapFile{Data: []byte("CREATE TABLE migration_probe(id INTEGER); INSERT INTO missing_table VALUES(1);")}
	if err := migrate(ctx, store.db, scripts); err == nil {
		t.Fatal("expected bad migration to fail")
	}
	var tables, versions int
	if err := store.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='migration_probe'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT count(*) FROM schema_migration`).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if tables != 0 || versions != len(paths) {
		t.Fatalf("partial migration committed: %d tables, %d versions", tables, versions)
	}
	scripts[trial].Data = []byte("CREATE TABLE migration_probe(id INTEGER);")
	if err := migrate(ctx, store.db, scripts); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, store.db, scripts); err != nil {
		t.Fatal(err)
	}
	scripts["migrations/001_catalog.sql"].Data = []byte("SELECT 1;")
	if err := migrate(ctx, store.db, scripts); err == nil {
		t.Fatal("accepted modified migration history")
	}
}
