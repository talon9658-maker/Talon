package app

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/ingest"
	"talon/internal/market"
	"talon/internal/storage"
)

func registerBars(mux *http.ServeMux, store *storage.Store, marketEnabled bool, client *http.Client, controls ...*ingest.MarketControl) {
	control := optionalMarketControl(controls)
	backfills := make(chan struct{}, 1)
	retryByMarket := make(map[market.Kind]time.Time)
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
		}
		if request.URL.Path == "/api/v1/features" {
			groups, ok := featureGroups(params.Get("ids"))
			if !ok {
				apiError(writer, 400, "invalid_feature_ids", "指标 IDs 应为用逗号分隔的 I01 至 I10")
				return
			}
			readBarFeatures(ctx, writer, store, id, step, from, to, asOf, groups)
			return
		}
		if asOfText != "" {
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
			operation, stop, enabled := control.Session(ctx, kind)
			if !enabled {
				apiError(writer, 503, "market_paused", "该市场采集已暂停")
				return
			}
			defer stop()
			ctx = operation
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
			retryAt := retryByMarket[kind]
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
						retryByMarket[kind] = retryAt
					}
					apiError(writer, 503, "bar_source_failed", message)
					return
				}
				if allowed, err := store.OptionalHistoryAllowed(ctx); err != nil || !allowed {
					apiError(writer, 507, "history_paused", "存储空间接近预算，已暂停历史补采")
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
		writeJSON(writer, 200, struct {
			Data []market.Bar `json:"data"`
			Gaps []market.Gap `json:"gaps"`
			AsOf int64        `json:"as_of"`
		}{bars, market.MissingBars(bars, from, to, step, asOf), asOf})
	}
	mux.HandleFunc("GET /api/v1/bars/trends", func(w http.ResponseWriter, r *http.Request) {
		ids := strings.Split(r.URL.Query().Get("ids"), ",")
		if len(ids) > 24 {
			apiError(w, 400, "invalid_instruments", "每页最多 24 个交易对")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		const step = market.RadarHour
		to := time.Now().Truncate(time.Hour).UnixMilli()
		from := to - 24*step
		result := make(map[string][24]string, len(ids))
		for _, raw := range ids {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 {
				apiError(w, 400, "invalid_instrument", "交易对无效")
				return
			}
			bars, err := store.Bars(ctx, id, step, from, to)
			if err != nil {
				apiError(w, 500, "bar_read_failed", "读取小时趋势失败")
				return
			}
			var closes [24]string
			for _, bar := range bars {
				if bar.Closed && bar.OpenAt >= from && bar.OpenAt < to {
					closes[(bar.OpenAt-from)/step] = bar.Close
				}
			}
			result[raw] = closes
		}
		writeJSON(w, 200, map[string]any{"data": result, "from": from, "to": to})
	})
	mux.HandleFunc("GET /api/v1/bars", handler)
	mux.HandleFunc("GET /api/v1/features", handler)
	mux.HandleFunc("POST /api/v1/bars/backfill", handler)
}

func readBarFeatures(ctx context.Context, writer http.ResponseWriter, store *storage.Store, id, step, from, to, asOf int64, groups map[string]bool) {
	const warmupBars int64 = 500
	warmupFrom := max(step, from-warmupBars*step)
	baselineFrom := warmupFrom
	if len(groups) == 0 || groups["I10"] {
		baselineFrom = min(warmupFrom, max(step, from-market.VolumeRankLookback))
	}
	bars, err := store.BarsAsOf(ctx, id, step, baselineFrom, to, asOf)
	if err != nil {
		apiError(writer, 500, "bar_read_failed", "读取历史行情失败")
		return
	}
	engine := market.NewIndicators(step)
	features := make([]market.Feature, 0, (to-from)/step)
	targets := make([]market.Bar, 0, cap(features))
	for _, bar := range bars {
		if bar.OpenAt < warmupFrom || !bar.Closed || bar.AvailableAt > asOf {
			continue
		}
		feature := engine.Push(bar, asOf)
		if bar.OpenAt >= from {
			features = append(features, feature)
			targets = append(targets, bar)
		}
	}
	if len(groups) == 0 || groups["I10"] {
		for index, rank := range market.VolumeRanks(bars, targets, step, asOf) {
			features[index].VolumePercentile = rank
		}
	}
	var data any = features
	if len(groups) != 0 {
		filtered := make([]map[string]any, 0, len(features))
		for _, feature := range features {
			filtered = append(filtered, featureFields(feature, groups))
		}
		data = filtered
	}
	writeJSON(writer, 200, struct {
		Data       any          `json:"data"`
		Gaps       []market.Gap `json:"gaps"`
		AsOf       int64        `json:"as_of"`
		WarmupFrom int64        `json:"warmup_from"`
	}{data, market.MissingBars(targets, from, to, step, asOf), asOf, warmupFrom})
}

func featureGroups(raw string) (map[string]bool, bool) {
	if raw == "" {
		return nil, true
	}
	if len(raw) > 39 {
		return nil, false
	}
	groups := make(map[string]bool)
	for id := range strings.SplitSeq(raw, ",") {
		if len(id) != 3 || id[0] != 'I' || !(id == "I10" || id[1] == '0' && id[2] >= '1' && id[2] <= '9') {
			return nil, false
		}
		groups[id] = true
	}
	return groups, true
}

func featureFields(feature market.Feature, groups map[string]bool) map[string]any {
	fields := map[string]any{"open_at": feature.OpenAt}
	for group := range groups {
		switch group {
		case "I01":
			fields["return"] = feature.Return
		case "I02":
			fields["range"] = feature.Range
		case "I03":
			fields["ma5"], fields["ma20"], fields["ma60"] = feature.MA5, feature.MA20, feature.MA60
		case "I04":
			fields["ema20"] = feature.EMA20
		case "I05":
			fields["macd_dif"], fields["macd_dea"], fields["macd_hist"] = feature.DIF, feature.DEA, feature.MACD
		case "I06":
			fields["rsi14"] = feature.RSI
		case "I07":
			fields["boll_upper"], fields["boll_lower"] = feature.BollUpper, feature.BollLower
		case "I08":
			fields["atr14"] = feature.ATR
		case "I09":
			fields["volume_ratio20"] = feature.VolumeRatio
		case "I10":
			fields["volume_percentile"] = feature.VolumePercentile
		}
	}
	return fields
}
