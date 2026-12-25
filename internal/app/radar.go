package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

type radarRow struct {
	Previous        *storage.SpotScoreSample `json:"previous,omitempty"`
	Spot            *market.SpotRadar        `json:"spot,omitempty"`
	FlowMinutes     int                      `json:"flow_minutes"`
	Symbol          string                   `json:"symbol"`
	InstrumentID    string                   `json:"instrument_id"`
	Market          market.Kind              `json:"market"`
	FundingFlow     string                   `json:"funding_flow,omitempty"`
	OIChange        *float64                 `json:"oi_change,omitempty"`
	Opportunity     market.RadarScore        `json:"opportunity"`
	Risk            market.RadarScore        `json:"risk"`
	Intensity       market.RadarIntensity    `json:"intensity"`
	IntensityMarket market.Kind              `json:"intensity_market,omitempty"`
	NewsImpactState string                   `json:"news_impact_state"`
	Behavior        *market.BehaviorEvidence `json:"behavior,omitempty"`
}

type radarView struct {
	Rows                []radarRow `json:"data"`
	AsOf                int64      `json:"as_of"`
	Monitored           int        `json:"monitored"`
	FlowCoverage        int        `json:"flow_coverage"`
	OICoverage          int        `json:"oi_coverage"`
	OpportunityCoverage int        `json:"opportunity_coverage"`
	RiskCoverage        int        `json:"risk_coverage"`
	IntensityCoverage   int        `json:"intensity_coverage"`
}

func (instance *Server) sampleSpotScores(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		now := time.Now()
		view, err := computeRadarForScope(ctx, instance.store, instance.depth, now, string(market.Spot))
		if err == nil {
			scores := make(map[int64]*market.SpotRadar)
			for _, row := range view.Rows {
				if row.Spot != nil {
					id, _ := strconv.ParseInt(row.InstrumentID, 10, 64)
					scores[id] = row.Spot
				}
			}
			err = instance.store.SaveSpotScores(ctx, view.AsOf, scores)
		}
		if err != nil && ctx.Err() == nil {
			instance.logger.Warn("评分历史采样失败", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func registerRadar(mux *http.ServeMux, store *storage.Store, depth *market.DepthCache) {
	mux.HandleFunc("GET /api/v1/radar/history", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.URL.Query().Get("instrument_id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_instrument", "请选择有效交易对")
			return
		}
		now := time.Now().UnixMilli()
		rows, err := store.SpotScoreHistory(r.Context(), id, now)
		if err != nil {
			apiError(w, 500, "radar_read_failed", "读取评分历史失败")
			return
		}
		writeJSON(w, 200, map[string]any{"data": rows, "as_of": now})
	})
	registerRadarQueries(mux, func(ctx context.Context, now time.Time, scope string) (radarView, error) {
		return computeRadarForScope(ctx, store, depth, now, scope)
	}, time.Now)
}

type rankedRadarPage struct {
	Rows       []radarRow `json:"data"`
	AsOf       int64      `json:"as_of"`
	Kind       string     `json:"kind"`
	Scope      string     `json:"scope"`
	Window     string     `json:"window"`
	Monitored  int        `json:"monitored"`
	Ranked     int        `json:"ranked"`
	NextCursor string     `json:"next_cursor"`
}

func registerRadarQueries(mux *http.ServeMux, compute func(context.Context, time.Time, string) (radarView, error), clock func() time.Time) {
	var mu sync.Mutex
	type entry struct {
		view radarView
		id   string
	}
	cache := make(map[string]entry, 3)
	load := func(ctx context.Context, scope, expected, identity string, explicit int64) (radarView, string, bool, error) {
		mu.Lock()
		defer mu.Unlock()
		now := clock().UTC()
		cached := cache[scope]
		if expected != "" || explicit != 0 {
			usable := cached.view.AsOf > 0 && now.UnixMilli()-cached.view.AsOf < 60000 &&
				(expected == "" || expected == cached.id+identity) && (explicit == 0 || explicit == cached.view.AsOf)
			return cached.view, cached.id, usable, nil
		}
		if cached.view.AsOf == 0 || now.UnixMilli()-cached.view.AsOf >= 60000 {
			result, err := compute(ctx, now, scope)
			if err != nil {
				return radarView{}, "", false, err
			}
			cached = entry{view: result, id: rand.Text()}
			cache[scope] = cached
		}
		return cached.view, cached.id, true, nil
	}
	mux.HandleFunc("GET /api/v1/radar", func(writer http.ResponseWriter, request *http.Request) {
		view, _, _, err := load(request.Context(), "all", "", "", 0)
		if err != nil {
			apiError(writer, 500, "radar_read_failed", "读取雷达数据失败")
			return
		}
		writeJSON(writer, 200, view)
	})
	mux.HandleFunc("GET /api/v1/radars/{kind}", func(w http.ResponseWriter, r *http.Request) {
		kind := r.PathValue("kind")
		window := "1h"
		switch kind {
		case "flow", "oi":
			window = "5m"
		case "opportunity", "risk", "intensity":
		default:
			apiError(w, 400, "invalid_radar_kind", "未知雷达榜单")
			return
		}
		params := r.URL.Query()
		if raw := params.Get("window"); raw != "" && raw != window {
			apiError(w, 400, "invalid_radar_window", "查询周期与该榜单的计算窗口不一致")
			return
		}
		scope := params.Get("scope")
		if scope == "" {
			scope = "all"
		}
		if scope != "all" && !validKind(market.Kind(scope)) {
			apiError(w, 400, "invalid_radar_scope", "榜单范围无效")
			return
		}
		limit, _, err := pageParams(params.Get("limit"), "")
		if err != nil || limit > 100 {
			apiError(w, 400, "invalid_radar_limit", "榜单每页最多 100 条")
			return
		}
		var explicit int64
		if raw := params.Get("as_of"); raw != "" {
			explicit, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || explicit <= 0 || explicit > clock().UnixMilli() {
				apiError(w, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
		}
		var expected string
		var offset int
		if cursor := params.Get("cursor"); cursor != "" {
			var ok bool
			expected, offset, ok = parseQuoteCursor(cursor)
			if !ok || offset%limit != 0 {
				apiError(w, 400, "invalid_radar_cursor", "榜单游标无效")
				return
			}
		}
		identity := kind + "-" + scope + "-" + strconv.Itoa(limit)
		view, generation, usable, err := load(r.Context(), scope, expected, identity, explicit)
		if err != nil {
			apiError(w, 500, "radar_read_failed", "读取雷达数据失败")
			return
		}
		if !usable {
			apiError(w, 409, "radar_snapshot_unavailable", "榜单水位已过期或查询条件已变更")
			return
		}
		rows, monitored := rankRadar(view.Rows, kind, scope)
		if offset > 0 && offset >= len(rows) {
			apiError(w, 400, "invalid_radar_cursor", "榜单游标超出结果范围")
			return
		}
		end := min(len(rows), offset+limit)
		result := rankedRadarPage{Rows: rows[offset:end], AsOf: view.AsOf, Kind: kind, Scope: scope, Window: window, Monitored: monitored, Ranked: len(rows)}
		if end < len(rows) {
			result.NextCursor = generation + identity + "." + strconv.Itoa(end)
		}
		writeJSON(w, 200, result)
	})
}

func rankRadar(rows []radarRow, kind, scope string) ([]radarRow, int) {
	type candidate struct {
		row   radarRow
		flow  *big.Rat
		value *float64
	}
	monitored := 0
	ranks := make([]candidate, 0, len(rows))
	for _, row := range rows {
		if scope != "all" && market.Kind(scope) != row.Market {
			continue
		}
		monitored++
		item := candidate{row: row}
		switch kind {
		case "flow":
			item.flow, _ = new(big.Rat).SetString(row.FundingFlow)
		case "oi":
			item.value = row.OIChange
		case "opportunity":
			item.value = row.Opportunity.Value
		case "risk":
			item.value = row.Risk.Value
		case "intensity":
			item.value = row.Intensity.Value
		}
		if item.flow != nil || item.value != nil {
			ranks = append(ranks, item)
		}
	}
	slices.SortFunc(ranks, func(left, right candidate) int {
		difference := 0
		if kind == "flow" {
			difference = right.flow.Cmp(left.flow)
		} else {
			difference = cmp.Compare(*right.value, *left.value)
		}
		if difference != 0 {
			return difference
		}
		return cmp.Compare(left.row.Symbol, right.row.Symbol)
	})
	result := make([]radarRow, 0, len(ranks))
	for _, item := range ranks {
		result = append(result, item.row)
	}
	return result, monitored
}

func computeRadar(ctx context.Context, store *storage.Store, depth *market.DepthCache, now time.Time) (radarView, error) {
	return computeRadarForScope(ctx, store, depth, now, "all")
}

func computeRadarForScope(ctx context.Context, store *storage.Store, depth *market.DepthCache, now time.Time, scope string) (radarView, error) {
	result := radarView{Rows: []radarRow{}, AsOf: now.UnixMilli()}
	spot, err := store.MonitorTargetsAtLevel(ctx, market.Spot, 20, 3)
	if err != nil {
		return result, err
	}
	perpetual, err := store.MonitorTargetsAtLevel(ctx, market.Perpetual, 20, 3)
	if err != nil {
		return result, err
	}
	bySymbol := make(map[string]int64, len(spot)+len(perpetual))
	marketBySymbol := make(map[string]market.Kind, len(spot)+len(perpetual))
	for _, target := range perpetual {
		if scope == string(market.Spot) {
			break
		}
		bySymbol[target.Symbol] = target.ID
		marketBySymbol[target.Symbol] = market.Perpetual
	}
	for _, target := range spot {
		if scope == string(market.Perpetual) {
			break
		}
		bySymbol[target.Symbol] = target.ID
		marketBySymbol[target.Symbol] = market.Spot
	}
	result.Monitored = len(bySymbol)
	if result.Monitored == 0 {
		return result, nil
	}
	newsWindow, err := store.DirectionalNews(ctx, result.AsOf)
	if err != nil {
		return result, err
	}
	hourEnd := now.Truncate(time.Hour).UnixMilli()
	const hour = market.RadarHour
	previous, err := store.SpotScoresAtHour(ctx, hourEnd-hour)
	if err != nil {
		return result, err
	}
	for symbol, id := range bySymbol {
		pair, err := store.ContractPair(ctx, id)
		if err != nil {
			return result, err
		}
		row := radarRow{Symbol: symbol, InstrumentID: strconv.FormatInt(id, 10), Market: marketBySymbol[symbol]}
		primary := pair.Spot
		if primary == 0 {
			primary = pair.Perpetual
		}
		if scope != "all" {
			primary = id
		}
		var hourly []market.Bar
		if primary != 0 {
			row.IntensityMarket = market.Spot
			if row.Market == market.Perpetual && primary == id || primary == pair.Perpetual {
				row.IntensityMarket = market.Perpetual
			}
			hourly, err = store.BarsAsOf(ctx, primary, hour, hourEnd-(market.RadarHistoryHours+2)*hour, hourEnd, result.AsOf)
			if err != nil {
				return result, err
			}
		}
		var hourlyInterest []market.OIPoint
		if pair.Perpetual != 0 {
			hourlyInterest, err = store.HourlyOIHistory(ctx, pair.Perpetual, hourEnd-(market.RadarHistoryHours+1)*hour, hourEnd, result.AsOf)
			if err != nil {
				return result, err
			}
		}
		row.Intensity = market.MeasureRadarIntensity(hourly, hourlyInterest, hourEnd, result.AsOf)
		if row.Intensity.Value != nil {
			result.IntensityCoverage++
		}
		end := now.Truncate(time.Minute).UnixMilli()
		if primary != 0 {
			flow, err := store.TradeMinutes(ctx, primary, end-5*60000, end, result.AsOf)
			if err != nil {
				return result, err
			}
			window := market.SummarizeTrades(flow, end-5*60000, end)
			row.FundingFlow = window.Net
			row.FlowMinutes = window.Complete
		}
		var currentFunding, currentDepth *float64
		if pair.Perpetual != 0 {
			rows, err := store.Derivatives(ctx, pair.Perpetual, result.AsOf, 30)
			if err != nil {
				return result, err
			}
			row.OIChange = market.OpenInterestChange(rows, result.AsOf)
			if len(rows) > 0 && result.AsOf-rows[0].FundingObservedAt <= 180000 {
				if value, err := strconv.ParseFloat(rows[0].FundingRate, 64); err == nil {
					if value < 0 {
						value = -value
					}
					currentFunding = &value
				}
			}
		}
		var spot market.SpotRadar
		if pair.Spot != 0 {
			view := depth.Get(pair.Spot, result.AsOf)
			spot.DepthStatus = view.Status
			for _, band := range view.Bands {
				if band.Covered {
					spot.DepthBPS = max(spot.DepthBPS, band.BasisPoints)
				}
				if band.BasisPoints == 100 && band.BidDrop5m != nil {
					value := -*band.BidDrop5m
					currentDepth = &value
				}
			}
		}
		var location, flowRank, concentrationRank, riskSellRank *float64
		if primary != 0 {
			location, flowRank, concentrationRank, riskSellRank, row.Behavior, err = radarHistory(ctx, store, primary, now, hourly, &spot)
			if err != nil {
				return result, err
			}
		}
		stats, err := store.RadarStats(ctx, pair.AssetID, result.AsOf)
		if err != nil {
			return result, err
		}
		oiRank := market.Rank(row.OIChange, stats["oi_change"], 648, false)
		depthRank := market.Rank(currentDepth, stats["bid_drop"], depthMinimumHours, false)
		if primary != 0 && primary == pair.Spot {
			if err := store.SamplingProgress(ctx, primary, result.AsOf, &spot); err != nil {
				return result, err
			}
			spot.DepthReady = currentDepth != nil
			spot.DepthHours = len(stats["bid_drop"])
			spot.Score(hourly, hourEnd, result.AsOf, location, flowRank, concentrationRank, riskSellRank, depthRank)
			row.Spot = &spot
			row.Previous = previous[primary]
		}
		fundingRank := market.Rank(currentFunding, stats["funding_abs"], 648, false)
		ticker, err := store.AssetTicker(ctx, pair.AssetID)
		if err != nil {
			return result, err
		}
		newsImpact := newsWindow.ForAsset(ticker)
		row.NewsImpactState = newsImpact.State
		row.Opportunity = market.ScoreRadar([]market.Factor{{Key: "price_position", Score: location, Weight: 20, Required: true}, {Key: "large_flow", Score: flowRank, Weight: 35, Required: true}, {Key: "concentration", Score: concentrationRank, Weight: 25, Required: true}, {Key: "oi_percentile", Score: oiRank, Weight: 10}, {Key: "positive_news", Score: newsImpact.Positive, Weight: 10}})
		row.Risk = market.ScoreRadar([]market.Factor{{Key: "large_sell", Score: riskSellRank, Weight: 30, Required: true}, {Key: "depth_drop_percentile", Score: depthRank, Weight: 30, Required: true}, {Key: "funding_deviation", Score: fundingRank, Weight: 20}, {Key: "negative_news", Score: newsImpact.Negative, Weight: 20}})
		if row.FundingFlow != "" {
			result.FlowCoverage++
		}
		if row.OIChange != nil {
			result.OICoverage++
		}
		if row.Opportunity.Value != nil {
			result.OpportunityCoverage++
		}
		if row.Risk.Value != nil {
			result.RiskCoverage++
		}
		result.Rows = append(result.Rows, row)
	}
	slices.SortFunc(result.Rows, func(left, right radarRow) int { return cmp.Compare(left.Symbol, right.Symbol) })
	return result, nil
}

func radarHistory(ctx context.Context, store *storage.Store, id int64, now time.Time, hourBars []market.Bar, spot *market.SpotRadar) (location, flowRank, concentrationRank, sellRank *float64, behavior *market.BehaviorEvidence, err error) {
	const day = 86400000
	dayEnd := now.Truncate(24 * time.Hour).UnixMilli()
	bars, err := store.BarsAsOf(ctx, id, day, dayEnd-30*day, dayEnd, now.UnixMilli())
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	for _, bar := range bars {
		if bar.Closed {
			spot.Days++
		}
	}
	if len(bars) > 0 {
		location = market.PriceLocation(bars, dayEnd-30*day, dayEnd, day, bars[len(bars)-1].Close)
	}
	end := now.Truncate(time.Hour).UnixMilli()
	const hour = 3600000
	prior, err := store.RadarHours(ctx, id, end-30*24*hour, end, now.UnixMilli())
	if err != nil || len(prior) == 0 {
		return location, nil, nil, nil, nil, err
	}
	current := prior[len(prior)-1]
	var flowPrior, narrowPrior, sellPrior []float64
	for _, row := range prior {
		if row.LargeNet != nil {
			spot.LatestFlowHour = row.OpenAt + hour
		}
		if row.Width != nil {
			spot.LatestProfileHour = row.OpenAt + hour
		}
		if row.OpenAt == end-hour {
			continue
		}
		if row.LargeNet != nil {
			flowPrior = append(flowPrior, *row.LargeNet)
			sellPrior = append(sellPrior, -*row.LargeNet)
		}
		if row.Width != nil {
			narrowPrior = append(narrowPrior, *row.Width)
		}
	}
	spot.FlowHours, spot.ProfileHours = len(flowPrior), len(narrowPrior)
	if current.OpenAt != end-hour {
		return location, nil, nil, nil, nil, nil
	}
	const baseline = 648
	flowRank = market.Rank(current.LargeNet, flowPrior, baseline, false)
	concentrationRank = market.Rank(current.Width, narrowPrior, baseline, true)
	if current.LargeNet != nil {
		sell := -*current.LargeNet
		sellRank = market.Rank(&sell, sellPrior, baseline, false)
	}
	if location == nil || len(prior) < 2 || prior[len(prior)-2].OpenAt != end-2*hour {
		return location, flowRank, concentrationRank, sellRank, nil, nil
	}
	previous := prior[len(prior)-2]
	var dayNet *float64
	if len(prior) >= 24 {
		var sum float64
		valid := true
		for index, row := range prior[len(prior)-24:] {
			if row.OpenAt != end-24*hour+int64(index)*hour || row.LargeNet == nil {
				valid = false
				break
			}
			sum += *row.LargeNet
		}
		if valid {
			dayNet = &sum
		}
	}
	currentHour := market.BehaviorHour{Width: current.Width, LargeNet: current.LargeNet, POC: current.POC, BinWidth: current.BinWidth}
	previousHour := market.BehaviorHour{Width: previous.Width, LargeNet: previous.LargeNet, POC: previous.POC, BinWidth: previous.BinWidth}
	engine := market.NewIndicators(hour)
	for _, bar := range hourBars {
		if bar.OpenAt < end-21*hour {
			continue
		}
		feature := engine.Push(bar, now.UnixMilli())
		if bar.OpenAt == end-hour {
			currentHour.VolumeRatio = feature.VolumeRatio
		}
	}
	const fourHours = 4 * hour
	fourEnd := end - end%fourHours
	fourBars, err := store.BarsAsOf(ctx, id, fourHours, fourEnd-181*fourHours, fourEnd, now.UnixMilli())
	if err != nil {
		return location, flowRank, concentrationRank, sellRank, nil, err
	}
	var volumes []float64
	var lastVolume *float64
	for _, bar := range fourBars {
		if value, ok := market.QuoteVolume(bar); ok {
			if bar.OpenAt == fourEnd-fourHours {
				lastVolume = &value
			} else {
				volumes = append(volumes, value)
			}
		}
	}
	behavior = market.BehaviorSignals(location, bars[len(bars)-7:], market.Quantile(volumes, 162, .95), dayNet, lastVolume, currentHour, previousHour)
	return location, flowRank, concentrationRank, sellRank, behavior, nil
}
