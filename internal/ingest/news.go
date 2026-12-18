package ingest

import (
	"context"
	"log/slog"
	"talon/internal/news"
	"talon/internal/storage"
	"time"
)

func RunNews(ctx context.Context, store *storage.Store, logger *slog.Logger) {
	for ctx.Err() == nil {
		sources, err := store.NewsSources(ctx)
		if err != nil && ctx.Err() == nil {
			logger.Warn("读取新闻源状态失败", "error", err)
		}
		for _, source := range sources {
			if ctx.Err() != nil {
				return
			}
			if source.NextAt > time.Now().UnixMilli() {
				continue
			}
			result, err := news.Fetch(ctx, nil, source)
			if ctx.Err() != nil {
				return
			}
			checked := time.Now()
			source.CheckedAt = checked.UnixMilli()
			source.NextAt = max(checked.Add(5*time.Minute).UnixMilli(), result.RetryAt.UnixMilli())
			if err != nil {
				source.Status = "unavailable"
				source.Error = err.Error()
				result.Articles = nil
				source.NextAt = max(source.NextAt, checked.Add(15*time.Minute).UnixMilli())
			} else {
				source.Status, source.Error = "ready", ""
				source.SuccessAt = source.CheckedAt
				if result.SuccessAt > 0 {
					source.SuccessAt = result.SuccessAt
				}
				source.ETag, source.LastModified = result.ETag, result.LastModified
			}
			if err := store.SaveNews(ctx, source, result.Articles); err != nil && ctx.Err() == nil {
				logger.Warn("保存新闻来源失败", "source", source.Key, "error", err)
			}
		}
		if !wait(ctx, time.Minute) {
			return
		}
	}
}
