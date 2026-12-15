package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
)

func TestMarketBreadthRequiresCoverageAndCountsPreferredAssetOnce(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	end := time.Now().Truncate(5*time.Minute).UnixMilli() + 60000
	var listings []market.Listing
	for index := 0; index < 25; index++ {
		ticker := fmt.Sprintf("T%02d", index)
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: ticker + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, listings[:24], time.UnixMilli(end-120000)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCatalog(ctx, "binance", market.Perpetual, listings, time.UnixMilli(end-120000)); err != nil {
		t.Fatal(err)
	}
	apply := func(at int64, enough, sources bool) {
		t.Helper()
		spot, perp := map[string][]market.AnomalyCandidate{}, map[string][]market.AnomalyCandidate{}
		for index, listing := range listings {
			row := market.AnomalyCandidate{ObservedAt: at, AvailableAt: at + 20, Kind: "scan_price_up", Value: .01, Threshold: .05}
			if index < 6 || index == 24 {
				row.Value = .06
				row.Active = true
			}
			if index < 18 || enough && index == 18 {
				spot[listing.Symbol] = []market.AnomalyCandidate{row}
			}
			perp[listing.Symbol] = []market.AnomalyCandidate{row}
		}
		if err := store.RecordPriceScan(ctx, time.UnixMilli(at+20), sources, spot, perp); err != nil {
			t.Fatal(err)
		}
	}
	apply(end-60000, false, true)
	apply(end, false, true)
	snapshot, reports, err := store.MarketBreadth(ctx)
	if err != nil || snapshot == nil || snapshot.Status != "coverage_insufficient" || snapshot.Universe != 25 || snapshot.Eligible != 19 || snapshot.Up != 7 || len(reports) != 0 {
		t.Fatalf("do not fill missing spot with perpetual: %+v %+v %v", snapshot, reports, err)
	}
	apply(end+60000, true, false)
	snapshot, reports, err = store.MarketBreadth(ctx)
	if err != nil || snapshot == nil || snapshot.Status != "sources_unavailable" || len(reports) != 0 {
		t.Fatalf("do not publish during source outage: %+v %+v %v", snapshot, reports, err)
	}
	apply(end+120000, true, true)
	apply(end+120000, true, true)
	apply(end+180000, true, true)
	snapshot, reports, err = store.MarketBreadth(ctx)
	if err != nil || snapshot == nil || snapshot.Status != "ready" || len(reports) != 1 || reports[0].Direction != "up" || reports[0].Universe != 25 || reports[0].Eligible != 20 || reports[0].Up != 7 || len(reports[0].Examples) != 7 {
		t.Fatalf("immutable, deduplicated breadth event: %+v %+v %v", snapshot, reports, err)
	}
	for _, example := range reports[0].Examples {
		if example.Symbol != "T24USDT" && example.Market != market.Spot {
			t.Fatalf("matched perpetual leaked into preferred sample: %+v", example)
		}
	}
	apply(end+60000, false, true)
	older, stable, err := store.MarketBreadth(ctx)
	if err != nil || older == nil || older.ObservedAt != end+180000 || len(stable) != 1 || stable[0].ObservedAt != reports[0].ObservedAt {
		t.Fatalf("replay changed a later sample or the first published record: %+v, %+v, %v", older, stable, err)
	}
}
