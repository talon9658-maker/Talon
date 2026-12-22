package market

import "strconv"

const SpotPreviewMinimum = 24

type SpotRadar struct {
	SampledAt           int64       `json:"sampled_at"`
	RecoveredTrades     int64       `json:"recovered_trades"`
	BaselineHours       int         `json:"baseline_hours"`
	BaselineWindowHours int         `json:"baseline_window_hours"`
	BaselineGapHour     int64       `json:"baseline_gap_hour,omitempty"`
	LatestFlowHour      int64       `json:"latest_flow_hour,omitempty"`
	LatestProfileHour   int64       `json:"latest_profile_hour,omitempty"`
	BaselineTrades      int64       `json:"baseline_trades"`
	LastGap             int64       `json:"last_gap,omitempty"`
	LastMinute          int64       `json:"last_minute,omitempty"`
	DepthBPS            int         `json:"depth_bps"`
	DepthStatus         string      `json:"depth_status"`
	DepthReady          bool        `json:"depth_ready"`
	Profile             [6]*float64 `json:"profile"`
	Opportunity         RadarScore  `json:"opportunity"`
	Risk                RadarScore  `json:"risk"`
	PreviewOpportunity  RadarScore  `json:"preview_opportunity"`
	PreviewRisk         RadarScore  `json:"preview_risk"`
	PreviewSamples      int         `json:"preview_samples"`
	PreviewMinimum      int         `json:"preview_minimum"`
	Days                int         `json:"days"`
	FlowHours           int         `json:"flow_hours"`
	ProfileHours        int         `json:"profile_hours"`
	DepthHours          int         `json:"depth_hours"`
	MinimumHours        int         `json:"minimum_hours"`
}

// Preview scores use only closed spot candles and never feed the full model.
func (spot *SpotRadar) Score(bars []Bar, end, asOf int64, location, flow, concentration, sell, depth *float64) {
	spot.MinimumHours = radarMinHours
	spot.PreviewMinimum = SpotPreviewMinimum
	spot.Opportunity = ScoreRadar([]Factor{
		{Key: "price_position", Score: location, Weight: 25, Required: true},
		{Key: "large_flow", Score: flow, Weight: 45, Required: true},
		{Key: "concentration", Score: concentration, Weight: 30, Required: true},
	})
	var highPosition *float64
	if location != nil {
		value := 100 - *location
		highPosition = &value
	}
	spot.Risk = ScoreRadar([]Factor{
		{Key: "large_sell", Score: sell, Weight: 40, Required: true},
		{Key: "depth_drop_percentile", Score: depth, Weight: 40, Required: true},
		{Key: "high_position", Score: highPosition, Weight: 20, Required: true},
	})
	var returns, volumes, ranges []float64
	var upperShadows, lowerShadows, positions []float64
	var upper, lower *float64
	var change, volume, amplitude, position, drawdown *float64
	for _, bar := range bars {
		if !bar.Closed || bar.OpenAt < end-7*24*RadarHour || bar.OpenAt >= end || bar.OpenAt%RadarHour != 0 || bar.AvailableAt > asOf || bar.AvailableAt < bar.OpenAt+RadarHour {
			continue
		}
		open, _ := strconv.ParseFloat(bar.Open, 64)
		closePrice, _ := strconv.ParseFloat(bar.Close, 64)
		high, _ := strconv.ParseFloat(bar.High, 64)
		low, _ := strconv.ParseFloat(bar.Low, 64)
		amount, valid := QuoteVolume(bar)
		if !valid || open <= 0 || low <= 0 || low > min(open, closePrice) || high < max(open, closePrice) {
			continue
		}
		move, spread := closePrice/open-1, (high-low)/open
		up := (high - max(open, closePrice)) / open
		down := (min(open, closePrice) - low) / open
		if bar.OpenAt == end-RadarHour {
			upper, lower = &up, &down
			change, volume, amplitude = &move, &amount, &spread
			if high > low {
				strength := 100 * (closePrice - low) / (high - low)
				weakness := 100 - strength
				position, drawdown = &strength, &weakness
			}
			continue
		}
		upperShadows = append(upperShadows, up)
		lowerShadows = append(lowerShadows, down)
		if high > low {
			positions = append(positions, 100*(closePrice-low)/(high-low))
		}
		returns = append(returns, move)
		volumes = append(volumes, amount)
		ranges = append(ranges, spread)
	}
	spot.PreviewSamples = len(returns)
	spot.Profile = [6]*float64{
		Rank(change, returns, SpotPreviewMinimum, false), Rank(volume, volumes, SpotPreviewMinimum, false),
		Rank(amplitude, ranges, SpotPreviewMinimum, false), Rank(upper, upperShadows, SpotPreviewMinimum, false),
		Rank(lower, lowerShadows, SpotPreviewMinimum, false), Rank(position, positions, SpotPreviewMinimum, false),
	}
	spot.PreviewOpportunity = ScoreRadar([]Factor{
		{Key: "return_rank", Score: spot.Profile[0], Weight: 40, Required: true},
		{Key: "volume_rank", Score: spot.Profile[1], Weight: 30, Required: true},
		{Key: "close_position", Score: position, Weight: 30, Required: true},
	})
	spot.PreviewRisk = ScoreRadar([]Factor{
		{Key: "decline_rank", Score: Rank(change, returns, SpotPreviewMinimum, true), Weight: 40, Required: true},
		{Key: "range_rank", Score: spot.Profile[2], Weight: 30, Required: true},
		{Key: "close_drawdown", Score: drawdown, Weight: 30, Required: true},
	})
}
