package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
)

func TestAnomalyFollowupFreezesOnlyVisiblePostTriggerSamples(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const minute = int64(60000)
	start := time.Now().Truncate(time.Minute).Add(-10 * time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Perpetual, []market.Listing{listing}, time.UnixMilli(start)); err != nil {
		t.Fatal(err)
	}
	for _, at := range []int64{start - minute + 20000, start + 20000} {
		if err := store.ApplyAnomalies(ctx, 1, []market.AnomalyCandidate{{Kind: "price_up", Value: 0.05, Threshold: 0.03, Active: true, ObservedAt: at, AvailableAt: at}}); err != nil {
			t.Fatal(err)
		}
	}
	due, seal := start+6*minute, start+7*minute
	for offset := int64(0); offset <= 5; offset++ {
		open := start + offset*minute
		bar := market.Bar{OpenAt: open, AvailableAt: open + minute, Closed: true, Open: "100", Close: "105", High: "110", Low: "95", BaseVolume: "10", QuoteVolume: "1000"}
		if offset == 0 {
			bar.Close = "99"
		}
		if err := store.SaveBars(ctx, 1, minute, []market.Bar{bar}); err != nil {
			t.Fatal(err)
		}
		if offset == 0 {
			continue
		}
		trade := market.TradeMinute{OpenAt: open, AvailableAt: open + minute, Status: "OK", Buy: "105", Sell: "0", Net: "105", BaseVolume: "1", BinWidth: "10", ProfileStatus: "OK", Bins: []market.PriceBin{{Index: 10, Amount: "1"}}}
		if offset == 1 {
			trade.AvailableAt = seal + 1
		}
		if err := store.SaveTradeMinute(ctx, 1, trade); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveDerivative(ctx, 1, market.DerivativeSample{ObservedAt: due - 2000, AvailableAt: due + 1000, OpenInterest: "123", FundingRate: "0.002", FundingObservedAt: due - 2000}, 0); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDerivative(ctx, 1, market.DerivativeSample{ObservedAt: due + 2000, AvailableAt: due + 2500, OpenInterest: "900"}, 0); err != nil {
		t.Fatal(err)
	}
	before, err := store.AnomalyFollowup(ctx, 1, seal-1)
	if err != nil || before.Status != "pending" || before.From != start+minute || before.To != due || before.AsOf != seal {
		t.Fatalf("follow-up alignment %+v %v", before, err)
	}
	if err := store.CaptureAnomalyFollowups(ctx, time.UnixMilli(seal-1)); err != nil {
		t.Fatal(err)
	}
	depth := market.NewDepthCache()
	depth.Set(1, market.DepthView{Status: "OK", AvailableAt: seal - 10, ObservedAt: seal - 20, Spread: .003})
	store.AttachDepthCache(depth)
	paused, err := store.SetResearchPaused(ctx, true, 0, time.UnixMilli(seal-1))
	if err != nil || !paused.Paused {
		t.Fatalf("pause: %+v %v", paused, err)
	}
	if err := store.CaptureAnomalyFollowups(ctx, time.UnixMilli(seal)); err != nil {
		t.Fatal(err)
	}
	if result, err := store.AnomalyFollowup(ctx, 1, seal); err != nil || result.Status != "awaiting_capture" {
		t.Fatalf("optional followup captured during pause: %+v %v", result, err)
	}
	if _, err := store.SetResearchPaused(ctx, false, paused.Revision, time.UnixMilli(seal)); err != nil {
		t.Fatal(err)
	}
	if err := store.CaptureAnomalyFollowups(ctx, time.UnixMilli(seal)); err != nil {
		t.Fatal(err)
	}
	frozen, err := store.AnomalyFollowup(ctx, 1, seal+minute)
	if err != nil || frozen.Status != "sealed" || frozen.BarCoverage != 5 || frozen.FirstOpen != "100" || frozen.LastClose != "105" || frozen.TradeCoverage != 4 || frozen.TradeNet != "" || frozen.POC != nil || frozen.OIQuantity != "123" || frozen.OIAt != due-2000 || frozen.Depth == nil || frozen.Depth.Spread != .003 {
		t.Fatalf("incorrect bounded snapshot: %+v %v", frozen, err)
	}
	depth.Set(1, market.DepthView{Status: "OK", AvailableAt: seal + minute, ObservedAt: seal + minute, Spread: .1})
	if err := store.CaptureAnomalyFollowups(ctx, time.UnixMilli(seal+minute)); err != nil {
		t.Fatal(err)
	}
	again, err := store.AnomalyFollowup(ctx, 1, seal+2*minute)
	if err != nil || again.TradeCoverage != 4 || again.Depth == nil || again.Depth.Spread != .003 {
		t.Fatalf("late data rewrote evidence %+v %v", again, err)
	}
	if err := store.PruneAnomalyFollowups(ctx, time.UnixMilli(seal+30*followupDay)); err != nil {
		t.Fatal(err)
	}
	if trimmed, err := store.AnomalyFollowup(ctx, 1, seal+30*followupDay); err != nil || trimmed.Status != "not_recorded" {
		t.Fatalf("optional snapshot not reclaimed: %+v %v", trimmed, err)
	}
	if before, err := store.AnomalyAnalysis(ctx, 1); err != nil || before.DepthStatus == "" {
		t.Fatalf("pruning removed trigger evidence: %+v %v", before, err)
	}
}
