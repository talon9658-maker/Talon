package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"talon/internal/news"
	"talon/internal/storage"
	"time"
)

func registerCalendar(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/calendar", func(writer http.ResponseWriter, request *http.Request) {
		now := time.Now().UnixMilli()
		asOf := now
		if raw := request.URL.Query().Get("as_of"); raw != "" {
			value, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || value <= 0 || value > now {
				apiError(writer, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = value
		}
		entries, err := store.Calendar(request.Context(), asOf)
		if err != nil {
			apiError(writer, 500, "calendar_read_failed", "读取事件日历失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": entries, "as_of": asOf})
	})
	mux.HandleFunc("PUT /api/v1/calendar/{key}", func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			Title      string `json:"title"`
			Category   string `json:"category"`
			URL        string `json:"url"`
			TimeZone   string `json:"time_zone"`
			LocalDate  string `json:"local_date"`
			LocalTime  string `json:"local_time"`
			Prior      string `json:"prior"`
			Forecast   string `json:"forecast"`
			Actual     string `json:"actual"`
			Importance int    `json:"importance"`
			AssetID    string `json:"asset_id"`
			Cancelled  bool   `json:"cancelled"`
			Revision   *int   `json:"revision"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || payload.Revision == nil || *payload.Revision < 0 || decoder.Decode(new(any)) != io.EOF {
			apiError(writer, 400, "invalid_calendar_entry", "日历内容或版本无效")
			return
		}
		stamp, err := news.LocalSchedule(payload.LocalDate, payload.LocalTime, payload.TimeZone)
		if err != nil {
			apiError(writer, 422, "invalid_schedule", err.Error())
			return
		}
		entry := news.CalendarEntry{Key: request.PathValue("key"), Source: "manual", Title: payload.Title, Category: payload.Category, URL: payload.URL, TimeZone: payload.TimeZone, LocalDate: payload.LocalDate, ScheduledAt: stamp, Prior: payload.Prior, Forecast: payload.Forecast, Actual: payload.Actual, Importance: payload.Importance, AssetID: payload.AssetID, Cancelled: payload.Cancelled}
		if err := entry.Validate(); err != nil {
			apiError(writer, 422, "invalid_calendar_entry", err.Error())
			return
		}
		version, err := store.SaveCalendarManual(request.Context(), entry, *payload.Revision, time.Now().UnixMilli())
		switch {
		case errors.Is(err, storage.ErrConflict):
			apiError(writer, 409, "revision_conflict", "日历版本已变更，请刷新")
		case errors.Is(err, storage.ErrNotFound):
			apiError(writer, 404, "asset_not_found", "资产不存在")
		case err != nil:
			apiError(writer, 500, "calendar_write_failed", "保存日历事件失败")
		default:
			writeJSON(writer, 200, version)
		}
	})
	mux.HandleFunc("GET /api/v1/calendar-reminders", func(writer http.ResponseWriter, request *http.Request) {
		rows, err := store.CalendarReminders(request.Context())
		if err != nil {
			apiError(writer, 500, "calendar_reminders_read_failed", "读取日历提醒失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": rows})
	})
}
