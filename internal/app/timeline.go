package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

type timelineCursor struct {
	Filter storage.TimelineFilter `json:"filter"`
	Before storage.TimelineKey    `json:"before"`
}

func timelineKind(kind string) bool {
	switch kind {
	case "anomaly", "news", "signal", "calendar":
		return true
	}
	return false
}

func registerTimeline(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/episodes", func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		limit, _, err := pageParams(params.Get("limit"), "")
		if err != nil || limit > 100 {
			apiError(w, 400, "invalid_timeline_limit", "时间线每页最多 100 条")
			return
		}
		var cursor timelineCursor
		if raw := params.Get("cursor"); raw != "" {
			var payload []byte
			if len(raw) <= 1024 {
				payload, err = base64.RawURLEncoding.DecodeString(raw)
			}
			if err != nil || json.Unmarshal(payload, &cursor) != nil || cursor.Filter.AsOf <= 0 || cursor.Before.AvailableAt <= 0 || !timelineKind(cursor.Before.Kind) || cursor.Before.ID == "" {
				apiError(w, 400, "invalid_timeline_cursor", "时间线游标无效")
				return
			}
		}
		now := time.Now().UnixMilli()
		filter := storage.TimelineFilter{AsOf: now, Kind: params.Get("kind")}
		if cursor.Filter.AsOf != 0 {
			filter.AsOf = cursor.Filter.AsOf
		}
		if raw := params.Get("as_of"); raw != "" {
			filter.AsOf, err = strconv.ParseInt(raw, 10, 64)
		}
		if err != nil || filter.AsOf <= 0 || filter.AsOf > now {
			apiError(w, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
			return
		}
		duration := 24 * time.Hour
		switch params.Get("window") {
		case "", "24h":
		case "1h":
			duration = time.Hour
		case "7d":
			duration = 7 * 24 * time.Hour
		case "30d":
			duration = 30 * 24 * time.Hour
		default:
			apiError(w, 400, "invalid_timeline_window", "时间线窗口应为 1h、24h、7d 或 30d")
			return
		}
		filter.From = max(0, filter.AsOf-duration.Milliseconds())
		if scope := params.Get("scope"); scope != "" && scope != "all" {
			filter.Market = market.Kind(scope)
			if !validKind(filter.Market) {
				apiError(w, 400, "invalid_timeline_scope", "时间线市场范围无效")
				return
			}
		}
		if filter.Kind != "" && !timelineKind(filter.Kind) {
			apiError(w, 400, "invalid_timeline_kind", "时间线事件类型无效")
			return
		}
		if raw := params.Get("asset_id"); raw != "" {
			filter.AssetID, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || filter.AssetID <= 0 {
				apiError(w, 400, "invalid_asset_id", "资产标识无效")
				return
			}
		}
		if cursor.Filter.AsOf != 0 && (cursor.Filter != filter || cursor.Before.AvailableAt < filter.From || cursor.Before.AvailableAt > filter.AsOf) {
			apiError(w, 409, "timeline_cursor_conflict", "游标与当前时间线条件不匹配")
			return
		}
		rows, next, incomplete, err := store.Timeline(r.Context(), filter, cursor.Before, limit)
		if errors.Is(err, storage.ErrNotFound) {
			apiError(w, 404, "asset_not_found", "资产不存在")
			return
		}
		if err != nil {
			apiError(w, 500, "timeline_read_failed", "读取事件时间线失败")
			return
		}
		for index := range rows {
			rows[index].DetailPath = "/api/v1" + rows[index].DetailPath + "?as_of=" + strconv.FormatInt(filter.AsOf, 10)
		}
		result := map[string]any{"data": rows, "as_of": filter.AsOf, "from": filter.From, "next_cursor": "", "incomplete": incomplete}
		if next != nil {
			payload, err := json.Marshal(timelineCursor{Filter: filter, Before: *next})
			if err != nil {
				apiError(w, 500, "timeline_cursor_failed", "无法生成时间线游标")
				return
			}
			result["next_cursor"] = base64.RawURLEncoding.EncodeToString(payload)
		}
		writeJSON(w, 200, result)
	})
}
