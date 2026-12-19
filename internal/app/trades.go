package app

import (
	"errors"
	"net/http"
	"strconv"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

func registerTrades(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/trade-flow", func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		id, err := strconv.ParseInt(query.Get("instrument_id"), 10, 64)
		interval := query.Get("window")
		length := time.Hour
		switch interval {
		case "", "1h":
		case "4h":
			length = 4 * time.Hour
		case "24h":
			length = 24 * time.Hour
		default:
			apiError(writer, 400, "invalid_flow_window", "成交窗口应为 1h、4h 或 24h")
			return
		}
		compare := query.Get("compare")
		if compare != "" && compare != "previous" {
			apiError(writer, 400, "invalid_flow_comparison", "对比方式应为 previous 或省略")
			return
		}
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_instrument", "交易对无效")
			return
		}
		ctx := request.Context()
		_, _, err = store.InstrumentTarget(ctx, id)
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "instrument_not_found", "交易对不存在")
			return
		}
		if err != nil {
			apiError(writer, 500, "instrument_read_failed", "读取交易对失败")
			return
		}
		now := time.Now()
		asOf := now.UnixMilli()
		if raw := query.Get("as_of"); raw != "" {
			stamp, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || stamp <= 0 || stamp > asOf {
				apiError(writer, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = stamp
		}
		to := time.UnixMilli(asOf).Truncate(time.Minute).UnixMilli()
		from := to - length.Milliseconds()
		rows, err := store.TradeMinutes(ctx, id, from, to, asOf)
		if err != nil {
			apiError(writer, 500, "trade_flow_read_failed", "读取成交汇总失败")
			return
		}
		profile := market.SummarizeTrades(rows, from, to)
		day := time.UnixMilli(asOf).UTC().Truncate(24 * time.Hour).UnixMilli()
		var cumulative *string
		if day < to {
			net, ok, err := store.TradeSession(ctx, id, day, to, asOf)
			if err != nil {
				apiError(writer, 500, "trade_flow_read_failed", "读取日内成交汇总失败")
				return
			}
			if ok {
				cumulative = &net
			}
		}
		for index := range rows {
			rows[index].Bins = nil
		}
		result := map[string]any{"data": profile, "minutes": rows, "from": from, "to": to, "as_of": asOf, "source": "binance_agg_trade", "session_cvd": cumulative, "session_start": day}
		if compare == "previous" {
			previousFrom := from - length.Milliseconds()
			var previous market.TradeWindow
			if profile.Complete == profile.Expected {
				previousRows, err := store.TradeMinutes(ctx, id, previousFrom, from, asOf)
				if err != nil {
					apiError(writer, 500, "trade_flow_read_failed", "读取上一成交窗口失败")
					return
				}
				previous = market.SummarizeTrades(previousRows, previousFrom, from)
				result["previous"] = map[string]any{"complete": previous.Complete, "expected": previous.Expected, "net": previous.Net}
			}
			result["profile_migration"] = market.CompareTradeProfiles(profile, previous, previousFrom, from)
		}
		writeJSON(writer, 200, result)
	})
}
