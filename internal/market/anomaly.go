package market

import (
	"math"
	"strconv"
)

type AnomalyCandidate struct {
	Kind        string
	ObservedAt  int64
	AvailableAt int64
	Value       float64
	Baseline    float64
	Threshold   float64
	Active      bool
	Recovered   bool
}

func BarAnomalies(rows []Bar, now int64) []AnomalyCandidate {
	if len(rows) < 2 {
		return nil
	}
	const step int64 = 60000
	last := rows[len(rows)-1]
	if !last.Closed || last.AvailableAt > now || now-last.OpenAt > 3*step {
		return nil
	}
	engine := NewIndicators(step)
	var feature Feature
	for _, bar := range rows {
		feature = engine.Push(bar, now)
	}
	out := make([]AnomalyCandidate, 0, 2)
	if feature.Return != nil {
		value := *feature.Return
		threshold := 0.03
		kind := "price_up"
		if value < 0 {
			kind = "price_down"
		}
		for _, direction := range []string{"price_up", "price_down"} {
			out = append(out, AnomalyCandidate{direction, last.OpenAt + step, last.AvailableAt, value, 0, threshold,
				kind == direction && math.Abs(value) >= threshold, kind != direction || math.Abs(value) <= 0.015})
		}
	}
	if feature.VolumeRatio != nil {
		value := *feature.VolumeRatio
		out = append(out, AnomalyCandidate{"volume_spike", last.OpenAt + step, last.AvailableAt, value, 1, 4, value >= 4, value <= 2})
	}
	return out
}

func DerivativeAnomalies(rows []DerivativeSample, now int64) []AnomalyCandidate {
	if len(rows) == 0 {
		return nil
	}
	last := rows[0]
	if now-last.ObservedAt > 180000 || now-last.FundingObservedAt > 180000 || last.AvailableAt > now {
		return nil
	}
	rate, err := strconv.ParseFloat(last.FundingRate, 64)
	if err != nil {
		return nil
	}
	out := []AnomalyCandidate{{"funding_extreme", last.FundingObservedAt, last.AvailableAt, rate, 0, 0.001, math.Abs(rate) >= 0.001, math.Abs(rate) <= 0.0005}}
	for _, prior := range rows[1:] {
		age := last.ObservedAt - prior.ObservedAt
		if age < 240000 {
			continue
		}
		if age > 360000 {
			break
		}
		baseline, baseErr := strconv.ParseFloat(prior.OpenInterest, 64)
		current, currentErr := strconv.ParseFloat(last.OpenInterest, 64)
		if baseErr != nil || currentErr != nil || baseline <= 0 {
			break
		}
		change := current/baseline - 1
		out = append(out, AnomalyCandidate{"oi_change", last.ObservedAt, last.AvailableAt, change, baseline, 0.05, math.Abs(change) >= 0.05, math.Abs(change) <= 0.025})
		break
	}
	return out
}
