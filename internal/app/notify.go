package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"talon/internal/notify"
	"talon/internal/storage"
	"time"
)

func notificationChannels(online bool) ([]notify.Channel, error) {
	var channels []notify.Channel
	if !online {
		return channels, nil
	}
	for _, entry := range []struct{ kind, variable string }{{"feishu", "TALON_FEISHU_WEBHOOK"}, {"webhook", "TALON_ALERT_WEBHOOK"}} {
		value := os.Getenv(entry.variable)
		if value == "" {
			continue
		}
		channel, err := notify.NewChannel(entry.kind, value)
		if err != nil {
			return nil, errors.New(entry.variable + " 配置无效：" + err.Error())
		}
		channels = append(channels, channel)
	}
	return channels, nil
}

func externalTargets(channels []notify.Channel) []storage.ExternalTarget {
	targets := make([]storage.ExternalTarget, 0, len(channels))
	for _, channel := range channels {
		targets = append(targets, storage.ExternalTarget{Channel: channel.Kind, Profile: channel.Key})
	}
	return targets
}

func runNotifications(ctx context.Context, store *storage.Store, channels []notify.Channel, logger *slog.Logger) {
	if err := store.RecoverExternal(ctx); err != nil {
		if ctx.Err() == nil {
			logger.Warn("恢复外部通知队列失败", "error", err)
		}
		return
	}
	maps := make(map[string]notify.Channel, len(channels))
	for _, channel := range channels {
		maps[channel.Key] = channel
	}
	targets := externalTargets(channels)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		for attempt := 0; attempt < 6 && ctx.Err() == nil; attempt++ {
			job, err := store.ClaimExternal(ctx, time.Now().UnixMilli(), targets)
			if err != nil {
				if ctx.Err() == nil {
					logger.Warn("领取外部通知失败", "error", err)
				}
				break
			}
			if job.ID == 0 {
				break
			}
			result := maps[job.Profile].Deliver(ctx, job.Message, time.Now())
			settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			err = store.FinishExternal(settle, job, result, time.Now())
			cancel()
			if err != nil {
				logger.Warn("保存外部通知结果失败", "delivery", job.ID, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func registerNotifications(mux *http.ServeMux, store *storage.Store, channels []notify.Channel) {
	mux.HandleFunc("GET /api/v1/notification-channels", func(w http.ResponseWriter, r *http.Request) {
		result := map[string]bool{"station": true, "feishu": false, "webhook": false}
		for _, channel := range channels {
			result[channel.Kind] = true
		}
		writeJSON(w, 200, map[string]any{"data": result})
	})
	mux.HandleFunc("GET /api/v1/strategy-signals/{id}/deliveries", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_signal_id", "信号标识无效")
			return
		}
		rows, err := store.ExternalStatuses(r.Context(), id)
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": rows})
	})
}
