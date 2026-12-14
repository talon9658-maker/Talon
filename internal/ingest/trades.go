package ingest

import (
	"context"
	"log/slog"
	"slices"
	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

func runTrades(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger) {
	var targets []storage.BarTarget
	stop := func() {}
	defer func() { stop() }()
	for ctx.Err() == nil {
		fresh, err := store.MonitorTargetsAtLevel(ctx, kind, 20, 3)
		if err != nil && ctx.Err() == nil {
			logger.Warn("读取 L3 成交采集范围失败", "kind", kind, "error", err)
		}
		if err == nil && !slices.Equal(fresh, targets) {
			stop()
			targets = fresh
			stop = func() {}
			if len(targets) > 0 {
				stop = startTradeCollector(ctx, kind, client, store, logger, targets)
			}
		}
		if !wait(ctx, 10*time.Second) {
			return
		}
	}
}

func startTradeCollector(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger, targets []storage.BarTarget) func() {
	worker, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); collectTrades(worker, kind, client, store, logger, targets) }()
	return func() { cancel(); <-done }
}

func collectTrades(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger, targets []storage.BarTarget) {
	symbols := make([]string, 0, len(targets))
	ids := map[string]int64{}
	accumulators := map[string]*market.TradeAccumulator{}
	for _, target := range targets {
		symbols = append(symbols, target.Symbol)
		ids[target.Symbol] = target.ID
		accumulators[target.Symbol] = market.NewTradeAccumulator(target.Tick)
	}
	backoff := time.Second
	for ctx.Err() == nil {
		err := client.TradeStream(ctx, symbols, func(trade market.Trade, received int64) error {
			minute, err := accumulators[trade.Symbol].Push(trade, received)
			if err != nil {
				return err
			}
			if minute == nil {
				return nil
			}
			backoff = time.Second
			id := ids[trade.Symbol]
			if err := store.SaveTradeMinute(ctx, id, *minute); err != nil {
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
