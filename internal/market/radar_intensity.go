package market

import (
	"math"
	"strconv"
	"time"
)

const (
	RadarHour         = int64(time.Hour / time.Millisecond)
	RadarHistoryHours = 30 * 24
	radarMinHours     = RadarHistoryHours * 9 / 10
)

type IntensityFactor struct {
	Key      string   `json:"key"`
	Current  *float64 `json:"current"`
	Rank     *float64 `json:"rank"`
	Samples  int      `json:"samples"`
	Required bool     `json:"required"`
}

type RadarIntensity struct {
	Value          *float64          `json:"value"`
	Winners        []string          `json:"winners"`
	Version        int               `json:"version"`
	WindowEnd      int64             `json:"window_end"`
	BaselineHours  int               `json:"baseline_hours"`
	MinimumSamples int               `json:"minimum_samples"`
	Factors        []IntensityFactor `json:"factors"`
}

func MeasureRadarIntensity(bars []Bar, interest []OIPoint, end, asOf int64) RadarIntensity {
	result := RadarIntensity{Winners: []string{}, Version: 1, WindowEnd: end, BaselineHours: RadarHistoryHours, MinimumSamples: radarMinHours}
	closed := make(map[int64]Bar, len(bars))
	for _, bar := range bars {
		if !bar.Closed || bar.OpenAt%RadarHour != 0 || bar.OpenAt >= end || bar.AvailableAt-bar.OpenAt < RadarHour || bar.AvailableAt > asOf {
			continue
		}
		if existing, found := closed[bar.OpenAt]; !found || existing.AvailableAt < bar.AvailableAt {
			closed[bar.OpenAt] = bar
		}
	}
	quantities := make(map[int64]OIPoint, len(interest))
	for _, point := range interest {
		if point.ObservedAt%RadarHour != 0 || point.ObservedAt > end || point.AvailableAt < point.ObservedAt || point.AvailableAt > asOf {
			continue
		}
		if existing, found := quantities[point.ObservedAt]; !found || existing.AvailableAt < point.AvailableAt {
			quantities[point.ObservedAt] = point
		}
	}
	result.Factors = []IntensityFactor{
		intensityFactor("absolute_return", true, end, func(windowEnd int64) *float64 {
			return absoluteChange(closed[windowEnd-2*RadarHour].Close, closed[windowEnd-RadarHour].Close, false)
		}),
		intensityFactor("quote_volume", true, end, func(windowEnd int64) *float64 {
			value, valid := QuoteVolume(closed[windowEnd-RadarHour])
			if !valid || math.IsInf(value, 0) {
				return nil
			}
			return &value
		}),
		intensityFactor("absolute_oi_change", false, end, func(windowEnd int64) *float64 {
			return absoluteChange(quantities[windowEnd-RadarHour].Quantity, quantities[windowEnd].Quantity, true)
		}),
	}
	for _, factor := range result.Factors {
		if factor.Required && factor.Rank == nil {
			return result
		}
	}
	for _, factor := range result.Factors {
		if factor.Rank == nil {
			continue
		}
		if result.Value == nil || *factor.Rank > *result.Value {
			result.Value = factor.Rank
			result.Winners = result.Winners[:0]
		}
		if *factor.Rank == *result.Value {
			result.Winners = append(result.Winners, factor.Key)
		}
	}
	return result
}

func intensityFactor(key string, required bool, end int64, measure func(int64) *float64) IntensityFactor {
	current := measure(end)
	prior := make([]float64, 0, RadarHistoryHours)
	for index := int64(1); index <= RadarHistoryHours; index++ {
		if value := measure(end - index*RadarHour); value != nil {
			prior = append(prior, *value)
		}
	}
	return IntensityFactor{Key: key, Current: current, Rank: Rank(current, prior, radarMinHours, false), Samples: len(prior), Required: required}
}

func absoluteChange(baseText, currentText string, zeroAllowed bool) *float64 {
	base, baseErr := strconv.ParseFloat(baseText, 64)
	current, currentErr := strconv.ParseFloat(currentText, 64)
	if baseErr != nil || currentErr != nil || base <= 0 || current < 0 || (!zeroAllowed && current == 0) || math.IsInf(base, 0) {
		return nil
	}
	value := math.Abs(current-base) / base
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	return &value
}
