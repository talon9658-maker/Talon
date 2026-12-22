package market

import (
	"sync"
	"time"
)

type Ticker struct {
	Symbol      string `json:"symbol"`
	Last        string `json:"last"`
	Change24h   string `json:"change_24h"`
	QuoteVolume string `json:"quote_volume"`
	ObservedAt  int64  `json:"observed_at"`
	ReceivedAt  int64  `json:"received_at"`
}

type SourceState struct {
	Catalog      string `json:"catalog"`
	Stream       string `json:"stream"`
	CatalogError string `json:"catalog_error,omitempty"`
	StreamError  string `json:"stream_error,omitempty"`
	CatalogAt    int64  `json:"catalog_at,omitempty"`
	StreamAt     int64  `json:"stream_at,omitempty"`
	ConnectedAt  int64  `json:"connected_at,omitempty"`
	QuoteAt      int64  `json:"quote_at,omitempty"`
	Events       uint64 `json:"events"`
}

const QuoteFreshness = 30 * time.Second

func FreshQuote(state SourceState, asOf int64) bool {
	return state.Stream == "online" && freshTimestamp(state.QuoteAt, asOf, QuoteFreshness)
}

func freshTimestamp(stamp, asOf int64, limit time.Duration) bool {
	return stamp > 0 && stamp <= asOf && asOf-stamp <= limit.Milliseconds()
}

type Quotes struct {
	mu      sync.RWMutex
	markets map[Kind]*quoteBook
}

type quoteBook struct {
	state   SourceState
	metrics QuoteStreamMetrics
	latency quoteLatency
	quotes  map[string]Ticker
	allowed map[string]bool
	live    map[string]bool
	source  map[string]string
}

func NewQuotes() *Quotes {
	return &Quotes{markets: map[Kind]*quoteBook{
		Spot: newQuoteBook(), Perpetual: newQuoteBook(),
	}}
}

func newQuoteBook() *quoteBook {
	return &quoteBook{state: SourceState{Catalog: "initializing", Stream: "initializing"}, quotes: map[string]Ticker{}, allowed: map[string]bool{}, live: map[string]bool{}, source: map[string]string{}}
}

func (quotes *Quotes) Sources() map[Kind]SourceState {
	quotes.mu.RLock()
	defer quotes.mu.RUnlock()
	return map[Kind]SourceState{Spot: quotes.markets[Spot].state, Perpetual: quotes.markets[Perpetual].state}
}

func (quotes *Quotes) Directory(kind Kind, symbols []string) {
	quotes.mu.Lock()
	defer quotes.mu.Unlock()
	book := quotes.markets[kind]
	book.allowed = make(map[string]bool, len(symbols))
	for _, symbol := range symbols {
		book.allowed[symbol] = true
	}
	for symbol := range book.quotes {
		if !book.allowed[symbol] {
			delete(book.quotes, symbol)
			delete(book.live, symbol)
			delete(book.source, symbol)
		}
	}
}

func (quotes *Quotes) CatalogStatus(kind Kind, status, reason string, at time.Time) {
	quotes.mu.Lock()
	defer quotes.mu.Unlock()
	state := &quotes.markets[kind].state
	state.Catalog, state.CatalogError = status, reason
	if status == "ready" {
		state.CatalogAt = at.UnixMilli()
	}
}

func (quotes *Quotes) StreamStatus(kind Kind, status, reason string) {
	quotes.mu.Lock()
	defer quotes.mu.Unlock()
	book := quotes.markets[kind]
	if book.state.Stream == "online" && status != "online" {
		book.metrics.Interruptions++
	}
	book.state.Stream, book.state.StreamError = status, reason
	if status != "online" {
		book.state.ConnectedAt = 0
		book.state.QuoteAt = 0
		clear(book.live)
	}
}

func (quotes *Quotes) Apply(kind Kind, rows []Ticker, at time.Time, streaming bool) bool {
	quotes.mu.Lock()
	defer quotes.mu.Unlock()
	book := quotes.markets[kind]
	stamp := at.UnixMilli()
	if streaming {
		if book.state.Stream != "online" || book.state.ConnectedAt == 0 {
			book.state.ConnectedAt = stamp
		}
		book.state.Stream, book.state.StreamError = "online", ""
		book.state.StreamAt = stamp
		book.state.Events += uint64(len(rows))
	}
	acceptedFresh := false
	for _, quote := range rows {
		if !book.allowed[quote.Symbol] {
			if streaming {
				book.metrics.Unlisted++
			}
			continue
		}
		previous, exists := book.quotes[quote.Symbol]
		if quote.ObservedAt <= 0 || quote.ObservedAt > stamp || exists && quote.ObservedAt <= previous.ObservedAt {
			if streaming {
				book.metrics.Stale++
			}
			continue
		}
		quote.ReceivedAt = stamp
		book.quotes[quote.Symbol] = quote
		book.live[quote.Symbol] = streaming
		book.source[quote.Symbol] = "snapshot"
		if streaming {
			book.source[quote.Symbol] = "stream"
		}
		if streaming {
			book.metrics.Applied++
			book.state.QuoteAt = max(book.state.QuoteAt, quote.ObservedAt)
			acceptedFresh = acceptedFresh || freshTimestamp(quote.ObservedAt, stamp, QuoteFreshness)
		}
	}
	if streaming && len(rows) > 0 {
		now := time.Now()
		book.latency.record(now, max(0, now.Sub(at)))
	}
	return acceptedFresh
}

func (quotes *Quotes) ApplySnapshot(kind Kind, rows []Ticker, at time.Time) {
	quotes.mu.Lock()
	defer quotes.mu.Unlock()
	book := quotes.markets[kind]
	stamp := at.UnixMilli()
	for _, quote := range rows {
		if !book.allowed[quote.Symbol] || quote.ObservedAt <= 0 || quote.ObservedAt > stamp {
			continue
		}
		if previous, exists := book.quotes[quote.Symbol]; exists && previous.ObservedAt > quote.ObservedAt {
			quote = previous
		}
		quote.ReceivedAt = stamp
		book.quotes[quote.Symbol] = quote
		book.live[quote.Symbol] = false
		book.source[quote.Symbol] = "snapshot"
	}
}

type Quote struct {
	InstrumentID string `json:"instrument_id"`
	Kind         Kind   `json:"kind"`
	Ticker
	Source  string `json:"source"`
	Quality string `json:"quality"`
}

func (quotes *Quotes) Snapshot(kind Kind, instruments []Instrument, now time.Time) []Quote {
	rows, _, _ := quotes.Capture(kind, instruments, func() time.Time { return now })
	return rows
}

func (quotes *Quotes) Capture(kind Kind, instruments []Instrument, clock func() time.Time) ([]Quote, SourceState, time.Time) {
	quotes.mu.RLock()
	defer quotes.mu.RUnlock()
	now := clock()
	stamp := now.UnixMilli()
	result := make([]Quote, 0, len(instruments))
	book := quotes.markets[kind]
	for _, instrument := range instruments {
		value, exists := book.quotes[instrument.Symbol]
		if !exists {
			continue
		}
		quality := "STALE"
		streamFresh := book.live[instrument.Symbol] && freshTimestamp(value.ObservedAt, stamp, QuoteFreshness)
		snapshotFresh := book.source[instrument.Symbol] == "snapshot"
		if book.state.Stream == "online" && (streamFresh || snapshotFresh) && freshTimestamp(value.ObservedAt, stamp, QuoteFreshness) && freshTimestamp(value.ReceivedAt, stamp, 20*time.Second) && instrument.Status == "TRADING" {
			quality = "OK"
		}
		result = append(result, Quote{InstrumentID: instrument.ID, Kind: kind, Ticker: value, Source: book.source[instrument.Symbol], Quality: quality})
	}
	return result, book.state, now
}
