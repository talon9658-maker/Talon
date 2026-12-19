package app

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func registerDerivatives(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/anomaly-episodes", func(writer http.ResponseWriter, request *http.Request) {
		rows, err := store.Episodes(request.Context(), 30)
		if err != nil {
			apiError(writer, 500, "episode_read_failed", "读取资产异动聚合失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": rows})
	})
	mux.HandleFunc("GET /api/v1/anomaly-episodes/{id}", func(writer http.ResponseWriter, request *http.Request) {
		id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_episode_id", "异动聚合标识无效")
			return
		}
		var asOf int64
		if raw := request.URL.Query().Get("as_of"); raw != "" {
			asOf, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || asOf <= 0 || asOf > time.Now().UnixMilli() {
				apiError(writer, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
		}
		row, err := store.EpisodeAsOf(request.Context(), id, asOf)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			apiError(writer, 404, "episode_not_found", "异动聚合不存在")
		case err != nil:
			apiError(writer, 500, "episode_read_failed", "读取资产异动聚合失败")
		default:
			writeJSON(writer, 200, map[string]any{"data": row})
		}
	})
	mux.HandleFunc("GET /api/v1/monitor-pool", func(writer http.ResponseWriter, request *http.Request) {
		now := time.Now().UnixMilli()
		rows, counts, err := store.MonitorPoolPlan(request.Context(), now)
		if err != nil {
			apiError(writer, 500, "monitor_read_failed", "读取监控池失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": rows, "sample_targets": counts, "collector_limit_per_market": market.DefaultCollectorLimit, "as_of": now})
	})
	mux.HandleFunc("GET /api/v1/monitor-pool/{asset_id}", func(writer http.ResponseWriter, request *http.Request) {
		id, err := strconv.ParseInt(request.PathValue("asset_id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_asset_id", "资产标识无效")
			return
		}
		now := time.Now().UnixMilli()
		plan, err := store.MonitorAssetPlan(request.Context(), id, now)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			apiError(writer, 404, "asset_not_found", "资产不存在")
		case err != nil:
			apiError(writer, 500, "monitor_read_failed", "读取监控采样计划失败")
		default:
			writeJSON(writer, 200, map[string]any{"data": plan, "as_of": now})
		}
	})
	mux.HandleFunc("PUT /api/v1/monitor-pool/{asset_id}/{level}", func(writer http.ResponseWriter, request *http.Request) {
		id, idErr := strconv.ParseInt(request.PathValue("asset_id"), 10, 64)
		level, levelErr := strconv.Atoi(request.PathValue("level"))
		if idErr != nil || id <= 0 || levelErr != nil || level < 1 || level > 4 {
			apiError(writer, 400, "invalid_monitor_level", "请提供资产和 L1–L4")
			return
		}
		err := store.SetMonitorLock(request.Context(), id, level, time.Now().UnixMilli())
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "asset_not_found", "资产不存在")
			return
		}
		if err != nil {
			apiError(writer, 500, "monitor_write_failed", "保存监控等级失败")
			return
		}
		writeJSON(writer, 200, map[string]int{"manual_level": level})
	})
	mux.HandleFunc("GET /api/v1/anomalies", func(writer http.ResponseWriter, request *http.Request) {
		var id int64
		if raw := request.URL.Query().Get("instrument_id"); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed <= 0 {
				apiError(writer, 400, "invalid_instrument", "请选择有效交易对")
				return
			}
			id = parsed
		}
		rows, err := store.InstrumentAnomalies(request.Context(), id, 100)
		if err != nil {
			apiError(writer, 500, "anomaly_read_failed", "读取异动记录失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": rows})
	})
	mux.HandleFunc("GET /api/v1/derivatives", func(writer http.ResponseWriter, request *http.Request) {
		id, err := strconv.ParseInt(request.URL.Query().Get("instrument_id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_instrument", "请选择有效交易对")
			return
		}
		ctx := request.Context()
		kind, _, err := store.InstrumentTarget(ctx, id)
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "instrument_not_found", "交易对不存在")
			return
		}
		if err != nil {
			apiError(writer, 500, "instrument_read_failed", "读取交易对失败")
			return
		}
		if kind != market.Perpetual {
			apiError(writer, 422, "requires_perpetual", "该统计适用于 USDT 永续合约")
			return
		}
		asOf := time.Now().UnixMilli()
		params := request.URL.Query()
		if raw := params.Get("as_of"); raw != "" {
			stamp, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || stamp <= 0 || stamp > asOf {
				apiError(writer, 400, "invalid_as_of", "as_of 必须为当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = stamp
		}
		limit := 120
		if raw := params.Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 120 {
				apiError(writer, 400, "invalid_sample_limit", "采样条数须在 1 到 120 之间")
				return
			}
			limit = parsed
		}
		rows, err := store.Derivatives(ctx, id, asOf, limit)
		if err != nil {
			apiError(writer, 500, "derivatives_read_failed", "读取永续统计失败")
			return
		}
		var latest market.DerivativeSample
		if len(rows) > 0 {
			latest = rows[0]
		}
		openInterest, funding := market.DerivativeQualities(latest, asOf)
		quality := "WARMUP"
		if openInterest == "STALE" || funding == "STALE" {
			quality = "STALE"
		} else if openInterest == "OK" && funding == "OK" {
			quality = "OK"
		}
		writeJSON(writer, 200, struct {
			Data                []market.DerivativeSample `json:"data"`
			Quality             string                    `json:"quality"`
			OpenInterestQuality string                    `json:"open_interest_quality"`
			FundingQuality      string                    `json:"funding_quality"`
			AsOf                int64                     `json:"as_of"`
		}{rows, quality, openInterest, funding, asOf})
	})
}
