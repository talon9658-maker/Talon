package ingest

import (
	"context"
	"errors"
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
	stop := func() {}
	defer func() { stop() }()
	for ctx.Err() == nil {
		fresh, err := store.MonitorTargetsAtLevel(ctx, kind, 20, 3)
		if err != nil && ctx.Err() == nil {
			logger.Warn("读取 L3 成交采集范围失败", "kind", kind, "error", err)
		}
		if err == nil && !slices.Equal(fresh, targets) {
			stop()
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
	for ctx.Err() == nil {
		err := client.TradeStream(ctx, symbols, func(trade market.Trade, received int64) error {
			state := states[trade.Symbol]
			if state == nil {
				return errors.New("trade target is not subscribed")
			}
			if state.accumulator == nil {
				history, err := store.TradeAmountHistory(ctx, state.target.ID, trade.ObservedAt, received)
				if err != nil {
					return err
				}
				state.accumulator = market.NewTradeAccumulator(state.target.Tick)
				state.accumulator.RestoreAmountHours(history)
			}
			minute, err := state.accumulator.Push(trade, received)
			if err != nil {
				return err
			}
			if minute == nil {
				return nil
			}
			backoff = time.Second
			id := state.target.ID
			if err := store.SaveTradeProgress(ctx, id, *minute, state.accumulator.TakeAmountHour()); err != nil {
				state.accumulator = nil
				return err
			}
			end := minute.OpenAt + 60000
			if end%3600000 == 0 {
				return store.SaveTradeHour(ctx, id, end-3600000, end, received)
			}
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		logger.Warn("主动成交流暂不可用", "kind", kind, "error", err)
		if !wait(ctx, retryDelay(err, backoff)) {
			return
		}
		backoff = min(2*backoff, time.Minute)
	}
}
