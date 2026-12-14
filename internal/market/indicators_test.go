package market

import (
	"testing"
	"time"
)

func TestIndicatorsIgnoreOpenBarsAndResetAfterGap(t *testing.T) {
	const step int64 = 60000
	start := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC).UnixMilli()
	state := NewIndicators(step)
	bar := Bar{Open: "100", High: "100", Low: "100", Close: "100", BaseVolume: "1", QuoteVolume: "10", Closed: true}
	for index := range 35 {
		bar.OpenAt = start + int64(index)*step
		bar.AvailableAt = bar.OpenAt + step
		preview := bar
		preview.Closed = false
		preview.Close, preview.High = "500", "500"
		if out := state.Push(preview, preview.AvailableAt); out.MA20 != nil {
			t.Fatal("preview updated indicators")
		}
		if index == 20 {
			bar.QuoteVolume = "50"
		}
		out := state.Push(bar, bar.AvailableAt)
		bar.QuoteVolume = "10"
		if index == 20 && (out.VolumeRatio == nil || *out.VolumeRatio != 5) {
			t.Fatalf("volume ratio: %+v", out)
		}
		if index < 33 && out.MACD != nil {
			t.Fatalf("MACD initialized early at %d", index)
		}
		if index >= 33 && (out.MACD == nil || *out.MACD != 0 || out.RSI == nil || *out.RSI != 50 || out.BollUpper == nil || *out.BollUpper != 100) {
			t.Fatalf("flat indicators: %+v", out)
		}
		if replay := state.Push(bar, bar.AvailableAt); replay.MA20 != nil {
			t.Fatal("duplicate bucket advanced indicators")
		}
	}
	bar.OpenAt += 2 * step
	bar.AvailableAt = bar.OpenAt + step
	if afterGap := state.Push(bar, bar.AvailableAt); afterGap.MA20 != nil || afterGap.Return != nil {
		t.Fatalf("gap reused stale state: %+v", afterGap)
	}
}

func TestVolumeRankUsesOnlyAvailablePriorBars(t *testing.T) {
	step := int64(4 * time.Hour / time.Millisecond)
	start := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC).UnixMilli()
	var bars []Bar
	for index := range 180 {
		stamp := start + int64(index)*step
		bar := Bar{OpenAt: stamp, QuoteVolume: "12", Closed: true, AvailableAt: stamp + step}
		if index < 90 {
			bar.QuoteVolume = "10"
		}
		bars = append(bars, bar)
	}
	target := Bar{OpenAt: start + 180*step, QuoteVolume: "12", Closed: true, AvailableAt: start + 181*step}
	if rank := VolumeRank(append(bars, target), target, step, target.AvailableAt); rank == nil || *rank != 0.75 {
		t.Fatalf("percentile: %v", rank)
	}
	if rank := VolumeRank(bars[:150], target, step, target.AvailableAt); rank != nil {
		t.Fatal("insufficient coverage must remain unknown")
	}
}
