package storage

import (
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
)

func TestSectorBreadthUsesAsOfTagsAndFreezesFirstReport(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	start := time.Now().Truncate(5 * time.Minute).Add(-5 * time.Minute).UnixMilli()
	tickers := []string{"BTC", "ETH", "SOL", "LINK", "AAVE", "UNI", "MKR"}
	listings := make([]market.Listing, 0, len(tickers))
	for _, ticker := range tickers {
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: ticker + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, listings, time.UnixMilli(start-20*sectorMinute)); err != nil {
			t.Fatal(err)
		}
	}
	for id, tags := range map[int64][]string{2: {"生态", "基础设施"}, 3: {"生态", "基础设施"}, 4: {"基础设施"}, 5: {"生态", "defi"}, 6: {"defi"}, 7: {"defi"}} {
		if _, err := store.SetSectorTags(ctx, id, 0, tags, start-30); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.SetSectorTags(ctx, 2, 0, []string{"defi"}, start-10); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale tag edit accepted: %v", err)
	}
	if _, err := store.SetSectorTags(ctx, 2, 1, []string{" DeFi ", "DEFI"}, start-10); !errors.Is(err, ErrInvalidSectorTags) {
		t.Fatalf("duplicate normalized tags accepted: %v", err)
	}
	for _, id := range []int64{2, 3, 4, 5} {
		var bars []market.Bar
		for delta := int64(-10); delta < 0; delta++ {
			open := start + delta*sectorMinute
			value := "10"
			if delta >= -5 {
				value = "20"
			}
			bars = append(bars, market.Bar{OpenAt: open, AvailableAt: open + sectorMinute, Open: "10", High: "10", Low: "10", Close: "10", BaseVolume: "1", QuoteVolume: value, Closed: true})
		}
		if id == 4 {
			bars = bars[:9]
		}
		if err := store.SaveBars(ctx, id, sectorMinute, bars); err != nil {
			t.Fatal(err)
		}
		if id == 2 {
			late := bars[len(bars)-1]
			late.AvailableAt, late.QuoteVolume = start+4*sectorMinute, "900"
			if err := store.SaveBars(ctx, id, sectorMinute, []market.Bar{late}); err != nil {
				t.Fatal(err)
			}
		}
	}
	apply := func(observed int64, sources bool, omitDefi bool) *MarketBreadthSample {
		t.Helper()
		spot, perp := map[string][]market.AnomalyCandidate{}, map[string][]market.AnomalyCandidate{}
		for index, listing := range listings {
			change := []float64{.02, .10, .06, -.08, .03, -.06, -.07}[index]
			down, up := market.AnomalyCandidate{Kind: "scan_price_down", ObservedAt: observed, AvailableAt: observed + 1, Value: change, Threshold: .05, Active: change <= -.05}, market.AnomalyCandidate{Kind: "scan_price_up", ObservedAt: observed, AvailableAt: observed + 1, Value: change, Threshold: .05, Active: change >= .05}
			perp[listing.Symbol] = []market.AnomalyCandidate{up, down}
			if !omitDefi || index != 6 {
				spot[listing.Symbol] = []market.AnomalyCandidate{up, down}
			}
		}
		if err := store.RecordPriceScan(ctx, time.UnixMilli(observed+1), sources, spot, perp); err != nil {
			t.Fatal(err)
		}
		latest, _, err := store.MarketBreadth(ctx)
		if err != nil || latest == nil {
			t.Fatalf("missing latest: %+v %v", latest, err)
		}
		return latest
	}
	apply(start, true, true)
	latest := apply(start+sectorMinute, true, true)
	if latest.Status != "coverage_insufficient" || len(latest.Sectors) != 3 || latest.Sectors[0].Tag != "基础设施" || latest.Sectors[1].Tag != "生态" {
		t.Fatalf("sectors must use their own coverage: %+v", latest)
	}
	byTag := func(tag string, sample *MarketBreadthSample) SectorBreadth {
		t.Helper()
		for _, row := range sample.Sectors {
			if row.Tag == tag {
				return row
			}
		}
		t.Fatalf("missing sector %s: %+v", tag, sample.Sectors)
		return SectorBreadth{}
	}
	eco, infra, defi := byTag("生态", latest), byTag("基础设施", latest), byTag("defi", latest)
	if eco.Eligible != 3 || eco.Up != 2 || eco.MedianReturn == nil || *eco.MedianReturn != .06 || eco.BTCSpread == nil || math.Abs(*eco.BTCSpread-.04) > 1e-12 || eco.VolumeMembers != 3 || eco.VolumeChange == nil || *eco.VolumeChange != 1 {
		t.Fatalf("ecosystem statistics or closed-bar cutoff: %+v", eco)
	}
	if infra.Universe != 3 || infra.Up != 2 || infra.Down != 1 || infra.VolumeMembers != 2 || infra.VolumeChange != nil || defi.Eligible != 2 || defi.Status != "coverage_insufficient" || defi.MedianReturn != nil {
		t.Fatalf("deduplication, missing spot and missing volume: %+v %+v", infra, defi)
	}
	if _, err := store.SetSectorTags(ctx, 2, 1, []string{"defi"}, start+sectorMinute+5); err != nil {
		t.Fatal(err)
	}
	latest = apply(start+2*sectorMinute, true, false)
	if changed := byTag("defi", latest); changed.Up != 0 || changed.Universe != 4 || changed.Down != 1 {
		t.Fatalf("late sector tag should not retrospectively claim a trigger: %+v", changed)
	}
	latest = apply(start+3*sectorMinute, true, false)
	if qualified := byTag("defi", latest); qualified.Up != 0 || qualified.Down != 2 {
		t.Fatalf("sector triggers require two observed active scans: %+v", qualified)
	}
	latest = apply(start+4*sectorMinute, false, false)
	if unavailable := byTag("defi", latest); unavailable.Status != "sources_unavailable" || unavailable.MedianReturn != nil || unavailable.Up != 0 {
		t.Fatalf("outage must not produce a ranking: %+v", unavailable)
	}
	apply(start+sectorMinute, true, true)
	history, err := store.SectorBreadthReports(ctx)
	if err != nil || len(history) != 3 {
		t.Fatalf("expected three unique sector events: %+v %v", history, err)
	}
	for _, frozen := range history {
		if frozen.Tag == "生态" && (frozen.ObservedAt != start+sectorMinute || frozen.Up != 2 || frozen.Universe != 3 || len(frozen.Examples) != 2) {
			t.Fatalf("editing or replay changed old event: %+v", frozen)
		}
	}
}
