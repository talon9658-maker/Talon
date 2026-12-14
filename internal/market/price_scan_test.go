package market

import (
	"testing"
	"time"
)

func TestPriceScanNeedsFiveContinuousMinutes(t *testing.T) {
	start := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	var scanner PriceScanner
	for minute := range 5 {
		rows := scanner.Observe(start.Add(time.Duration(minute)*time.Minute), map[string]Ticker{"BTCUSDT": {Last: "100"}})
		if len(rows) != 0 {
			t.Fatal("scanner emitted during warmup")
		}
	}
	result := scanner.Observe(start.Add(5*time.Minute), map[string]Ticker{"BTCUSDT": {Last: "106"}})["BTCUSDT"]
	if len(result) != 2 || !result[0].Active || result[0].Baseline != 100 || result[1].Active {
		t.Fatalf("unexpected scan result: %+v", result)
	}
	scanner.Observe(start.Add(6*time.Minute), nil)
	if rows := scanner.Observe(start.Add(7*time.Minute), map[string]Ticker{"BTCUSDT": {Last: "109"}}); len(rows) != 0 {
		t.Fatal("scanner carried baseline across feed gap")
	}
}
