package ingest

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

func runDerivatives(ctx context.Context, client binance.Client, store *storage.Store, logger *slog.Logger) {
	for ctx.Err() == nil {
		next := time.Now().Add(time.Minute)
		err := sampleDerivatives(ctx, client, store)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.Warn("永续统计采样失败", "error", err)
			next = time.Now().Add(retryDelay(err, time.Minute))
		}
		if !wait(ctx, max(5*time.Second, time.Until(next))) {
			return
		}
	}
}

func runRatios(ctx context.Context, client binance.Client, store *storage.Store, logger *slog.Logger) {
	for ctx.Err() == nil {
		err := sampleRatios(ctx, client, store)
		if err != nil && ctx.Err() == nil {
			logger.Warn("永续持仓比采样失败", "error", err)
		}
		if !wait(ctx, retryDelay(err, 5*time.Minute)) {
			return
		}
	}
}

func sampleRatios(ctx context.Context, client binance.Client, store *storage.Store) error {
	targets, err := store.MonitorTargetsAtLevel(ctx, market.Perpetual, 20, 3)
	if err != nil {
		return err
	}
	for _, target := range targets {
		rows, err := client.PositionRatios(ctx, target.Symbol)
		if writeErr := store.SaveRatios(ctx, target.ID, rows); writeErr != nil {
			return writeErr
		}
		if err != nil {
			return err
		}
		if !wait(ctx, 250*time.Millisecond) {
			return ctx.Err()
		}
	}
	return nil
}

func sampleDerivatives(ctx context.Context, client binance.Client, store *storage.Store) error {
	targets, err := store.MonitoredTargets(ctx, market.Perpetual, watchedBarLimit)
	if err != nil {
		return err
	}
	var failures error
	for index, target := range targets {
		if index != 0 && !wait(ctx, 250*time.Millisecond) {
			return errors.Join(failures, ctx.Err())
		}
		ctxRequest, cancel := context.WithTimeout(ctx, 5*time.Second)
		sample, err := client.Derivatives(ctxRequest, target.Symbol)
		cancel()
		if err != nil {
			if historySourceLimited(err) || ctx.Err() != nil {
				return errors.Join(err, failures)
			}
			failures = errors.Join(failures, err)
			continue
		}
		if err := store.SaveDerivative(ctx, target.ID, sample, time.Now().Add(-7*24*time.Hour).UnixMilli()); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		rows, err := store.Derivatives(ctx, target.ID, now, 30)
		if err != nil {
			return err
		}
		if err := store.ApplyAnomalies(ctx, target.ID, market.DerivativeAnomalies(rows, now)); err != nil {
			return err
		}
		var fundingAbs *float64
		if value, err := strconv.ParseFloat(sample.FundingRate, 64); err == nil && now-sample.FundingObservedAt <= 180000 {
			value = math.Abs(value)
			fundingAbs = &value
		}
		if now-sample.ObservedAt <= 180000 {
			if err := store.SaveRadarStats(ctx, target.ID, now, storage.RadarStats{FundingAbs: fundingAbs, OIChange: market.OpenInterestChange(rows, now)}); err != nil {
				return err
			}
		}
	}
	return failures
}
