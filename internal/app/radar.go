package app

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

type radarRow struct {
	Symbol          string                   `json:"symbol"`
	InstrumentID    string                   `json:"instrument_id"`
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

func registerRadar(mux *http.ServeMux, store *storage.Store, depth *market.DepthCache) {
	var mu sync.Mutex
	var cached radarView
	mux.HandleFunc("GET /api/v1/radar", func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now().UTC()
		if cached.AsOf == 0 || now.UnixMilli()-cached.AsOf >= 60000 {
			result, err := computeRadar(request.Context(), store, depth, now)
			if err != nil {
				apiError(writer, 500, "radar_read_failed", "读取雷达数据失败")
				return
			}
			cached = result
		}
		writeJSON(writer, 200, cached)
	})
}

func computeRadar(ctx context.Context, store *storage.Store, depth *market.DepthCache, now time.Time) (radarView, error) {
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
	for _, target := range perpetual {
		bySymbol[target.Symbol] = target.ID
	}
	for _, target := range spot {
		bySymbol[target.Symbol] = target.ID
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
	for symbol, id := range bySymbol {
		pair, err := store.ContractPair(ctx, id)
		if err != nil {
			return result, err
		}
		row := radarRow{Symbol: symbol, InstrumentID: strconv.FormatInt(id, 10)}
		primary := pair.Spot
		if primary == 0 {
			primary = pair.Perpetual
		}
		var hourly []market.Bar
		if primary != 0 {
			row.IntensityMarket = market.Spot
			if pair.Spot == 0 {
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
		if pair.Spot != 0 {
			for _, band := range depth.Get(pair.Spot, result.AsOf).Bands {
				if band.BasisPoints == 100 && band.BidDrop5m != nil {
					value := -*band.BidDrop5m
					currentDepth = &value
				}
			}
		}
		var location, flowRank, concentrationRank, riskSellRank *float64
		if primary != 0 {
			location, flowRank, concentrationRank, riskSellRank, row.Behavior, err = radarHistory(ctx, store, primary, now, hourly)
			if err != nil {
				return result, err
			}
		}
		stats, err := store.RadarStats(ctx, pair.AssetID, result.AsOf)
		if err != nil {
			return result, err
		}
		oiRank := market.Rank(row.OIChange, stats["oi_change"], 648, false)
		depthRank := market.Rank(currentDepth, stats["bid_drop"], 648, false)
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

func radarHistory(ctx context.Context, store *storage.Store, id int64, now time.Time, hourBars []market.Bar) (location, flowRank, concentrationRank, sellRank *float64, behavior *market.BehaviorEvidence, err error) {
	end := now.Truncate(time.Hour).UnixMilli()
	const hour = 3600000
	prior, err := store.RadarHours(ctx, id, end-30*24*hour, end, now.UnixMilli())
	if err != nil || len(prior) == 0 {
		return nil, nil, nil, nil, nil, err
	}
	current := prior[len(prior)-1]
	if current.OpenAt != end-hour {
		return nil, nil, nil, nil, nil, nil
	}
	var flowPrior, narrowPrior, sellPrior []float64
	for _, row := range prior[:len(prior)-1] {
		if row.LargeNet != nil {
			flowPrior = append(flowPrior, *row.LargeNet)
			sellPrior = append(sellPrior, -*row.LargeNet)
		}
		if row.Width != nil {
			narrowPrior = append(narrowPrior, *row.Width)
		}
	}
	const baseline = 648
	flowRank = market.Rank(current.LargeNet, flowPrior, baseline, false)
	concentrationRank = market.Rank(current.Width, narrowPrior, baseline, true)
	if current.LargeNet != nil {
		sell := -*current.LargeNet
		sellRank = market.Rank(&sell, sellPrior, baseline, false)
	}
	const day = 86400000
	dayEnd := now.Truncate(24 * time.Hour).UnixMilli()
	bars, err := store.BarsAsOf(ctx, id, day, dayEnd-30*day, dayEnd, now.UnixMilli())
	if err != nil || len(bars) == 0 {
		return nil, flowRank, concentrationRank, sellRank, nil, err
	}
	location = market.PriceLocation(bars, dayEnd-30*day, dayEnd, day, bars[len(bars)-1].Close)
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
