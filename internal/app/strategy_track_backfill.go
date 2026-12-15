package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"talon/internal/storage"
)

func registerStrategyTrackBackfills(mux *http.ServeMux, store *storage.Store) {
	const route = "/api/v1/strategy-signals/{id}/track-backfills"
	worker := make(chan struct{}, 1)
	mux.HandleFunc("POST "+route, func(w http.ResponseWriter, r *http.Request) {
		id, ok := backfillSignalID(w, r)
		if !ok {
			return
		}
		var input struct {
			Horizon int64 `json:"horizon_ms"`
			AsOf    int64 `json:"as_of"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF || input.Horizon <= 0 || input.AsOf <= 0 {
			apiError(w, 400, "invalid_track_backfill", "请提供有效期限和数据可见水位")
			return
		}
		select {
		case worker <- struct{}{}:
			defer func() { <-worker }()
		default:
			apiError(w, 429, "track_backfill_busy", "已有追踪补算正在运行")
			return
		}
		ctx, stop := context.WithTimeout(r.Context(), 15*time.Second)
		defer stop()
		ctx, end, ok := store.BeginOptionalResearch(ctx)
		if !ok {
			apiError(w, 503, "track_backfill_paused", "可选研究已暂停")
			return
		}
		defer end()
		row, created, err := store.BackfillStrategyTrack(ctx, id, input.Horizon, input.AsOf)
		switch {
		case errors.Is(err, storage.ErrTrackBackfillWindow):
			apiError(w, 422, "invalid_track_backfill_window", "数据水位须晚于到期宽限并且不晚于当前时刻")
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			apiError(w, 503, "track_backfill_unavailable", "追踪补算已中止或超时")
		case err != nil:
			strategyError(w, err)
		default:
			status := http.StatusOK
			if created {
				status = http.StatusCreated
			}
			writeJSON(w, status, map[string]any{"data": row})
		}
	})
	mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
		id, ok := backfillSignalID(w, r)
		if !ok {
			return
		}
		params := r.URL.Query()
		limit, before, err := pageParams(params.Get("limit"), params.Get("cursor"))
		if err != nil || limit > 100 {
			apiError(w, 400, "invalid_backfill_page", "追踪补算分页参数无效")
			return
		}
		rows, err := store.StrategyTrackBackfills(r.Context(), id, before, limit+1)
		if err == nil && len(rows) == 0 {
			_, err = store.StrategySignal(r.Context(), id, time.Now().UnixMilli())
		}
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
}

func backfillSignalID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		apiError(w, 400, "invalid_signal_id", "信号标识无效")
		return 0, false
	}
	return id, true
}
