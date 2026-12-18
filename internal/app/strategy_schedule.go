package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

func runStrategySchedule(ctx context.Context, store *storage.Store, logger *slog.Logger) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	type evaluation struct {
		id       string
		revision int
	}
	completed := map[evaluation]int64{}
	for ctx.Err() == nil {
		now := time.Now().UTC()
		if err := store.DeliverStrategyAlerts(ctx, now.UnixMilli()); err != nil && ctx.Err() == nil {
			logger.Warn("发出站内策略提醒失败", "error", err)
		}
		rules, err := store.StrategyRules(ctx, true)
		if err != nil && ctx.Err() == nil {
			logger.Warn("读取运行中的策略失败", "error", err)
		}
		active := map[evaluation]bool{}
		for _, rule := range rules {
			key := evaluation{rule.ID, rule.Revision}
			active[key] = true
			step := market.Interval(strings.TrimPrefix(rule.Tree.Clock, "close:"))
			if step <= 0 {
				continue
			}
			grace := 20 * time.Second
			if step == 15*time.Minute {
				grace = 2 * time.Minute
			}
			cutoff := now.Add(-grace).Truncate(step).UnixMilli()
			if cutoff < rule.ChangedAt || completed[key] >= cutoff {
				continue
			}
			asOf := cutoff + grace.Milliseconds()
			if err := evaluateStrategyWindow(ctx, store, rule, cutoff, asOf, step.Milliseconds()); err != nil {
				if ctx.Err() == nil {
					logger.Warn("策略窗口评估失败", "rule", rule.ID, "error", err)
				}
				continue
			}
			completed[key] = cutoff
		}
		for key := range completed {
			if !active[key] {
				delete(completed, key)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runTrackingSchedule(ctx context.Context, store *storage.Store, logger *slog.Logger) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		trackDue(ctx, store, logger, time.Now().UnixMilli())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func trackDue(ctx context.Context, store *storage.Store, logger *slog.Logger, now int64) {
	started := time.Now()
	for range 16 {
		if ctx.Err() != nil {
			return
		}
		current := now + time.Since(started).Milliseconds()
		claim, stopClaim := context.WithTimeout(ctx, time.Second)
		task, found, err := store.ClaimDueTrack(claim, current)
		stopClaim()
		if err != nil && ctx.Err() == nil {
			logger.Warn("领取到期策略追踪失败", "error", err)
		}
		if err != nil || !found {
			return
		}
		asOf := task.Due + time.Minute.Milliseconds()
		operation, cancel := context.WithTimeout(ctx, 4*time.Second)
		err = store.FinishTrack(operation, task, asOf)
		cancel()
		if err != nil && ctx.Err() == nil && !errors.Is(err, storage.ErrTrackLeaseLost) {
			logger.Warn("计算信号追踪失败", "signal", task.Signal, "error", err)
			retry, stop := context.WithTimeout(ctx, time.Second)
			deferErr := store.DeferTrack(retry, task, now+time.Since(started).Milliseconds())
			stop()
			if deferErr != nil && ctx.Err() == nil && !errors.Is(deferErr, storage.ErrTrackLeaseLost) {
				logger.Warn("记录信号追踪退避失败", "signal", task.Signal, "error", deferErr)
			}
		}
	}
}

func evaluateStrategyWindow(ctx context.Context, store *storage.Store, rule storage.StrategyRule, cutoff, asOf, step int64) error {
	rows, err := scanStrategy(ctx, store, rule.Tree, nil, cutoff, asOf, 0)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := store.RecordStrategyEvaluationWithEscalation(ctx, rule, row.InstrumentID, cutoff, asOf, step, row.Evidence, row.Final, row.Escalation); err != nil {
			return err
		}
	}
	return nil
}
