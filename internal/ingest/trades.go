package ingest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

type tradeCollectorState struct {
	target      storage.BarTarget
	accumulator *market.TradeAccumulator
}

func runTrades(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger) {
	var targets []storage.BarTarget
	var states map[string]*tradeCollectorState
	var reconciled bool
	stop := func() {}
	defer func() { stop() }()
	for ctx.Err() == nil {
		fresh, err := store.MonitorTargetsAtLevel(ctx, kind, 20, 3)
		if err != nil && ctx.Err() == nil {
			logger.Warn("读取 L3 成交采集范围失败", "kind", kind, "error", err)
		}
		changed := err == nil && !slices.Equal(fresh, targets)
		if changed {
			stop()
		}
		if err == nil && (changed || !reconciled) {
			reconciled = reconcileMarketQuality(ctx, store, logger, kind, "trades", fresh)
		}
		if changed {
			next := make(map[string]*tradeCollectorState, len(fresh))
			for _, target := range fresh {
				prior := states[target.Symbol]
				if prior != nil && prior.target == target {
					next[target.Symbol] = prior
				} else {
					next[target.Symbol] = &tradeCollectorState{target: target}
				}
			}
			states = next
			targets = fresh
			stop = func() {}
			if len(targets) > 0 {
				stop = startTradeCollector(ctx, kind, client, store, logger, targets, states)
			}
		}
		if !wait(ctx, 10*time.Second) {
			return
		}
	}
}

func startTradeCollector(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger, targets []storage.BarTarget, states map[string]*tradeCollectorState) func() {
	worker, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); collectTrades(worker, kind, client, store, logger, targets, states) }()
	return func() { cancel(); <-done }
}

func collectTrades(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger, targets []storage.BarTarget, states map[string]*tradeCollectorState) {
	symbols := make([]string, 0, len(targets))
	for _, target := range targets {
		symbols = append(symbols, target.Symbol)
	}
	backoff := time.Second
	var connectionQuality quoteQualityRecorder
	connection := storage.MarketQualitySource{Market: kind, Component: "trades"}
	targetQuality := make(map[string]*quoteQualityRecorder, len(symbols))
	for _, symbol := range symbols {
		targetQuality[symbol] = &quoteQualityRecorder{}
	}
	for ctx.Err() == nil {
		confirmedConnection := false
		err := client.TradeStream(ctx, symbols, func(trade market.Trade, received int64) error {
			state := states[trade.Symbol]
			if state == nil {
				return errors.New("trade target is not subscribed")
			}
			source := storage.MarketQualitySource{Market: kind, Component: "trades", Symbol: trade.Symbol}
			observe := func(state string) {
				targetQuality[trade.Symbol].observeMarket(ctx, store, logger, source, state, 0, time.Now())
			}
			processing := func(err error) error {
				observe("processing")
				return fmt.Errorf("%w: %w", errMarketProcessing, err)
			}
			if state.accumulator == nil {
				history, err := store.TradeAmountHistory(ctx, state.target.ID, trade.ObservedAt, received)
				if err != nil {
					return processing(err)
				}
				state.accumulator = market.NewTradeAccumulator(state.target.Tick)
				state.accumulator.RestoreAmountHours(history)
			}
			lastID := state.accumulator.LastTradeID()
			minute, err := state.accumulator.Push(trade, received)
			if err != nil {
				observe("gap")
				return fmt.Errorf("%w: %w", errTradeSequence, err)
			}
			fresh := trade.ObservedAt <= received && received-trade.ObservedAt <= market.QuoteFreshness.Milliseconds()
			if !confirmedConnection && trade.ID > lastID && fresh {
				connectionQuality.observeMarket(ctx, store, logger, connection, "healthy", 0, time.UnixMilli(received))
				confirmedConnection = connectionQuality.state == "healthy"
				backoff = time.Second
			}
			gap := lastID > 0 && trade.ID > lastID+1
			if gap {
				observe("gap")
			}
			if minute == nil {
				return nil
			}
			id := state.target.ID
			if err := store.SaveTradeProgress(ctx, id, *minute, state.accumulator.TakeAmountHour()); err != nil {
				state.accumulator = nil
				return processing(err)
			}
			end := minute.OpenAt + 60000
			if end%3600000 == 0 {
				if err := store.SaveTradeHour(ctx, id, end-3600000, end, received); err != nil {
					return processing(err)
				}
			}
			if !gap && fresh && minute.Status == "OK" && received-end <= (2*time.Minute).Milliseconds() {
				observe("healthy")
			}
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		if !errors.Is(err, errMarketProcessing) && !errors.Is(err, errTradeSequence) {
			connectionQuality.observeMarket(ctx, store, logger, connection, failureStatus(err), quoteFailureCode(err), time.Now())
		}
		logger.Warn("主动成交流暂不可用", "kind", kind, "error", err)
		if !wait(ctx, retryDelay(err, backoff)) {
			return
		}
		backoff = min(2*backoff, time.Minute)
	}
}

var errTradeSequence = errors.New("invalid trade sequence")
