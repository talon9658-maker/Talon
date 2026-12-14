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
	Events       uint64 `json:"events"`
}

type Quotes struct {
	mu      sync.RWMutex
	markets map[Kind]*quoteBook
}

type quoteBook struct {
	state   SourceState
	quotes  map[string]Ticker
	allowed map[string]bool
	live    map[string]bool
}

func NewQuotes() *Quotes {
	return &Quotes{markets: map[Kind]*quoteBook{
		Spot: newQuoteBook(), Perpetual: newQuoteBook(),
	}}
}

func newQuoteBook() *quoteBook {
	return &quoteBook{state: SourceState{Catalog: "initializing", Stream: "initializing"}, quotes: map[string]Ticker{}, allowed: map[string]bool{}, live: map[string]bool{}}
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
	book.state.Stream, book.state.StreamError = status, reason
	if status != "online" {
		clear(book.live)
	}
}

func (quotes *Quotes) Apply(kind Kind, rows []Ticker, at time.Time, streaming bool) {
	quotes.mu.Lock()
	defer quotes.mu.Unlock()
	book := quotes.markets[kind]
	if streaming {
		book.state.Stream, book.state.StreamError = "online", ""
		book.state.StreamAt = at.UnixMilli()
		book.state.Events += uint64(len(rows))
	}
	for _, quote := range rows {
		if !book.allowed[quote.Symbol] {
			continue
		}
		previous, exists := book.quotes[quote.Symbol]
		if exists && quote.ObservedAt <= previous.ObservedAt {
			continue
		}
		quote.ReceivedAt = at.UnixMilli()
		book.quotes[quote.Symbol] = quote
		book.live[quote.Symbol] = streaming
	}
}

type Quote struct {
	InstrumentID string `json:"instrument_id"`
	Kind         Kind   `json:"kind"`
	Ticker
	Quality string `json:"quality"`
}

func (quotes *Quotes) Snapshot(kind Kind, instruments []Instrument, now time.Time) []Quote {
	quotes.mu.RLock()
	defer quotes.mu.RUnlock()
	result := make([]Quote, 0, len(instruments))
	book := quotes.markets[kind]
	for _, instrument := range instruments {
		value, exists := book.quotes[instrument.Symbol]
		if !exists {
			continue
		}
		quality := "STALE"
		if book.state.Stream == "online" && book.live[instrument.Symbol] && now.UnixMilli()-value.ReceivedAt < (20*time.Second).Milliseconds() && now.UnixMilli()-value.ObservedAt < (30*time.Second).Milliseconds() && instrument.Status == "TRADING" {
			quality = "OK"
		}
		result = append(result, Quote{InstrumentID: instrument.ID, Kind: kind, Ticker: value, Quality: quality})
	}
	return result
}
