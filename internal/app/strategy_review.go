package app

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"talon/internal/storage"
	"talon/internal/strategy"
	"time"
)

func registerStrategyReview(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/strategy-review", func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		origin := params.Get("origin")
		if origin == "" {
			origin = "live"
		}
		if origin != "live" && origin != "backfill" {
			apiError(w, 400, "invalid_review_origin", "请选择 live 或 backfill")
			return
		}
		group := params.Get("sample_group")
		if group != "" && !strategy.ValidSampleGroup(group) {
			apiError(w, 400, "invalid_sample_group", "样本分类无效")
			return
		}
		asOf := time.Now().UnixMilli()
		if raw := params.Get("as_of"); raw != "" {
			value, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || value <= 0 || value > asOf {
				apiError(w, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = value
		}
		query := store.StrategyReviewByGroup
		if origin == "backfill" {
			query = store.StrategyBackfillReview
		}
		rows, err := query(r.Context(), asOf, group)
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"data": rows, "as_of": asOf, "origin": origin})
	})
	mux.HandleFunc("GET /api/v1/strategy-signals/{id}/feedback", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_signal_id", "信号标识无效")
			return
		}
		row, err := store.StrategyFeedback(r.Context(), id)
		if err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, row)
	})
	mux.HandleFunc("PUT /api/v1/strategy-signals/{id}/feedback", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_signal_id", "信号标识无效")
			return
		}
		var payload struct {
			Verdict string `json:"verdict"`
			Note    string `json:"note"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF || !slices.Contains([]string{"unreviewed", "useful", "false_positive"}, payload.Verdict) || len(payload.Note) > 1200 {
			apiError(w, 422, "invalid_feedback", "请提供有效标记及不超过 1200 字节的备注")
			return
		}
		feedback := storage.SignalFeedback{Verdict: payload.Verdict, Note: payload.Note, UpdatedAt: time.Now().UnixMilli()}
		if err := store.SaveStrategyFeedback(r.Context(), id, feedback); err != nil {
			strategyError(w, err)
			return
		}
		writeJSON(w, 200, feedback)
	})
}
