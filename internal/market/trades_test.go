package market

import (
	"math"
	"testing"
	"time"
)

func TestTradeDirectionDeduplicationAndMissingSequence(t *testing.T) {
	base := time.Date(2026, 12, 14, 23, 59, 0, 0, time.UTC).UnixMilli()
	engine := NewTradeAccumulator("0.1")
	add := func(id, at int64, price, quantity string, sell bool) *TradeMinute {
		t.Helper()
		row, err := engine.Push(Trade{ID: id, ObservedAt: at, Price: price, Quantity: quantity, BuyerMaker: sell}, at)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	add(1, base-1, "10", "1", false)
	first := add(2, base, "10", "2", false)
	if first == nil || first.Status != "GAP" {
		t.Fatalf("first minute should be partial: %+v", first)
	}
	if row := add(2, base, "10", "2", false); row != nil {
		t.Fatal("duplicate finalized a minute")
	}
	add(3, base+5, "11", "3", true)
	row := add(4, base+minuteMS, "12", "1", false)
	if row == nil || row.Status != "OK" || row.Count != 2 || row.Buy != "20" || row.Sell != "33" || row.Net != "-13" || row.BaseVolume != "5" || len(row.Thresholds) != 0 {
		t.Fatalf("minute: %+v", row)
	}
	if _, ok := SessionCVD([]TradeMinute{*row}, base-minuteMS, base+minuteMS); ok {
		t.Fatal("partial day became a CVD")
	}
	if net, ok := SessionCVD([]TradeMinute{*row}, base, base+minuteMS); !ok || net != "-13" {
		t.Fatalf("CVD %q %v", net, ok)
	}
	add(6, base+minuteMS+7, "12", "1", false)
	broken := add(7, base+2*minuteMS, "12", "1", false)
	if broken == nil || broken.Status != "GAP" || broken.ProfileStatus != "GAP" {
		t.Fatalf("missing ID did not mark gap: %+v", broken)
	}
}

func TestTradeAccumulatorRestoresSequenceWithoutClaimingUnknownMinuteCoverage(t *testing.T) {
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC).UnixMilli()
	engine := NewTradeAccumulator("0.1")
	engine.RestoreSequence(10)
	first, err := engine.Push(Trade{ID: 11, ObservedAt: base, Price: "100", Quantity: "2"}, base)
	if err != nil || first != nil || engine.LastTradeID() != 11 {
		t.Fatalf("restored ID checkpoint: %+v, %v, last=%d", first, err, engine.LastTradeID())
	}
	closed, err := engine.Push(Trade{ID: 12, ObservedAt: base + minuteMS, Price: "100", Quantity: "2"}, base+minuteMS)
	if err != nil || closed == nil || closed.Status != "GAP" {
		t.Fatalf("restart must leave the first resumed minute unverified: %+v, %v", closed, err)
	}
	closed, err = engine.Push(Trade{ID: 13, ObservedAt: base + 2*minuteMS, Price: "100", Quantity: "2"}, base+2*minuteMS)
	if err != nil || closed == nil || closed.Status != "OK" {
		t.Fatalf("continuous post-restart minute was not confirmed: %+v, %v", closed, err)
	}
}

func TestTradeProfileUsesBaseVolumeAndExactBoundary(t *testing.T) {
	rows := []TradeMinute{{OpenAt: 60000, Status: "OK", Buy: "20", Sell: "33", BaseVolume: "5", BinWidth: "1", ProfileStatus: "OK", Bins: []PriceBin{{10, "2"}, {11, "3"}}}}
	result := SummarizeTrades(rows, 60000, 120000)
	if result.Status != "OK" || result.ProfileStatus != "OK" || *result.VWAP != 10.6 || *result.POC != 11.5 || result.VA70.Low != 10 || result.VA70.High != 12 || result.VA90.Coverage != 1 || math.Abs(*result.W70-4.0/22) > 1e-10 {
		t.Fatalf("profile: %+v", result)
	}
	gap := SummarizeTrades(rows, 0, 120000)
	if gap.Status != "GAP" || gap.VWAP != nil || gap.Complete != 1 {
		t.Fatalf("incomplete window appeared valid: %+v", gap)
	}
	rows = append(rows, TradeMinute{OpenAt: 120000, Status: "OK", Buy: "10", Sell: "0", BaseVolume: "1", BinWidth: "2", ProfileStatus: "OK", Bins: []PriceBin{{5, "1"}}})
	incompatible := SummarizeTrades(rows, 60000, 180000)
	if incompatible.Status != "OK" || incompatible.ProfileStatus != "INCOMPATIBLE" || incompatible.POC != nil {
		t.Fatalf("incompatible bins were merged: %+v", incompatible)
	}
}

func TestProfileMigrationRequiresCompatibleBinsAndReportsDirection(t *testing.T) {
	point, prior := 9.5, 10.5
	current := TradeWindow{ProfileStatus: "OK", BinWidth: "1", POC: &point}
	previous := TradeWindow{ProfileStatus: "OK", BinWidth: "1", POC: &prior}
	result := CompareTradeProfiles(current, previous, minuteMS, 2*minuteMS)
	if result.Status != "OK" || result.Rate == nil || *result.Rate != -2.0/21 {
		t.Fatalf("expected negative shift: %+v", result)
	}
	previous.BinWidth = "2"
	result = CompareTradeProfiles(current, previous, minuteMS, 2*minuteMS)
	if result.Status != "INCOMPATIBLE_BINS" || result.Rate != nil || result.PreviousPOC == nil {
		t.Fatalf("incompatible distribution: %+v", result)
	}
	previous.BinWidth, previous.POC = "1", &point
	result = CompareTradeProfiles(current, previous, minuteMS, 2*minuteMS)
	if result.Status != "OK" || result.Rate == nil || *result.Rate != 0 {
		t.Fatalf("unchanged POC is a valid zero shift: %+v", result)
	}
}

func TestTradeThresholdsNeedCompleteLookbackAndEnoughTail(t *testing.T) {
	hours := make([]hourAmounts, 24)
	for index := range hours {
		hours[index] = hourAmounts{full: true, counts: map[int]int64{30: 15}, count: 15}
	}
	thresholds := tradeThresholds(hours)
	if len(thresholds) != 2 || thresholds[1] != 100 {
		t.Fatalf("thin tails must be withheld: %v", thresholds)
	}
	hours[0].full = false
	if thresholds := tradeThresholds(hours); thresholds != nil {
		t.Fatalf("partial 24h history enabled size tiers: %v", thresholds)
	}
}

func TestTradeAccumulatorUsesClosedHourCheckpointsAfterRestart(t *testing.T) {
	start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC).UnixMilli()
	var history []TradeAmountHour
	for offset := int64(24); offset > 0; offset-- {
		history = append(history, TradeAmountHour{OpenAt: start - offset*hourMS, Count: 300, Bins: map[int]int64{30: 300}})
	}
	engine := NewTradeAccumulator("0.1")
	engine.RestoreAmountHours(history)
	add := func(id, at int64) *TradeMinute {
		t.Helper()
		minute, err := engine.Push(Trade{ID: id, ObservedAt: at, Price: "100", Quantity: "2"}, at)
		if err != nil {
			t.Fatal(err)
		}
		return minute
	}
	add(1, start+1)
	if row := add(2, start+minuteMS+1); row == nil || row.Status != "GAP" {
		t.Fatalf("restart must not claim full first minute: %+v", row)
	}
	if row := add(3, start+2*minuteMS+1); row == nil || row.Status != "OK" || len(row.Thresholds) < 2 || row.Thresholds[1] != 100 || row.LargeBuy != "200" || row.ThresholdVersion != TradeAmountHistogramVersion || row.ThresholdHour != start {
		t.Fatalf("initial credited minute missing restored thresholds: %+v", row)
	}
	if row := add(5, start+3*minuteMS+1); row == nil || row.Status != "GAP" {
		t.Fatalf("sequence gap falsely completed minute: %+v", row)
	}
	add(6, start+4*minuteMS+1)
	if row := add(7, start+5*minuteMS+1); row == nil || row.Status != "OK" || len(row.Thresholds) < 2 {
		t.Fatalf("gap invalidated an already frozen previous-hour baseline: %+v", row)
	}
	add(8, start+hourMS+1)
	if checkpoint := engine.TakeAmountHour(); checkpoint != nil {
		t.Fatalf("partial hour must not be checkpointed: %+v", checkpoint)
	}
	add(9, start+hourMS+minuteMS+1)
	if row := add(10, start+hourMS+2*minuteMS+1); row == nil || row.Status != "OK" || len(row.Thresholds) != 0 {
		t.Fatalf("missing hour must prevent new threshold version: %+v", row)
	}
}

func TestTradeAmountCheckpointProvesBothHourBoundaries(t *testing.T) {
	start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC).UnixMilli()
	for _, jump := range []bool{false, true} {
		engine := NewTradeAccumulator("0.1")
		var row *TradeMinute
		id := int64(1)
		for offset := int64(-1); offset <= 60; offset++ {
			if jump && offset == 32 {
				continue
			}
			at := start + offset*minuteMS + 1000
			var err error
			row, err = engine.Push(Trade{ID: id, ObservedAt: at, Price: "10", Quantity: "2"}, at)
			if err != nil {
				t.Fatal(err)
			}
			id++
		}
		sample := engine.TakeAmountHour()
		if jump {
			if sample != nil {
				t.Fatalf("sparse boundary should not be saved: %+v", sample)
			}
		} else if sample == nil || sample.OpenAt != start || sample.Count != 60 || sample.Validate() != nil || row == nil || row.Status != "OK" || row.OpenAt != start+59*minuteMS || engine.TakeAmountHour() != nil {
			t.Fatalf("complete hour checkpoint not emitted once: %+v, %+v", sample, row)
		}
	}
}
