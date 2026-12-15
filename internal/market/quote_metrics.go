package market

import "time"

var quoteLatencyBounds = [...]time.Duration{
	250 * time.Microsecond, 500 * time.Microsecond, time.Millisecond, 2 * time.Millisecond,
	5 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond, 35 * time.Millisecond,
	50 * time.Millisecond, 100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond, time.Second,
}

const quoteLatencySlice = 10 * time.Second

type quoteLatencyBucket struct {
	window int64
	counts [len(quoteLatencyBounds) + 1]uint64
	max    time.Duration
}

type quoteLatency struct {
	epoch   time.Time
	buckets [6]quoteLatencyBucket
}

func (history *quoteLatency) record(now time.Time, value time.Duration) {
	if history.epoch.IsZero() {
		history.epoch = now
	}
	window := int64(now.Sub(history.epoch) / quoteLatencySlice)
	bucket := &history.buckets[window%int64(len(history.buckets))]
	if bucket.window != window {
		*bucket = quoteLatencyBucket{window: window}
	}
	index := 0
	for index < len(quoteLatencyBounds) && value > quoteLatencyBounds[index] {
		index++
	}
	bucket.counts[index]++
	bucket.max = max(bucket.max, value)
}

func (history *quoteLatency) percentile(now time.Time) (uint64, *float64) {
	if history.epoch.IsZero() {
		return 0, nil
	}
	window := int64(now.Sub(history.epoch) / quoteLatencySlice)
	var counts [len(quoteLatencyBounds) + 1]uint64
	var total uint64
	var largest time.Duration
	for _, bucket := range history.buckets {
		if bucket.window > window || bucket.window <= window-int64(len(history.buckets)) {
			continue
		}
		largest = max(largest, bucket.max)
		for index, count := range bucket.counts {
			counts[index] += count
			total += count
		}
	}
	if total == 0 {
		return 0, nil
	}
	rank := total - total/100
	for index, count := range counts[:len(quoteLatencyBounds)] {
		if rank <= count {
			largest = quoteLatencyBounds[index]
			break
		}
		rank -= count
	}
	value := float64(largest) / float64(time.Millisecond)
	return total, &value
}

type QuoteStreamMetrics struct {
	State          string   `json:"state"`
	LatencySamples uint64   `json:"latency_samples"`
	P99Millis      *float64 `json:"p99_ms"`
	Applied        uint64   `json:"applied"`
	Stale          uint64   `json:"ignored_stale"`
	Unlisted       uint64   `json:"ignored_unlisted"`
	Interruptions  uint64   `json:"interruptions"`
}

func (quotes *Quotes) StreamMetrics(now time.Time) map[Kind]QuoteStreamMetrics {
	quotes.mu.RLock()
	defer quotes.mu.RUnlock()
	result := make(map[Kind]QuoteStreamMetrics, len(quotes.markets))
	for kind, book := range quotes.markets {
		snapshot := book.metrics
		snapshot.State = book.state.Stream
		snapshot.LatencySamples, snapshot.P99Millis = book.latency.percentile(now)
		result[kind] = snapshot
	}
	return result
}
