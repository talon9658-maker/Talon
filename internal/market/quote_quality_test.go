package market

import (
	"testing"
	"time"
)

func TestQuoteHealthRequiresFreshAppliedMarketFrame(t *testing.T) {
	quotes := NewQuotes()
	quotes.Directory(Spot, []string{"BTCUSDT"})
	now := time.Now().Truncate(time.Millisecond)
	stamp := now.UnixMilli()
	quotes.Apply(Spot, []Ticker{{Symbol: "BTCUSDT", Last: "100", ObservedAt: stamp}}, now, false)
	quotes.Apply(Spot, []Ticker{{Symbol: "OTHERUSDT", Last: "100", ObservedAt: stamp}}, now, true)
	if FreshQuote(quotes.Sources()[Spot], stamp) {
		t.Fatal("REST or unlisted WS frame counted as live")
	}
	if !quotes.Apply(Spot, []Ticker{{Symbol: "BTCUSDT", Last: "100", ObservedAt: stamp + 1}}, now.Add(time.Millisecond), true) {
		t.Fatal("first fresh frame did not confirm recovery")
	}
	if !FreshQuote(quotes.Sources()[Spot], stamp+1) {
		t.Fatal("accepted stream update did not mark coverage")
	}
	if quotes.Apply(Spot, []Ticker{{Symbol: "BTCUSDT", Last: "100", ObservedAt: stamp + 1}}, now.Add(2*time.Millisecond), true) {
		t.Fatal("duplicate frame itself counted as a recovery")
	}
	quotes.Apply(Spot, []Ticker{{Symbol: "BTCUSDT", Last: "105", ObservedAt: stamp + 1}}, now.Add(40*time.Second), true)
	if FreshQuote(quotes.Sources()[Spot], stamp+40000) {
		t.Fatal("duplicate prolonged quote freshness")
	}
	quotes.StreamStatus(Spot, "offline", "")
	quotes.Apply(Spot, []Ticker{{Symbol: "BTCUSDT", Last: "105", ObservedAt: stamp + 1}}, now.Add(41*time.Second), true)
	if FreshQuote(quotes.Sources()[Spot], stamp+41000) {
		t.Fatal("replayed price incorrectly confirmed recovery")
	}
	quotes.Apply(Spot, []Ticker{{Symbol: "BTCUSDT", Last: "105", ObservedAt: stamp + 43000}}, now.Add(42*time.Second), true)
	if FreshQuote(quotes.Sources()[Spot], stamp+42000) {
		t.Fatal("future timestamp confirmed recovery")
	}
	quotes.Directory(Spot, []string{"BTCUSDT", "ETHUSDT"})
	if quotes.Apply(Spot, []Ticker{{Symbol: "ETHUSDT", Last: "50", ObservedAt: stamp}}, now.Add(42*time.Second), true) || FreshQuote(quotes.Sources()[Spot], stamp+42000) {
		t.Fatal("stale but previously unseen frame confirmed recovery")
	}
	quotes.Apply(Spot, []Ticker{{Symbol: "BTCUSDT", Last: "106", ObservedAt: stamp + 42500}}, now.Add(42500*time.Millisecond), true)
	if !FreshQuote(quotes.Sources()[Spot], stamp+42500) {
		t.Fatal("future frame poisoned the accepted price watermark")
	}
}
