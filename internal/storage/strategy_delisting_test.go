package storage

import (
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/strategy"
)

func TestTrackReportsKnownDelistingWithoutFillingTheTerminalPrice(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	const minute int64 = 60000
	cutoff := time.Now().Truncate(time.Hour).Add(-3 * time.Hour).UnixMilli()
	delistedAt := cutoff + 8*minute
	target := market.Listing{AssetKey: "binance:ALT", Ticker: "ALT", Symbol: "ALTUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	btc := target
	btc.AssetKey, btc.Ticker, btc.Symbol = "binance:BTC", "BTC", "BTCUSDT"
	saveCatalog := func(at int64, rows ...market.Listing) {
		t.Helper()
		if err := store.SaveCatalog(ctx, "binance", market.Spot, rows, time.UnixMilli(at)); err != nil {
			t.Fatal(err)
		}
	}
	saveCatalog(cutoff-1, target, btc)
	tree := strategy.Templates()[0].Tree
	rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "下架验证", Tree: &tree}, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	rule, err = store.ChangeStrategy(ctx, 1, RuleChange{Revision: rule.Revision, State: "observation"}, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", cutoff, cutoff+20000, minute, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
		t.Fatal(err)
	}
	bar := func(open int64, close string) market.Bar {
		return market.Bar{OpenAt: open, AvailableAt: open + minute, Closed: true, Open: "100", High: "130", Low: "90", Close: close, BaseVolume: "1", QuoteVolume: "100"}
	}
	if err := store.SaveBars(ctx, 1, minute, []market.Bar{bar(cutoff-minute, "100"), bar(cutoff+4*minute, "110"), bar(cutoff+6*minute, "120")}); err != nil {
		t.Fatal(err)
	}
	saveCatalog(cutoff+7*minute, btc)
	target.Status = "DELISTED"
	saveCatalog(delistedAt, target, btc)
	saveCatalog(cutoff+9*minute, target, btc)
	target.Status = "TRADING"
	saveCatalog(cutoff+30*minute, target, btc)
	tasks, err := store.DueTracksWithGrace(ctx, cutoff+61*minute, 7)
	if err != nil || len(tasks) != 3 {
		t.Fatalf("expected 5m, 15m and 1h tasks: %+v %v", tasks, err)
	}
	for _, task := range tasks {
		if err := store.FinishTrack(ctx, task, task.Due+minute); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.StrategyTracks(ctx, 1)
	if err != nil || len(rows) != 7 {
		t.Fatalf("track results: %+v %v", rows, err)
	}
	if rows[0].Return != "0.100000000000" || rows[0].DelistedAt != nil {
		t.Fatalf("delisting erased earlier valid result: %+v", rows[0])
	}
	if rows[1].Status != "missing" || rows[1].Return != "" || rows[1].EndPrice != "" || rows[1].DelistedAt == nil || *rows[1].DelistedAt != delistedAt {
		t.Fatalf("missing endpoint was filled or delisting not recorded: %+v", rows[1])
	}
	if rows[2].ReturnIssue != "endpoint_missing" || rows[2].DelistedAt != nil {
		t.Fatalf("an old delisting should not explain an endpoint after resumption: %+v", rows[2])
	}
	review, err := store.StrategyReview(ctx, time.Now().UnixMilli())
	if err != nil || len(review) != 7 || review[1].Delisted != 1 || review[1].Missing != 1 || review[1].ReturnCount != 0 || review[2].Delisted != 0 {
		t.Fatalf("delisting counts in review: %+v %v", review, err)
	}
}
