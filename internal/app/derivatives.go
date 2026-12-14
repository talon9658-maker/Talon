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
	mux.HandleFunc("GET /api/v1/monitor-pool", func(writer http.ResponseWriter, request *http.Request) {
		rows, err := store.MonitorPool(request.Context(), time.Now().UnixMilli())
		if err != nil {
			apiError(writer, 500, "monitor_read_failed", "读取监控池失败")
			return
		}
		spot, err := store.MonitoredTargets(request.Context(), market.Spot, 20)
		if err != nil {
			apiError(writer, 500, "monitor_read_failed", "读取采样范围失败")
			return
		}
		perpetual, err := store.MonitoredTargets(request.Context(), market.Perpetual, 20)
		if err != nil {
			apiError(writer, 500, "monitor_read_failed", "读取采样范围失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": rows, "sample_targets": map[string]int{"spot": len(spot), "perpetual": len(perpetual)}, "collector_limit_per_market": 20})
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
		rows, err := store.Anomalies(request.Context(), 100)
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
		now := time.Now().UnixMilli()
		rows, err := store.Derivatives(ctx, id, now, 120)
		if err != nil {
			apiError(writer, 500, "derivatives_read_failed", "读取永续统计失败")
			return
		}
		quality := "WARMUP"
		if len(rows) > 0 {
			quality = "OK"
			if now-min(rows[0].ObservedAt, rows[0].FundingObservedAt) > int64(3*time.Minute/time.Millisecond) {
				quality = "STALE"
			}
		}
		writeJSON(writer, 200, struct {
			Data    []market.DerivativeSample `json:"data"`
			Quality string                    `json:"quality"`
			AsOf    int64                     `json:"as_of"`
		}{rows, quality, now})
	})
}
