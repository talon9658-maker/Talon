package ingest

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

const watchedBarLimit = market.DefaultCollectorLimit
const realtimeBarStep int64 = 60000

func runWatchedBars(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var current []storage.BarTarget
	var stop context.CancelFunc
	var done chan struct{}
	refresh := func() {
		targets, err := barTargets(ctx, store, kind, time.Now().UnixMilli())
		if err != nil {
			if ctx.Err() == nil {
				logger.Warn("读取自选 K 线订阅失败", "kind", kind, "error", err)
			}
			return
		}
		slices.SortFunc(targets, func(left, right storage.BarTarget) int {
			if left.ID < right.ID {
				return -1
			}
			if left.ID > right.ID {
				return 1
			}
			return 0
		})
		if slices.Equal(targets, current) {
			return
		}
		if stop != nil {
			stop()
			<-done
			stop = nil
		}
		current = targets
		if len(targets) == 0 {
			return
		}
		var streamCtx context.Context
		streamCtx, stop = context.WithCancel(ctx)
		done = make(chan struct{})
		go func(finished chan struct{}) {
			defer close(finished)
			collectBars(streamCtx, kind, client, store, logger, targets, store.OptionalHistoryAllowed)
		}(done)
	}
	defer func() {
		if stop != nil {
			stop()
			<-done
		}
	}()
	refresh()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}

func barTargets(ctx context.Context, store *storage.Store, kind market.Kind, now int64) ([]storage.BarTarget, error) {
	tracking, err := store.TrackingTargets(ctx, kind, now, 5)
	if err != nil {
		return nil, err
	}
	monitored, err := store.MonitoredTargets(ctx, kind, watchedBarLimit)
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	result := make([]storage.BarTarget, 0, watchedBarLimit)
	for _, segment := range [][]storage.BarTarget{tracking, monitored} {
		for _, target := range segment {
			if seen[target.ID] {
				continue
			}
			seen[target.ID] = true
			// K-line subscriptions do not depend on the depth price tick.
			result = append(result, storage.BarTarget{ID: target.ID, Symbol: target.Symbol})
			if len(result) == watchedBarLimit {
				return result, nil
			}
		}
	}
	return result, nil
}

type historyAllowance func(context.Context) (bool, error)

func collectBars(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger, targets []storage.BarTarget, allowHistory historyAllowance) {
	ids := make(map[string]int64, len(targets))
	symbols := make([]string, 0, len(targets))
	for _, target := range targets {
		ids[target.Symbol] = target.ID
		symbols = append(symbols, target.Symbol)
	}
	backoff := time.Second
	var repairAfter time.Time
	repair := func(scope []storage.BarTarget, end int64) bool {
		if time.Now().Before(repairAfter) {
			return false
		}
		completed, err := fillRecentBars(ctx, client, store, scope, end, allowHistory)
		if err != nil && ctx.Err() == nil {
			repairAfter = time.Now().Add(retryDelay(err, time.Minute))
			logger.Warn("K 线短窗口补采失败，实时订阅继续", "kind", kind, "error", err)
		}
		return completed
	}
	for ctx.Err() == nil {
		repair(targets, time.Now().Truncate(time.Minute).UnixMilli())
		if ctx.Err() != nil {
			return
		}
		lastPreview := map[string]int64{}
		lastRepair := map[string]int64{}
		err := client.BarStream(ctx, symbols, "1m", func(symbol string, bar market.Bar) error {
			if !bar.Closed && bar.AvailableAt-lastPreview[symbol] < 5000 {
				return nil
			}
			if err := store.SaveBars(ctx, ids[symbol], realtimeBarStep, []market.Bar{bar}); err != nil {
				return err
			}
			if bar.Closed {
				instrument := ids[symbol]
				if err := rollupClosedBars(ctx, store, instrument, bar.OpenAt+realtimeBarStep); err != nil {
					return err
				}
				rows, err := store.Bars(ctx, instrument, realtimeBarStep, bar.OpenAt-20*realtimeBarStep, bar.OpenAt+realtimeBarStep)
				if err != nil {
					return err
				}
				if err := store.ApplyAnomalies(ctx, instrument, market.BarAnomalies(rows, time.Now().UnixMilli())); err != nil {
					return err
				}
				previous := bar.OpenAt - realtimeBarStep
				if len(rows) > 1 && rows[len(rows)-2].OpenAt == previous && rows[len(rows)-2].Closed {
					previous = 0
				}
				if previous > 0 && previous > lastRepair[symbol] {
					if repair([]storage.BarTarget{{ID: instrument, Symbol: symbol}}, bar.OpenAt+realtimeBarStep) {
						lastRepair[symbol] = previous
					}
				}
			}
			lastPreview[symbol] = bar.AvailableAt
			backoff = time.Second
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		logger.Warn("自选 K 线流已断开", "kind", kind, "error", err)
		if !wait(ctx, retryDelay(err, backoff)) {
			return
		}
		backoff = min(backoff*2, time.Minute)
	}
}

func fillRecentBars(ctx context.Context, client binance.Client, store *storage.Store, targets []storage.BarTarget, to int64, allowHistory historyAllowance) (bool, error) {
	from := to - 60*realtimeBarStep
	for _, target := range targets {
		if allowed, err := allowHistory(ctx); err != nil || !allowed {
			return false, err
		}
		rows, err := store.Bars(ctx, target.ID, realtimeBarStep, from, to)
		if err != nil {
			return false, err
		}
		gaps := market.MissingBars(rows, from, to, realtimeBarStep, time.Now().UnixMilli())
		if len(gaps) == 0 {
			continue
		}
		left, right := gaps[0].From, gaps[len(gaps)-1].To
		bars, err := client.Bars(ctx, target.Symbol, "1m", left, right, int((right-left)/realtimeBarStep))
		if err != nil {
			return false, err
		}
		if allowed, err := allowHistory(ctx); err != nil || !allowed {
			return false, err
		}
		if err := store.SaveBars(ctx, target.ID, realtimeBarStep, bars); err != nil {
			return false, err
		}
		for end := max(left+realtimeBarStep, to-60*realtimeBarStep); end <= right; end += realtimeBarStep {
			if end%(5*realtimeBarStep) == 0 {
				if err := rollupClosedBars(ctx, store, target.ID, end); err != nil {
					return false, err
				}
			}
		}
	}
	return true, nil
}

func rollupClosedBars(ctx context.Context, store *storage.Store, id, end int64) error {
	if end%(5*realtimeBarStep) != 0 {
		return nil
	}
	asOf := time.Now().UnixMilli()
	for _, width := range []int64{5, 15, 60, 240, 1440} {
		step := width * realtimeBarStep
		if end%step != 0 {
			continue
		}
		current, err := store.BarsAsOf(ctx, id, step, end-step, end, asOf)
		if err != nil {
			return err
		}
		if len(current) > 0 {
			continue
		}
		inputStep := realtimeBarStep
		if width >= 240 {
			inputStep = 60 * realtimeBarStep
		}
		rows, err := store.BarsAsOf(ctx, id, inputStep, end-step, end, asOf)
		if err != nil {
			return err
		}
		bar, ok := market.RollupBars(rows, end-step, inputStep, step, asOf)
		if !ok {
			continue
		}
		bar.AvailableAt = asOf
		if err := store.SaveBars(ctx, id, step, []market.Bar{bar}); err != nil {
			return err
		}
	}
	return nil
}
