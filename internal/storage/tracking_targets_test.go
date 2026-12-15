package storage

import (
	"context"
	"path/filepath"
	"talon/internal/market"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestTrackingTargetsKeepBenchmarkAndExpire(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	clock := time.Now().Truncate(time.Minute)
	start := clock.UnixMilli()
	btc := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	eth := btc
	eth.AssetKey, eth.Ticker, eth.Symbol = "binance:ETH", "ETH", "ETHUSDT"
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{btc, eth}, clock); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[0].Tree
	rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "track", Tree: &tree}, start)
	if err != nil {
		t.Fatal(err)
	}
	rule, err = store.ChangeStrategy(ctx, 1, RuleChange{Revision: rule.Revision, State: "observation"}, start)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "2", start, start+20000, 60000, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		at   int64
		want int
	}{{start, 0}, {start + 20000, 2}, {start + int64((6 * 24 * time.Hour).Milliseconds()), 2}, {start + int64((7*24*time.Hour + 2*time.Minute).Milliseconds()), 0}} {
		targets, err := store.TrackingTargets(ctx, market.Spot, sample.at, 5)
		if err != nil || len(targets) != sample.want {
			t.Fatalf("%d: %+v %v", sample.at, targets, err)
		}
		if sample.want == 2 && (targets[0].Symbol != "BTCUSDT" || targets[1].Symbol != "ETHUSDT") {
			t.Fatalf("unexpected tracking subscriptions: %+v", targets)
		}
	}
	perp, err := store.TrackingTargets(ctx, market.Perpetual, start+20000, 5)
	if err != nil || len(perp) != 0 {
		t.Fatalf("subscribed wrong market: %+v %v", perp, err)
	}
}
