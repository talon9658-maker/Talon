package market

import (
	"math"
	"strconv"
	"time"
)

const scanWindow = 5
const scanStep = int64(time.Minute / time.Millisecond)

type scanPoint struct {
	minute int64
	price  float64
}

type PriceScanner struct {
	history map[string]*[scanWindow + 1]scanPoint
}

type PriceScanFrame struct {
	Quotes        map[string]Ticker
	State         SourceState
	Interruptions uint64
}

func PriceScanSourceReady(state SourceState, timeMS int64) bool {
	return state.Catalog == "ready" && state.CatalogAt > 0 && state.CatalogAt <= timeMS && timeMS-state.CatalogAt <= (15*time.Minute).Milliseconds() && FreshQuote(state, timeMS)
}

func (quotes *Quotes) PriceScanFrames(now time.Time) (PriceScanFrame, PriceScanFrame) {
	quotes.mu.RLock()
	defer quotes.mu.RUnlock()
	stamp := now.UnixMilli()
	frame := func(book *quoteBook) PriceScanFrame {
		result := PriceScanFrame{State: book.state, Interruptions: book.metrics.Interruptions}
		if book.state.Stream != "online" {
			return result
		}
		result.Quotes = make(map[string]Ticker)
		for symbol, quote := range book.quotes {
			if book.live[symbol] && quote.ObservedAt <= stamp && stamp-quote.ObservedAt <= 30000 && quote.ReceivedAt <= stamp && stamp-quote.ReceivedAt <= 20000 {
				result.Quotes[symbol] = quote
			}
		}
		return result
	}
	return frame(quotes.markets[Spot]), frame(quotes.markets[Perpetual])
}

func (scanner *PriceScanner) Observe(now time.Time, quotes map[string]Ticker) map[string][]AnomalyCandidate {
	if scanner.history == nil {
		scanner.history = map[string]*[scanWindow + 1]scanPoint{}
	}
	for symbol := range scanner.history {
		if _, exists := quotes[symbol]; !exists {
			delete(scanner.history, symbol)
		}
	}
	minute := now.UnixMilli() / scanStep
	if minute <= scanWindow {
		return nil
	}
	current := minute % (scanWindow + 1)
	result := make(map[string][]AnomalyCandidate)
	for symbol, quote := range quotes {
		price, err := strconv.ParseFloat(quote.Last, 64)
		if err != nil || price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
			delete(scanner.history, symbol)
			continue
		}
		points := scanner.history[symbol]
		if points == nil {
			points = &[scanWindow + 1]scanPoint{}
			scanner.history[symbol] = points
		}
		points[current] = scanPoint{minute, price}
		first := minute - scanWindow
		baseline := points[first%(scanWindow+1)]
		if baseline.minute != first || baseline.price <= 0 {
			continue
		}
		complete := true
		for offset := range scanWindow {
			if points[(first+int64(offset))%(scanWindow+1)].minute != first+int64(offset) {
				complete = false
				break
			}
		}
		if !complete {
			continue
		}
		change := price/baseline.price - 1
		result[symbol] = []AnomalyCandidate{
			{Kind: "scan_price_up", ObservedAt: minute * scanStep, AvailableAt: now.UnixMilli(), Value: change, Baseline: baseline.price, Threshold: 0.05, Active: change >= 0.05, Recovered: change <= 0.025},
			{Kind: "scan_price_down", ObservedAt: minute * scanStep, AvailableAt: now.UnixMilli(), Value: change, Baseline: baseline.price, Threshold: 0.05, Active: change <= -0.05, Recovered: change >= -0.025},
		}
	}
	return result
}
