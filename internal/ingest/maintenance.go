package ingest

import (
	"context"
	"errors"
	"log/slog"
	"runtime/metrics"
	"talon/internal/storage"
	"time"
)

func RunAnomalyFollowups(ctx context.Context, store *storage.Store, logger *slog.Logger) {
	memory := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}, {Name: "/gc/gomemlimit:bytes"}}
	for ctx.Err() == nil {
		metrics.Read(memory)
		if !store.ResearchStatus().Paused && followupMemoryHeadroom(memory[0].Value.Uint64(), memory[1].Value.Uint64(), memory[2].Value.Uint64()) {
			operation, cancel := context.WithTimeout(ctx, 3*time.Second)
			err := store.CaptureAnomalyFollowups(operation, time.Now())
			cancel()
			if err != nil && !errors.Is(err, context.Canceled) && ctx.Err() == nil {
				logger.Warn("异动后续采样暂缓", "error", err)
			}
		}
		if !wait(ctx, 5*time.Second) {
			return
		}
	}
}

func followupMemoryHeadroom(total, released, limit uint64) bool {
	return total <= released || total-released < limit-limit/10
}

func RunStorageSampling(ctx context.Context, store *storage.Store, logger *slog.Logger) {
	for ctx.Err() == nil {
		operation, cancel := context.WithTimeout(ctx, 10*time.Second)
		now := time.Now()
		err := errors.Join(store.SampleStorageUse(operation, now), store.PruneAnomalyFollowups(operation, now), store.PruneTradeAmountHistory(operation, now), store.PruneTradeReplayHours(operation, now), store.PruneQuoteQuality(operation, now))
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) && ctx.Err() == nil {
			logger.Warn("统计数据目录增长或回收过期摘要失败", "error", err)
		}
		if !wait(ctx, 15*time.Minute) {
			return
		}
	}
}

func RunBackupRotation(ctx context.Context, store *storage.Store, logger *slog.Logger) {
	for wait(ctx, 10*time.Minute) {
		operation, cancel := context.WithTimeout(ctx, 5*time.Minute)
		result, err := store.RotateBackups(operation, time.Now())
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.Warn("自动备份暂缓", "error", err)
		} else if result.Created != "" || result.Removed > 0 {
			logger.Info("自动备份已轮换", "new", result.Created, "removed", result.Removed, "retained", result.Retained)
		}
		if !wait(ctx, 50*time.Minute) {
			return
		}
	}
}
