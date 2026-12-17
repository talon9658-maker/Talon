package app

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"talon/internal/storage"
)

func registerStrategyAlerts(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/alerts/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_alert_id", "提醒标识无效")
			return
		}
		alert, err := store.StrategyAlert(r.Context(), id)
		if err != nil {
			strategyError(w, err)
			return
		}
		signalID, err := strconv.ParseInt(alert.SignalID, 10, 64)
		if err != nil {
			apiError(w, 500, "alert_signal_invalid", "提醒关联的信号无效")
			return
		}
		signal, err := store.StrategySignal(r.Context(), signalID, time.Now().UnixMilli())
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": alert, "signal": signal})
	})
	mux.HandleFunc("GET /api/v1/alerts/{id}/actions", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_alert_id", "提醒标识无效")
			return
		}
		limit, before, err := pageParams(r.URL.Query().Get("limit"), r.URL.Query().Get("cursor"))
		if err != nil || limit > 100 {
			apiError(w, 400, "invalid_alert_action_page", "动作历史每页最多 100 条，游标必须为正整数")
			return
		}
		actions, err := store.StrategyAlertActions(r.Context(), id, before, limit+1)
		if err != nil {
			strategyError(w, err)
			return
		}
		next := ""
		if len(actions) > limit {
			actions = actions[:limit]
			next = actions[limit-1].ID
		}
		writeJSON(w, 200, map[string]any{"data": actions, "next_cursor": next})
	})
	mux.HandleFunc("GET /api/v1/alerts", func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		limit, before, err := pageParams(params.Get("limit"), params.Get("cursor"))
		if err != nil || limit > 100 {
			apiError(w, 400, "invalid_alert_page", "提醒分页上限为 100 条，游标必须为正整数")
			return
		}
		rows, err := store.StrategyAlertPage(r.Context(), before, limit+1)
		if err != nil {
			strategyError(w, err)
			return
		}
		next := ""
		if len(rows) > limit {
			rows = rows[:limit]
			next = rows[limit-1].ID
		}
		writeJSON(w, 200, map[string]any{"data": rows, "next_cursor": next})
	})
	mux.HandleFunc("POST /api/v1/alerts/{id}/actions", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_alert_id", "提醒标识无效")
			return
		}
		var payload struct {
			Action   string `json:"action"`
			Revision *int   `json:"revision"`
			Until    *int64 `json:"until"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF {
			apiError(w, 400, "invalid_alert_payload", "提醒操作请求无效")
			return
		}
		now := time.Now()
		change := storage.StrategyAlertAction{Action: payload.Action}
		valid := false
		switch payload.Action {
		case "ack", "ignore", "resolve":
			valid = payload.Until == nil
		case "mute":
			valid = payload.Until != nil && *payload.Until > now.UnixMilli() && *payload.Until <= now.Add(24*time.Hour).UnixMilli()
			if valid {
				change.Until = *payload.Until
			}
		}
		if !valid || payload.Revision == nil || *payload.Revision < 0 {
			apiError(w, 422, "invalid_alert_action", "请提供有效动作与修订号，静默截止须在未来 24 小时内")
			return
		}
		change.Revision = *payload.Revision
		alert, err := store.ApplyStrategyAlertAction(r.Context(), id, change, now.UnixMilli())
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": alert})
	})
}
