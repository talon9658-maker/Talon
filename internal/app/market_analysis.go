package app

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

func registerMarketAnalysis(mux *http.ServeMux, store *storage.Store, depth *market.DepthCache) {
	mux.HandleFunc("GET /api/v1/anomalies/{id}/followup", func(writer http.ResponseWriter, request *http.Request) {
		id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_anomaly", "异动标识无效")
			return
		}
		result, err := store.AnomalyFollowup(request.Context(), id, time.Now().UnixMilli())
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "anomaly_not_found", "没有对应的触发记录")
			return
		}
		if err != nil {
			apiError(writer, 500, "followup_read_failed", "读取异动后续快照失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": result})
	})
	mux.HandleFunc("GET /api/v1/anomalies/{id}/analysis", func(writer http.ResponseWriter, request *http.Request) {
		id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_anomaly", "异动标识无效")
			return
		}
		result, err := store.AnomalyAnalysis(request.Context(), id)
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "analysis_not_found", "没有冻结样本")
			return
		}
		if err != nil {
			apiError(writer, 500, "analysis_read_failed", "读取冻结样本失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": result})
	})
	mux.HandleFunc("GET /api/v1/contract-analysis", func(writer http.ResponseWriter, request *http.Request) {
		id, err := strconv.ParseInt(request.URL.Query().Get("instrument_id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_instrument", "交易对无效")
			return
		}
		result, err := contractAnalysis(request.Context(), store, depth, id, time.Now())
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "instrument_not_found", "交易对不存在")
			return
		}
		if err != nil {
			apiError(writer, 500, "contract_read_failed", "读取合约联动失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": result})
	})
	mux.HandleFunc("GET /api/v1/depth", func(writer http.ResponseWriter, request *http.Request) {
		id, err := strconv.ParseInt(request.URL.Query().Get("instrument_id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_instrument", "交易对无效")
			return
		}
		_, _, err = store.InstrumentTarget(request.Context(), id)
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "instrument_not_found", "交易对不存在")
			return
		}
		if err != nil {
			apiError(writer, 500, "instrument_read_failed", "读取交易对失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": depth.Get(id, time.Now().UnixMilli())})
	})
}

func contractAnalysis(ctx context.Context, store *storage.Store, depth *market.DepthCache, id int64, now time.Time) (market.ContractView, error) {
	result := market.ContractView{Spot: market.DepthView{Status: "UNAVAILABLE"}, Perpetual: market.DepthView{Status: "UNAVAILABLE"}, Ratios: []market.PositionRatio{}}
	pair, err := store.ContractPair(ctx, id)
	if err != nil {
		return result, err
	}
	stamp := now.UnixMilli()
	if pair.Spot != 0 {
		result.Spot = depth.Get(pair.Spot, stamp)
	}
	if pair.Perpetual != 0 {
		result.Perpetual = depth.Get(pair.Perpetual, stamp)
		rows, err := store.Derivatives(ctx, pair.Perpetual, stamp, 30)
		if err != nil {
			return result, err
		}
		result.OIChange = market.OpenInterestChange(rows, stamp)
		result.Ratios, err = store.Ratios(ctx, pair.Perpetual, stamp)
		if err != nil {
			return result, err
		}
		result.RatioDisagreement = market.AccountDisagreement(result.Ratios, stamp)
	}
	result.Basis = market.ContractBasis(result.Spot, result.Perpetual, pair.Multiplier)
	end := now.Truncate(time.Minute).UnixMilli()
	start := end - 5*60000
	for _, series := range []struct {
		id      int64
		balance **float64
	}{{pair.Spot, &result.SpotTakerBalance}, {pair.Perpetual, &result.PerpetualTakerBalance}} {
		if series.id == 0 {
			continue
		}
		rows, err := store.TradeMinutes(ctx, series.id, start, end, stamp)
		if err != nil {
			return result, err
		}
		*series.balance = market.TradeBalance(market.SummarizeTrades(rows, start, end))
	}
	if result.SpotTakerBalance != nil && result.PerpetualTakerBalance != nil {
		spot, perpetual := *result.SpotTakerBalance, *result.PerpetualTakerBalance
		value := spot >= 0.20 && perpetual <= -0.20 || spot <= -0.20 && perpetual >= 0.20
		result.Divergence = &value
	}
	return result, nil
}
