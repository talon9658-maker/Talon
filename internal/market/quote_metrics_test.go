package market

import (
	"testing"
	"time"
)

func TestQuoteLatencyWindowDistinguishesNoSamplesAndOverflow(t *testing.T) {
	var latency quoteLatency
	start := time.Now()
	if count, p99 := latency.percentile(start); count != 0 || p99 != nil {
		t.Fatalf("empty window: %d %v", count, p99)
	}
	for index := 0; index < 99; index++ {
		latency.record(start, 1200*time.Microsecond)
	}
	latency.record(start, 4*time.Second)
	if count, p99 := latency.percentile(start); count != 100 || p99 == nil || *p99 != 2 {
		t.Fatalf("P99 rank: %d %v", count, p99)
	}
	latency.record(start.Add(2*time.Second), 3*time.Second)
	if count, p99 := latency.percentile(start.Add(2 * time.Second)); count != 101 || p99 == nil || *p99 != 4000 {
		t.Fatalf("P99 overflow: %d %v", count, p99)
	}
	if count, p99 := latency.percentile(start.Add(time.Minute)); count != 0 || p99 != nil {
		t.Fatalf("expired window: %d %v", count, p99)
	}
}

func TestQuoteStreamMetricsExcludeSnapshotsAndCountIgnoredRows(t *testing.T) {
	quotes := NewQuotes()
	quotes.Directory(Spot, []string{"BTCUSDT"})
	now := time.Now()
	row := Ticker{Symbol: "BTCUSDT", ObservedAt: now.UnixMilli()}
	quotes.Apply(Spot, []Ticker{row}, now, false)
	if stats := quotes.StreamMetrics(now)[Spot]; stats.LatencySamples != 0 || stats.Applied != 0 {
		t.Fatalf("REST snapshot counted: %+v", stats)
	}
	fresh := row
	fresh.ObservedAt++
	quotes.Apply(Spot, []Ticker{row, fresh, {Symbol: "UNKNOWN"}}, now.Add(time.Millisecond), true)
	quotes.StreamStatus(Spot, "offline", "fixture drop")
	stats := quotes.StreamMetrics(time.Now())[Spot]
	if stats.LatencySamples != 1 || stats.P99Millis == nil || stats.Applied != 1 || stats.Stale != 1 || stats.Unlisted != 1 || stats.Interruptions != 1 || stats.State != "offline" {
		t.Fatalf("stream metrics: %+v", stats)
	}
}
