package ingest

import (
	"context"
	"log/slog"
	"talon/internal/storage"
	"time"
)

func RunArchive(ctx context.Context, store *storage.Store, logger *slog.Logger) {
	report, err := store.RecoverArchive(ctx)
	if err != nil && ctx.Err() == nil {
		logger.Warn("归档恢复检查失败", "error", err)
	} else if report.Missing > 0 || report.Quarantined > 0 {
		logger.Warn("归档恢复检查发现异常", "missing_or_wrong_size", report.Missing, "quarantined", report.Quarantined)
	}
	if report.Retired > 0 {
		logger.Info("已清理待回收归档", "retired", report.Retired)
	}
	for wait(ctx, time.Minute) {
		for batch := 0; batch < 4 && ctx.Err() == nil; batch++ {
			count, err := store.ArchiveBars(ctx, time.Now().UTC().Truncate(24*time.Hour).Add(-48*time.Hour))
			if err != nil {
				if ctx.Err() == nil {
					logger.Warn("K 线归档暂停", "error", err)
				}
				break
			}
			if count == 0 {
				break
			}
		}
		operation, cancel := context.WithTimeout(ctx, 5*time.Second)
		compacted, err := store.CompactArchive(operation, time.Now())
		cancel()
		if err != nil && ctx.Err() == nil {
			logger.Warn("K 线降采样暂缓", "error", err)
		} else if compacted.RemovedRows > 0 {
			logger.Info("K 线已降采样", "source_interval_ms", compacted.SourceInterval, "target_interval_ms", compacted.TargetInterval, "rows_removed", compacted.RemovedRows, "saved_bytes", compacted.SavedBytes)
		}
		if !wait(ctx, 9*time.Minute) {
			return
		}
	}
}
