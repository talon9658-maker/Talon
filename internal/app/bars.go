package app

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

func registerBars(mux *http.ServeMux, store *storage.Store, marketEnabled bool) {
	client := &http.Client{Timeout: 10 * time.Second}
	backfills := make(chan struct{}, 1)
	var retryAt time.Time
	handler := func(writer http.ResponseWriter, request *http.Request) {
		params := request.URL.Query()
		id, idErr := strconv.ParseInt(params.Get("instrument_id"), 10, 64)
		from, fromErr := strconv.ParseInt(params.Get("from"), 10, 64)
		to, toErr := strconv.ParseInt(params.Get("to"), 10, 64)
		interval := params.Get("interval")
		step := market.Interval(interval).Milliseconds()
		now := time.Now()
		if idErr != nil || id <= 0 || fromErr != nil || toErr != nil || from <= 0 || to <= from || step <= 0 || from%step != 0 || to%step != 0 || (to-from)/step > 500 || to > now.UnixMilli()+step {
			apiError(writer, 400, "invalid_bar_range", "请提供有效市场、周期和 UTC 毫秒区间，每次最多 500 根")
			return
		}
		ctx, cancel := context.WithTimeout(request.Context(), 12*time.Second)
		defer cancel()
		kind, symbol, err := store.InstrumentTarget(ctx, id)
		if err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				apiError(writer, 404, "instrument_not_found", "交易对不存在")
			} else {
				apiError(writer, 500, "instrument_read_failed", "读取交易对失败")
			}
			return
		}
		var bars []market.Bar
		asOf := time.Now().UnixMilli()
		asOfText := params.Get("as_of")
		if asOfText != "" {
			parsed, parseErr := strconv.ParseInt(asOfText, 10, 64)
			if parseErr != nil || parsed <= 0 || parsed > asOf || request.Method != http.MethodGet {
				apiError(writer, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = parsed
			bars, err = store.BarsAsOf(ctx, id, step, from, to, asOf)
		} else {
			bars, err = store.Bars(ctx, id, step, from, to)
		}
		if err != nil {
			apiError(writer, 500, "bar_read_failed", "读取历史行情失败")
			return
		}
		if request.Method == http.MethodPost {
			if !marketEnabled {
				apiError(writer, 503, "market_paused", "外部采集已暂停")
				return
			}
			allowed, err := store.OptionalHistoryAllowed(ctx)
			if err != nil || !allowed {
				apiError(writer, 507, "history_paused", "存储空间接近预算，已暂停历史补采")
				return
			}
			select {
			case backfills <- struct{}{}:
				defer func() { <-backfills }()
			default:
				apiError(writer, 429, "backfill_busy", "已有补缺请求正在执行")
				return
			}
			if now.Before(retryAt) {
				writer.Header().Set("Retry-After", strconv.FormatInt(1+int64(time.Until(retryAt)/time.Second), 10))
				apiError(writer, 429, "backfill_deferred", "来源处于退避期")
				return
			}
			gaps := market.MissingBars(bars, from, to, step, now.UnixMilli())
			if len(gaps) > 0 || to > now.UnixMilli() {
				fetchFrom, fetchTo := from, to
				if len(gaps) > 0 && to <= now.UnixMilli() {
					fetchFrom, fetchTo = gaps[0].From, gaps[len(gaps)-1].To
				}
				source := binance.Client{HTTP: client, Endpoint: binance.PublicEndpoint(kind)}
				rows, err := source.Bars(ctx, symbol, interval, fetchFrom, fetchTo, int((fetchTo-fetchFrom)/step))
				if err != nil {
					var upstream *binance.HTTPError
					message := "历史行情来源不可用"
					if errors.As(err, &upstream) {
						message = upstream.Error()
						switch upstream.Status {
						case 429, 418:
							retryAt = now.Add(time.Minute)
						case 403, 451:
							retryAt = now.Add(15 * time.Minute)
						}
						if upstream.RetryAt.After(retryAt) {
							retryAt = upstream.RetryAt
						}
					}
					apiError(writer, 503, "bar_source_failed", message)
					return
				}
				if err := store.SaveBars(ctx, id, step, rows); err != nil {
					apiError(writer, 500, "bar_write_failed", "保存历史行情失败")
					return
				}
				bars, err = store.Bars(ctx, id, step, from, to)
				asOf = time.Now().UnixMilli()
				if err != nil {
					apiError(writer, 500, "bar_read_failed", "读取历史行情失败")
					return
				}
			}
		}
		if request.URL.Path == "/api/v1/features" {
			engine := market.NewIndicators(step)
			features := make([]market.Feature, 0, len(bars))
			for _, bar := range bars {
				feature := engine.Push(bar, asOf)
				if bar.Closed && bar.AvailableAt <= asOf {
					features = append(features, feature)
				}
			}
			if len(features) > 0 {
				last := &features[len(features)-1]
				left := max(step, last.OpenAt-30*24*time.Hour.Milliseconds())
				baseline, err := store.Bars(ctx, id, step, left, last.OpenAt+step)
				if asOfText != "" {
					baseline, err = store.BarsAsOf(ctx, id, step, left, last.OpenAt+step, asOf)
				}
				if err != nil {
					apiError(writer, 500, "baseline_read_failed", "读取指标基线失败")
					return
				}
				if len(baseline) > 0 && baseline[len(baseline)-1].OpenAt == last.OpenAt {
					last.VolumePercentile = market.VolumeRank(baseline, baseline[len(baseline)-1], step, asOf)
				}
			}
			writeJSON(writer, 200, struct {
				Data       []market.Feature `json:"data"`
				Gaps       []market.Gap     `json:"gaps"`
				AsOf       int64            `json:"as_of"`
				WarmupFrom int64            `json:"warmup_from"`
			}{features, market.MissingBars(bars, from, to, step, asOf), asOf, from})
			return
		}
		writeJSON(writer, 200, struct {
			Data []market.Bar `json:"data"`
			Gaps []market.Gap `json:"gaps"`
			AsOf int64        `json:"as_of"`
		}{bars, market.MissingBars(bars, from, to, step, asOf), asOf})
	}
	mux.HandleFunc("GET /api/v1/bars", handler)
	mux.HandleFunc("GET /api/v1/features", handler)
	mux.HandleFunc("POST /api/v1/bars/backfill", handler)
}
