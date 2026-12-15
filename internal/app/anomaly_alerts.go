package app

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"talon/internal/storage"
)

func registerAnomalyAlerts(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/anomaly-alerts", func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		limit, before, err := pageParams(params.Get("limit"), params.Get("cursor"))
		if err != nil || limit > 100 {
			apiError(w, 400, "invalid_anomaly_alert_page", "异动提醒分页参数无效")
			return
		}
		rows, err := store.AnomalyAlertPage(r.Context(), before, limit+1)
		if err != nil {
			apiError(w, 500, "anomaly_alert_read_failed", "读取异动提醒失败")
			return
		}
		next := ""
		if len(rows) > limit {
			rows = rows[:limit]
			next = rows[limit-1].ID
		}
		writeJSON(w, 200, map[string]any{"data": rows, "next_cursor": next})
	})
	mux.HandleFunc("PUT /api/v1/anomaly-alerts/{id}/ack", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_anomaly_alert_id", "异动提醒标识无效")
			return
		}
		at, err := store.AcknowledgeAnomalyAlert(r.Context(), id, time.Now().UnixMilli())
		switch {
		case errors.Is(err, storage.ErrNotFound):
			apiError(w, 404, "anomaly_alert_not_found", "异动提醒不存在")
		case err != nil:
			apiError(w, 500, "anomaly_alert_ack_failed", "确认异动提醒失败")
		default:
			writeJSON(w, 200, map[string]int64{"acknowledged_at": at})
		}
	})
}
