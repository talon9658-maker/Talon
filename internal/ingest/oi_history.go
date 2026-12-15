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

func runOIHistory(ctx context.Context, client binance.Client, store *storage.Store, logger *slog.Logger) {
	seedAfter := map[int64]time.Time{}
	for ctx.Err() == nil {
		start := time.Now()
		targets, err := store.MonitoredTargets(ctx, market.Perpetual, watchedBarLimit)
		if err == nil {
			err = pollOIHistory(ctx, client, store, targets, seedAfter, start)
		}
		if err != nil && ctx.Err() == nil {
			logger.Warn("永续持仓量历史采集失败", "error", err)
		}
		if !wait(ctx, retryDelay(err, max(10*time.Second, time.Until(start.Add(45*time.Second))))) {
			return
		}
	}
}

func pollOIHistory(ctx context.Context, client binance.Client, store *storage.Store, targets []storage.BarTarget, seedAfter map[int64]time.Time, now time.Time) error {
	step := market.OIStep
	end := now.UnixMilli() / step * step
	retain := end - int64(32*24*time.Hour/time.Millisecond)
	active := map[int64]bool{}
	for _, target := range targets {
		active[target.ID] = true
	}
	for id := range seedAfter {
		if !active[id] {
			delete(seedAfter, id)
		}
	}
	var failures error
	fetch := func(target storage.BarTarget, from, to int64, historical bool) (bool, error) {
		if historical {
			if allowed, err := store.OptionalHistoryAllowed(ctx); err != nil || !allowed {
				return false, err
			}
		}
		rows, err := client.OpenInterestHistory(ctx, target.Symbol, from, to)
		if err != nil {
			return false, err
		}
		if historical {
			if allowed, err := store.OptionalHistoryAllowed(ctx); err != nil || !allowed {
				return false, err
			}
		}
		return true, store.SaveOIHistory(ctx, target.ID, rows, retain)
	}
	for _, target := range targets {
		if _, err := fetch(target, end-4*step, end, false); err != nil {
			var failure *binance.HTTPError
			if errors.As(err, &failure) && (failure.Status == 418 || failure.Status == 429 || failure.Status == 403 || failure.Status == 451) {
				return err
			}
			failures = errors.Join(failures, err)
		}
		if !wait(ctx, 200*time.Millisecond) {
			return ctx.Err()
		}
	}
	for _, target := range targets {
		if now.Before(seedAfter[target.ID]) {
			continue
		}
		allowed, err := store.OptionalHistoryAllowed(ctx)
		if err != nil {
			return errors.Join(failures, err)
		}
		if !allowed {
			break
		}
		existing, err := store.OIHistory(ctx, target.ID, end-int64(market.OIBaseline+1)*step, end, time.Now().UnixMilli())
		if err != nil {
			return err
		}
		if len(existing) >= market.OIBaseline*19/20 {
			seedAfter[target.ID] = now.Add(6 * time.Hour)
			continue
		}
		seedAfter[target.ID] = now.Add(30 * time.Minute)
		for from := end - int64(29*24*time.Hour/time.Millisecond); from <= end-5*step; from += 500 * step {
			completed, err := fetch(target, from, min(end-5*step, from+499*step), true)
			if err != nil {
				return errors.Join(failures, err)
			}
			if !completed {
				seedAfter[target.ID] = now.Add(5 * time.Minute)
				return failures
			}
			if !wait(ctx, 200*time.Millisecond) {
				return ctx.Err()
			}
		}
		seedAfter[target.ID] = now.Add(6 * time.Hour)
		break
	}
	return failures
}
