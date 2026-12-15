package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
)

func TestAnomalyConfirmationRecoveryAndCooldown(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	depth := market.NewDepthCache()
	store.AttachDepthCache(depth)
	observe := func(minute int, active bool) {
		t.Helper()
		at := now.Add(time.Duration(minute) * time.Minute).UnixMilli()
		value := 0.01
		if active {
			value = 0.05
		}
		if err := store.ApplyAnomalies(ctx, 1, []market.AnomalyCandidate{{Kind: "price_up", ObservedAt: at, AvailableAt: at, Value: value, Threshold: 0.03, Active: active, Recovered: !active}}); err != nil {
			t.Fatal(err)
		}
	}
	count := func(expected int) {
		t.Helper()
		rows, err := store.Anomalies(ctx, 100)
		if err != nil || len(rows) != expected {
			t.Fatalf("expected %d events, got %+v: %v", expected, rows, err)
		}
	}
	observe(0, true)
	observe(0, true)
	observe(2, true)
	count(0)
	stamp := now.Add(3 * time.Minute).UnixMilli()
	depth.Set(1, market.DepthView{Status: "OK", ObservedAt: stamp - 300, AvailableAt: stamp - 100, Mid: 101, Spread: 0.002})
	observe(3, true)
	observe(4, true)
	count(1)
	depth.Set(1, market.DepthView{Status: "OK", ObservedAt: stamp + 100, AvailableAt: stamp + 150, Mid: 200})
	frozen, err := store.AnomalyAnalysis(ctx, 1)
	if err != nil || frozen.Depth == nil || frozen.Depth.Mid != 101 {
		t.Fatalf("frozen evidence changed with live cache: %+v %v", frozen, err)
	}
	observe(5, false)
	count(2)
	observe(6, true)
	observe(7, true)
	count(2)
	observe(33, true)
	observe(34, true)
	count(3)
	pool, err := store.MonitorPool(ctx, now.Add(35*time.Minute).UnixMilli())
	if err != nil || len(pool) != 1 || pool[0].Assigned != 2 {
		t.Fatalf("anomaly did not create monitor lease: %+v %v", pool, err)
	}
	if err := store.SetMonitorLock(ctx, 1, 4, now.Add(36*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	pool, err = store.MonitorPool(ctx, now.Add(4*time.Hour).UnixMilli())
	if err != nil || len(pool) != 1 || pool[0].Assigned != 4 || len(pool[0].Sources) != 1 || pool[0].Sources[0] != "manual" {
		t.Fatalf("expiry or manual lock: %+v %v", pool, err)
	}
}

func TestAnomalyAlertInsertFailureRollsBackTriggerAndPromotion(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().Truncate(time.Minute)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	candidate := market.AnomalyCandidate{Kind: "price_down", ObservedAt: now.UnixMilli(), AvailableAt: now.UnixMilli(), Value: -.04, Threshold: .03, Active: true}
	if err := store.ApplyAnomalies(ctx, 1, []market.AnomalyCandidate{candidate}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `CREATE TRIGGER test_fail_station_alert BEFORE INSERT ON anomaly_station_alert BEGIN SELECT RAISE(ABORT,'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	candidate.ObservedAt += 60000
	candidate.AvailableAt += 60000
	if err := store.ApplyAnomalies(ctx, 1, []market.AnomalyCandidate{candidate}); err == nil {
		t.Fatal("injected alert write failure did not fail transaction")
	}
	if events, err := store.Anomalies(ctx, 5); err != nil || len(events) != 0 {
		t.Fatalf("failed alert left an event: %+v %v", events, err)
	}
	if pool, err := store.MonitorPool(ctx, now.Add(time.Minute).UnixMilli()); err != nil || len(pool) != 0 {
		t.Fatalf("failed alert promoted an instrument: %+v %v", pool, err)
	}
	if _, err := store.db.ExecContext(ctx, `DROP TRIGGER test_fail_station_alert`); err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyAnomalies(ctx, 1, []market.AnomalyCandidate{candidate}); err != nil {
		t.Fatal(err)
	}
	if alerts, err := store.AnomalyAlertPage(ctx, 0, 5); err != nil || len(alerts) != 1 || alerts[0].Severity != "P2" || alerts[0].Direction != "down" {
		t.Fatalf("retry did not produce exactly one alert: %+v %v", alerts, err)
	}
}
