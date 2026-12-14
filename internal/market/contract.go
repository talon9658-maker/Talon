package market

import (
	"math"
	"strconv"
)

type PositionRatio struct {
	Kind        string `json:"kind"`
	Value       string `json:"value"`
	ObservedAt  int64  `json:"observed_at"`
	AvailableAt int64  `json:"available_at"`
}

type ContractView struct {
	Spot                  DepthView       `json:"spot"`
	Perpetual             DepthView       `json:"perpetual"`
	Basis                 *float64        `json:"basis,omitempty"`
	OIChange              *float64        `json:"oi_change_5m,omitempty"`
	Ratios                []PositionRatio `json:"ratios"`
	RatioDisagreement     *float64        `json:"ratio_disagreement,omitempty"`
	SpotTakerBalance      *float64        `json:"spot_taker_balance,omitempty"`
	PerpetualTakerBalance *float64        `json:"perpetual_taker_balance,omitempty"`
	Divergence            *bool           `json:"flow_divergence,omitempty"`
}

func ContractBasis(spot, perpetual DepthView, multiplier string) *float64 {
	if spot.Status != "OK" || perpetual.Status != "OK" || spot.Mid <= 0 || perpetual.Mid <= 0 || absMilliseconds(spot.ObservedAt-perpetual.ObservedAt) > 2000 {
		return nil
	}
	contract, err := strconv.ParseFloat(multiplier, 64)
	if err != nil || contract <= 0 || math.IsNaN(contract) || math.IsInf(contract, 0) {
		return nil
	}
	value := (perpetual.Mid/contract - spot.Mid) / spot.Mid
	return &value
}

func OpenInterestChange(rows []DerivativeSample, now int64) *float64 {
	if len(rows) == 0 || now-rows[0].ObservedAt > 180000 {
		return nil
	}
	latest, err := strconv.ParseFloat(rows[0].OpenInterest, 64)
	if err != nil || latest < 0 {
		return nil
	}
	for _, row := range rows[1:] {
		delta := rows[0].ObservedAt - row.ObservedAt
		if delta < 240000 {
			continue
		}
		if delta > 360000 {
			break
		}
		base, err := strconv.ParseFloat(row.OpenInterest, 64)
		if err != nil || base <= 0 {
			return nil
		}
		value := latest/base - 1
		return &value
	}
	return nil
}

func AccountDisagreement(rows []PositionRatio, now int64) *float64 {
	var top, all PositionRatio
	for _, row := range rows {
		switch row.Kind {
		case "top_account":
			top = row
		case "global_account":
			all = row
		}
	}
	if top.ObservedAt <= 0 || top.ObservedAt != all.ObservedAt || now-top.ObservedAt > 15*60000 {
		return nil
	}
	topValue, topErr := strconv.ParseFloat(top.Value, 64)
	allValue, allErr := strconv.ParseFloat(all.Value, 64)
	if topErr != nil || allErr != nil || topValue <= 0 || allValue <= 0 {
		return nil
	}
	value := math.Log(topValue) - math.Log(allValue)
	return &value
}

func TradeBalance(summary TradeWindow) *float64 {
	if summary.Status != "OK" || summary.BuyShare == nil {
		return nil
	}
	value := 2*(*summary.BuyShare) - 1
	return &value
}

func absMilliseconds(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}
