package ingest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

func runDepth(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, cache *market.DepthCache, logger *slog.Logger) {
	active := map[storage.BarTarget]func(){}
	defer func() {
		for target, stop := range active {
			stop()
			cache.Delete(target.ID)
		}
	}()
	var schedule snapshotSchedule
	var prior []storage.BarTarget
	var reconciled bool
	for ctx.Err() == nil {
		targets, err := store.MonitorTargetsAtLevel(ctx, kind, 20, 3)
		if err == nil {
			for target, stop := range active {
				if !slices.Contains(targets, target) {
					stop()
					delete(active, target)
					cache.Delete(target.ID)
				}
			}
			if !reconciled || !slices.Equal(prior, targets) {
				reconciled = reconcileMarketQuality(ctx, store, logger, kind, "depth", targets)
				prior = targets
			}
			for _, target := range targets {
				if _, ok := active[target]; !ok {
					active[target] = startDepth(ctx, kind, client, target, cache, store, &schedule, logger)
				}
			}
		} else if ctx.Err() == nil {
			logger.Warn("读取盘口采集范围失败", "kind", kind, "error", err)
		}
		if !wait(ctx, 10*time.Second) {
			return
		}
	}
}

type snapshotSchedule struct {
	mu    sync.Mutex
	next  time.Time
	until time.Time
}

func (schedule *snapshotSchedule) snapshot(ctx context.Context, client binance.Client, symbol string) (market.DepthSnapshot, error) {
	return schedule.snapshotLimit(ctx, client, symbol, 500)
}

func (schedule *snapshotSchedule) snapshotLimit(ctx context.Context, client binance.Client, symbol string, limit int) (market.DepthSnapshot, error) {
	for {
		if err := ctx.Err(); err != nil {
			return market.DepthSnapshot{}, err
		}
		schedule.mu.Lock()
		ready := schedule.next
		if schedule.until.After(ready) {
			ready = schedule.until
		}
		delay := time.Until(ready)
		if delay <= 0 {
			schedule.next = time.Now().Add(2 * time.Second)
			if limit > 1000 {
				schedule.next = time.Now().Add(5 * time.Second)
			}
			schedule.mu.Unlock()
			break
		}
		schedule.mu.Unlock()
		if !wait(ctx, delay) {
			return market.DepthSnapshot{}, ctx.Err()
		}
	}
	result, err := client.DepthSnapshotWithLimit(ctx, symbol, limit)
	var failure *binance.HTTPError
	if errors.As(err, &failure) {
		schedule.mu.Lock()
		next := time.Now().Add(retryDelay(err, 0))
		if next.After(schedule.until) {
			schedule.until = next
		}
		schedule.mu.Unlock()
	}
	return result, err
}

func startDepth(ctx context.Context, kind market.Kind, client binance.Client, target storage.BarTarget, cache *market.DepthCache, store *storage.Store, schedule *snapshotSchedule, logger *slog.Logger) func() {
	worker, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		cache.Set(target.ID, market.DepthView{Status: "WARMUP"})
		var diagnostics quoteQualityRecorder
		source := storage.MarketQualitySource{Market: kind, Component: "depth", Symbol: target.Symbol}
		observe := func(state string) {
			diagnostics.observeMarket(worker, store, logger, source, state, 0, time.Now())
		}
		for worker.Err() == nil {
			err := syncDepth(worker, kind, client, target, cache, schedule, observe, func(view market.DepthView) error {
				if kind != market.Spot || store == nil {
					return nil
				}
				for _, band := range view.Bands {
					if band.BasisPoints == 100 && band.BidDrop5m != nil {
						value := -*band.BidDrop5m
						return store.SaveRadarStats(worker, target.ID, view.AvailableAt, storage.RadarStats{BidDrop: &value})
					}
				}
				return nil
			})
			if worker.Err() != nil {
				return
			}
			cache.Set(target.ID, market.DepthView{Status: "GAP"})
			diagnostics.observeMarket(worker, store, logger, source, streamFailureStatus(err), quoteFailureCode(err), time.Now())
			logger.Debug("盘口重新同步", "kind", kind, "symbol", target.Symbol, "error", err)
			if !wait(worker, retryDelay(err, 3*time.Second)) {
				return
			}
		}
	}()
	return func() { cancel(); <-done }
}

func syncDepth(ctx context.Context, kind market.Kind, client binance.Client, target storage.BarTarget, cache *market.DepthCache, schedule *snapshotSchedule, observe func(string), record func(market.DepthView) error) error {
	worker, cancel := context.WithCancel(ctx)
	defer cancel()
	updates := make(chan market.DepthUpdate, 128)
	done := make(chan error, 1)
	go func() {
		done <- client.DepthStream(worker, target.Symbol, func(update market.DepthUpdate) error {
			select {
			case updates <- update:
				return nil
			default:
				return market.ErrDepthGap
			}
		})
	}()
	defer func() { cancel(); <-done }()
	var initial market.DepthUpdate
	select {
	case <-worker.Done():
		return worker.Err()
	case err := <-done:
		done <- err
		return err
	case initial = <-updates:
	}
	snapshot, err := schedule.snapshot(worker, client, target.Symbol)
	if err != nil {
		return err
	}
	book, err := market.NewDepthBook(kind, target.Tick, snapshot)
	if err != nil {
		return fmt.Errorf("%w: %w", market.ErrDepthGap, err)
	}
	if kind == market.Spot && !book.CoversOnePercent() {
		expanded, err := schedule.snapshotLimit(worker, client, target.Symbol, 5000)
		if err == nil {
			if deeper, err := market.NewDepthBook(kind, target.Tick, expanded); err == nil {
				book = deeper
			}
		}
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	bridgingSince := time.Now()
	series := depthSeries{}
	var lastStatHour int64
	apply := func(update market.DepthUpdate) error {
		if update.At > time.Now().UnixMilli() {
			return market.ErrDepthGap
		}
		applied, err := book.Apply(update)
		if err != nil {
			return fmt.Errorf("%w: %w", market.ErrDepthGap, err)
		}
		if !applied {
			return nil
		}
		now := time.Now().UnixMilli()
		if now-series.last < 1000 {
			return nil
		}
		view := book.View(now)
		if !market.FreshDepth(view, now) {
			cache.Set(target.ID, market.DepthView{Status: "STALE", ObservedAt: view.ObservedAt, AvailableAt: now})
			series = depthSeries{last: now}
			observe("stale")
			return nil
		}
		series.record(&view)
		cache.Set(target.ID, view)
		observe("healthy")
		if hour := now / 3600000; record != nil && lastStatHour != hour {
			for _, band := range view.Bands {
				if band.BasisPoints == 100 && band.BidDrop5m != nil {
					if err := record(view); err != nil {
						return fmt.Errorf("%w: %w", errMarketProcessing, err)
					}
					lastStatHour = hour
					break
				}
			}
		}
		return nil
	}
	if err := apply(initial); err != nil {
		return err
	}
	for {
		select {
		case <-worker.Done():
			return worker.Err()
		case err := <-done:
			done <- err
			return err
		case <-ticker.C:
			now := time.Now()
			if now.Sub(bridgingSince) > 20*time.Second && cache.Get(target.ID, now.UnixMilli()).Status != "OK" {
				observe("stale")
			}
		case update := <-updates:
			if err := apply(update); err != nil {
				return err
			}
		}
	}
}

type depthPoint struct {
	at     int64
	amount float64
}
type depthSeries struct {
	last, since int64
	history     map[int][]depthPoint
}

func (series *depthSeries) record(view *market.DepthView) {
	if series.since == 0 || view.AvailableAt-series.last > 15000 {
		series.since = view.AvailableAt
		series.history = map[int][]depthPoint{}
	}
	series.last = view.AvailableAt
	view.ContinuousSince = series.since
	for index := range view.Bands {
		band := &view.Bands[index]
		if band.Bid == nil {
			delete(series.history, band.BasisPoints)
			continue
		}
		samples := series.history[band.BasisPoints]
		for len(samples) > 0 && samples[0].at < view.AvailableAt-300000 {
			samples = samples[1:]
		}
		if len(samples) > 0 && samples[0].at <= view.AvailableAt-285000 {
			values := make([]float64, len(samples))
			for index, point := range samples {
				values[index] = point.amount
			}
			slices.Sort(values)
			middle := len(values) / 2
			median := values[middle]
			if len(values)%2 == 0 {
				median = (median + values[middle-1]) / 2
			}
			if median > 0 {
				change := *band.Bid/median - 1
				band.BidDrop5m = &change
			}
		}
		series.history[band.BasisPoints] = append(samples, depthPoint{view.AvailableAt, *band.Bid})
	}
}
