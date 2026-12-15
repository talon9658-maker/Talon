package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"talon/internal/news"
	"talon/internal/storage"
	"time"
)

func registerCalendar(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/calendar/{source}/{key}", func(w http.ResponseWriter, r *http.Request) {
		source := r.PathValue("source")
		if source != "manual" && source != "fomc" {
			apiError(w, 400, "invalid_calendar_source", "日历来源无效")
			return
		}
		asOf := time.Now().UnixMilli()
		if raw := r.URL.Query().Get("as_of"); raw != "" {
			stamp, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || stamp <= 0 || stamp > asOf {
				apiError(w, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = stamp
		}
		row, err := store.CalendarEvent(r.Context(), source, r.PathValue("key"), asOf)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			apiError(w, 404, "calendar_event_not_found", "该时点没有可见日历事件")
		case err != nil:
			apiError(w, 500, "calendar_read_failed", "读取事件日历失败")
		default:
			writeJSON(w, 200, map[string]any{"data": row, "as_of": asOf})
		}
	})
	mux.HandleFunc("GET /api/v1/calendar", func(writer http.ResponseWriter, request *http.Request) {
		now := time.Now().UnixMilli()
		asOf := now
		params := request.URL.Query()
		if raw := params.Get("as_of"); raw != "" {
			value, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || value <= 0 || value > now {
				apiError(writer, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = value
		}
		filter := storage.CalendarFilter{Category: params.Get("category")}
		if filter.Category != "" && !news.ValidCategory(filter.Category) {
			apiError(writer, 400, "invalid_calendar_category", "事件分类无效")
			return
		}
		if !readEventFilters(writer, params, &filter.AssetID, &filter.From, &filter.To) {
			return
		}
		entries, err := store.FilterCalendar(request.Context(), asOf, filter)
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

func readEventFilters(w http.ResponseWriter, params url.Values, asset, from, to *int64) bool {
	for _, field := range []struct {
		key   string
		value *int64
	}{{"asset_id", asset}, {"from", from}, {"to", to}} {
		if raw := params.Get(field.key); raw != "" {
			value, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || value <= 0 {
				apiError(w, 400, "invalid_event_filter", "资产及日期范围须为正整数")
				return false
			}
			*field.value = value
		}
	}
	if *from != 0 && *to != 0 && *to <= *from {
		apiError(w, 400, "invalid_event_filter", "日期范围无效")
		return false
	}
	return true
}
