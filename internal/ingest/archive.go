package ingest

import (
	"context"
	"log/slog"
	"talon/internal/storage"
	"time"
)

func RunArchive(ctx context.Context, store *storage.Store, logger *slog.Logger) {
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
		if !wait(ctx, 9*time.Minute) {
			return
		}
	}
}
