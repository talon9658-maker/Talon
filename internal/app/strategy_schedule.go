package app

import (
	"context"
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
		trackDue(ctx, store, logger, now.UnixMilli())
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

func trackDue(ctx context.Context, store *storage.Store, logger *slog.Logger, now int64) {
	tasks, err := store.DueTracks(ctx, now-(time.Minute).Milliseconds(), 16)
	if err != nil {
		if ctx.Err() == nil {
			logger.Warn("读取到期策略追踪失败", "error", err)
		}
		return
	}
	for _, task := range tasks {
		asOf := task.Due + time.Minute.Milliseconds()
		if err := store.FinishTrack(ctx, task, asOf); err != nil && ctx.Err() == nil {
			logger.Warn("计算信号追踪失败", "signal", task.Signal, "error", err)
		}
	}
}

func evaluateStrategyWindow(ctx context.Context, store *storage.Store, rule storage.StrategyRule, cutoff, asOf, step int64) error {
	rows, err := scanStrategy(ctx, store, rule.Tree, nil, cutoff, asOf, 0)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := store.RecordStrategyEvaluation(ctx, rule, row.InstrumentID, cutoff, asOf, step, row.Evidence, row.Final); err != nil {
			return err
		}
	}
	return nil
}
