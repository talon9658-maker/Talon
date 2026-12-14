package ingest

import (
	"context"
	"log/slog"
	"talon/internal/news"
	"talon/internal/storage"
	"time"
)

var calendarSource = news.Source{Key: "fomc_calendar", Name: "美联储会议日历", Category: "macro", URL: news.FOMCURL}

func RunCalendar(ctx context.Context, store *storage.Store, logger *slog.Logger, online bool) {
	for ctx.Err() == nil {
		if err := store.EmitCalendarReminders(ctx, time.Now().UnixMilli()); err != nil && ctx.Err() == nil {
			logger.Warn("生成日历提醒失败", "error", err)
		}
		if online {
			refreshFOMC(ctx, store, logger)
		}
		if !wait(ctx, 30*time.Second) {
			return
		}
	}
}

func refreshFOMC(ctx context.Context, store *storage.Store, logger *slog.Logger) {
	source, err := store.NewsSource(ctx, calendarSource)
	if err != nil || source.NextAt > time.Now().UnixMilli() || ctx.Err() != nil {
		return
	}
	entries, response, err := news.FetchFOMC(ctx, source)
	if ctx.Err() != nil {
		return
	}
	now := time.Now()
	source.CheckedAt = now.UnixMilli()
	if err != nil {
		source.Status, source.Error = "unavailable", err.Error()
		source.NextAt = max(now.Add(time.Hour).UnixMilli(), response.RetryAt.UnixMilli())
		entries = nil
	} else {
		source.Status, source.Error = "ready", ""
		source.SuccessAt = source.CheckedAt
		source.NextAt = now.Add(24 * time.Hour).UnixMilli()
		source.ETag, source.LastModified = response.ETag, response.LastModified
	}
	if err := store.SaveCalendarSource(ctx, source, entries); err != nil && ctx.Err() == nil {
		logger.Warn("保存美联储日历失败", "error", err)
	}
}
