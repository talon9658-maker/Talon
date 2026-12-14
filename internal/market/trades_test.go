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
