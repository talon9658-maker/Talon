package ingest

import (
	"context"
	"errors"
	"log/slog"
	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

type strategyBarLookback struct {
	interval string
	count    int64
}

const strategyCoreHours = int64(7 * 24)

// Keep enough closed bars for 120 visible candles and the first MA20 value.
const chartLookback = 120 + 19

var backgroundStrategyBars = []strategyBarLookback{
	{"1d", chartLookback}, {"4h", 181}, {"1h", strategyCoreHours},
	{"5m", chartLookback}, {"15m", chartLookback},
}

func runStrategyBars(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, logger *slog.Logger) {
	for wait(ctx, time.Minute) {
		allowed, err := store.OptionalHistoryAllowed(ctx)
		if err != nil && ctx.Err() == nil {
			logger.Warn("读取历史补采空间状态失败", "error", err)
		}
		if !allowed {
			if !wait(ctx, 14*time.Minute) {
				return
			}
			continue
		}
		targets, err := barTargets(ctx, store, kind, time.Now().UnixMilli())
		if err == nil {
			err = seedStrategyBars(ctx, kind, client, store, targets, time.Now())
		}
		if err != nil && ctx.Err() == nil {
			logger.Warn("策略基线 K 线补采失败", "kind", kind, "error", err)
		}
		if !wait(ctx, retryDelay(err, 14*time.Minute)) {
			return
		}
	}
}

func seedStrategyBars(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, targets []storage.BarTarget, now time.Time) error {
	radarTargets, err := store.MonitorTargetsAtLevel(ctx, kind, watchedBarLimit, 3)
	if err != nil {
		return err
	}
	radarIDs := make(map[int64]bool, len(radarTargets))
	// Tracking and locked L2 assets can occupy the regular K-line slots.
	ordered := make([]storage.BarTarget, 0, len(radarTargets)+len(targets))
	for _, target := range radarTargets {
		radarIDs[target.ID] = true
		ordered = append(ordered, target)
	}
	for _, target := range targets {
		if !radarIDs[target.ID] {
			ordered = append(ordered, target)
		}
	}
	var failures error
	for _, target := range ordered {
		var coreHourStart, hourEnd int64
		for _, lookback := range backgroundStrategyBars {
			step := market.Interval(lookback.interval).Milliseconds()
			end := now.UnixMilli() / step * step
			count := lookback.count
			if lookback.interval == "1h" && radarIDs[target.ID] {
				coreHourStart, hourEnd = end-count*step, end
			}
			err := seedBarRange(ctx, client, store, target, lookback.interval, end-count*step, end, now.UnixMilli())
			if historySourceLimited(err) || ctx.Err() != nil {
				return errors.Join(failures, err, ctx.Err())
			}
			failures = errors.Join(failures, err)
		}
		if coreHourStart == 0 {
			continue
		}
		operation, cancel, allowed := store.BeginOptionalResearch(ctx)
		if !allowed {
			continue
		}
		err := seedBarRange(operation, client, store, target, "1h", hourEnd-(market.RadarHistoryHours+2)*market.RadarHour, coreHourStart, now.UnixMilli())
		cancel()
		if errors.Is(err, context.Canceled) && ctx.Err() == nil {
			continue
		}
		if historySourceLimited(err) || ctx.Err() != nil {
			return errors.Join(failures, err, ctx.Err())
		}
		failures = errors.Join(failures, err)
	}
	return failures
}

func seedBarRange(ctx context.Context, client binance.Client, store *storage.Store, target storage.BarTarget, interval string, start, end, asOf int64) error {
	if allowed, err := store.OptionalHistoryAllowed(ctx); err != nil || !allowed {
		return err
	}
	step := market.Interval(interval).Milliseconds()
	rows, err := store.BarsAsOf(ctx, target.ID, step, start, end, asOf)
	if err != nil {
		return err
	}
	gaps := market.MissingBars(rows, start, end, step, asOf)
	if len(gaps) == 0 {
		return nil
	}
	left, right := gaps[0].From, gaps[len(gaps)-1].To
	var failures error
	for from := left; from < right; from += 500 * step {
		if allowed, err := store.OptionalHistoryAllowed(ctx); err != nil || !allowed {
			return errors.Join(failures, err)
		}
		to := min(right, from+500*step)
		bars, err := client.Bars(ctx, target.Symbol, interval, from, to, int((to-from)/step))
		if err == nil {
			if allowed, err := store.OptionalHistoryAllowed(ctx); err != nil || !allowed {
				return errors.Join(failures, err)
			}
			err = store.SaveBars(ctx, target.ID, step, bars)
		}
		if historySourceLimited(err) {
			return errors.Join(failures, err)
		}
		failures = errors.Join(failures, err)
		if !wait(ctx, 200*time.Millisecond) {
			return errors.Join(failures, ctx.Err())
		}
	}
	return failures
}

func historySourceLimited(err error) bool {
	var failure *binance.HTTPError
	return errors.As(err, &failure) && (failure.Status == 418 || failure.Status == 429 || failure.Status == 403 || failure.Status == 451)
}
