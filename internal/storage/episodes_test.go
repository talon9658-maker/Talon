package storage

import (
	"context"
	"path/filepath"
	"talon/internal/market"
	"testing"
	"time"
)

func TestEpisodeGroupsRelatedMarketsAndPreservesRecoveries(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, []market.Listing{listing}, now); err != nil {
			t.Fatal(err)
		}
	}
	observe := func(id int64, side string, value float64, minute int, active bool) {
		t.Helper()
		at := now.Add(time.Duration(minute) * time.Minute).UnixMilli()
		if err := store.ApplyAnomalies(ctx, id, []market.AnomalyCandidate{{Kind: side, ObservedAt: at, AvailableAt: at, Value: value, Threshold: 0.03, Active: active, Recovered: !active}}); err != nil {
			t.Fatal(err)
		}
	}
	observe(1, "price_up", 0.04, 0, true)
	observe(1, "price_up", 0.05, 1, true)
	observe(2, "price_up", 0.06, 1, true)
	observe(2, "price_up", 0.07, 2, true)
	observe(2, "price_down", -0.04, 3, true)
	observe(2, "price_down", -0.05, 4, true)
	observe(1, "price_up", 0.01, 9, false)
	rows, err := store.Episodes(ctx, 30)
	if err != nil || len(rows) != 2 || rows[0].Direction != "down" || rows[1].Direction != "up" || len(rows[1].Members) != 3 || rows[1].Members[2].Phase != "recovered" {
		t.Fatalf("episodes: %+v %v", rows, err)
	}
}
