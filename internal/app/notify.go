package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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
	configured := map[string]bool{"feishu": false, "webhook": false}
	for _, channel := range channels {
		configured[channel.Kind] = true
	}
	mux.HandleFunc("GET /api/v1/notification-channels", func(w http.ResponseWriter, r *http.Request) {
		states, err := store.NotificationChannelStates(r.Context())
		if err != nil {
			apiError(w, 500, "channel_read_failed", "读取通知渠道失败")
			return
		}
		result := map[string]bool{"station": true}
		for _, channel := range []string{"feishu", "webhook"} {
			result[channel] = configured[channel] && states[channel].Enabled
		}
		writeJSON(w, 200, map[string]any{"data": result, "states": states, "configured": configured})
	})
	mux.HandleFunc("PUT /api/v1/channels/{id}", func(w http.ResponseWriter, r *http.Request) {
		channel := r.PathValue("id")
		if channel != "feishu" && channel != "webhook" {
			apiError(w, 404, "channel_not_found", "没有可管理的外部通知渠道")
			return
		}
		var input struct {
			Enabled  *bool  `json:"enabled"`
			Revision *int64 `json:"revision"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF || input.Enabled == nil || input.Revision == nil || *input.Revision < 0 {
			apiError(w, 400, "invalid_channel_state", "需要启用状态和当前修订号")
			return
		}
		if *input.Enabled && !configured[channel] {
			apiError(w, 422, "channel_unconfigured", "当前进程没有已授权的渠道配置")
			return
		}
		state, err := store.SetNotificationChannel(r.Context(), channel, *input.Enabled, *input.Revision, time.Now().UnixMilli())
		switch {
		case errors.Is(err, storage.ErrConflict):
			apiError(w, 409, "channel_revision_conflict", "通知渠道已更新，请刷新后重试")
		case err != nil:
			apiError(w, 500, "channel_write_failed", "保存通知渠道失败")
		default:
			writeJSON(w, 200, map[string]any{"data": state, "configured": configured[channel]})
		}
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
