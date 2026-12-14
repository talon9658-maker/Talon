package market

import (
	"math"
	"slices"
	"strconv"
)

type Factor struct {
	Key      string   `json:"key"`
	Score    *float64 `json:"score"`
	Weight   int      `json:"weight"`
	Required bool     `json:"required"`
}

type RadarScore struct {
	Value    *float64 `json:"value"`
	Coverage float64  `json:"coverage"`
	Version  int      `json:"version"`
	Missing  []string `json:"missing"`
	Factors  []Factor `json:"factors"`
}

func ScoreRadar(factors []Factor) RadarScore {
	result := RadarScore{Version: 1, Factors: factors, Missing: []string{}}
	var sum float64
	var expected, known int
	var missingRequired bool
	for _, factor := range factors {
		expected += factor.Weight
		if factor.Score == nil || math.IsNaN(*factor.Score) || math.IsInf(*factor.Score, 0) {
			result.Missing = append(result.Missing, factor.Key)
			missingRequired = missingRequired || factor.Required
			continue
		}
		known += factor.Weight
		sum += max(0, min(100, *factor.Score)) * float64(factor.Weight)
	}
	if expected == 0 {
		return result
	}
	result.Coverage = float64(known) / float64(expected)
	if !missingRequired && result.Coverage >= .75 {
		value := sum / float64(known)
		result.Value = &value
	}
	return result
}

func Rank(current *float64, prior []float64, minimum int, invert bool) *float64 {
	if current == nil || len(prior) < minimum {
		return nil
	}
	less, equal := 0, 0
	for _, value := range prior {
		if value < *current {
			less++
		} else if value == *current {
			equal++
		}
	}
	percentile := (float64(less) + .5*float64(equal)) / float64(len(prior))
	if invert {
		percentile = 1 - percentile
	}
	value := 100 * percentile
	return &value
}

func PriceLocation(bars []Bar, from, to, step int64, last string) *float64 {
	if int64(len(bars)) != (to-from)/step || len(bars) == 0 {
		return nil
	}
	low, high := math.Inf(1), math.Inf(-1)
	for index, bar := range bars {
		if !bar.Closed || bar.OpenAt != from+int64(index)*step {
			return nil
		}
		bottom, err := strconv.ParseFloat(bar.Low, 64)
		if err != nil {
			return nil
		}
		top, err := strconv.ParseFloat(bar.High, 64)
		if err != nil {
			return nil
		}
		low, high = min(low, bottom), max(high, top)
	}
	price, err := strconv.ParseFloat(last, 64)
	if err != nil || high <= low {
		return nil
	}
	value := 100 * max(0, min(1, 1-(price-low)/(high-low)))
	return &value
}

type BehaviorEvidence struct {
	Accumulation *bool    `json:"m02"`
	Distribution *bool    `json:"m07"`
	Reasons      []string `json:"reasons"`
}

func BehaviorSignals(location *float64, bars []Bar, volumeQ95 *float64, dayLargeNet *float64, last4hVolume *float64,
	current, previous BehaviorHour) *BehaviorEvidence {
	result := &BehaviorEvidence{Reasons: []string{}}
	if location != nil && volumeQ95 != nil && dayLargeNet != nil && last4hVolume != nil && current.Width != nil && previous.Width != nil && current.BinWidth != "" && current.BinWidth == previous.BinWidth && len(bars) == 7 {
		low, high := math.Inf(1), math.Inf(-1)
		valid := true
		for index, bar := range bars {
			if !bar.Closed || index > 0 && bar.OpenAt-bars[index-1].OpenAt != 86400000 {
				valid = false
				break
			}
			top, topErr := strconv.ParseFloat(bar.High, 64)
			bottom, bottomErr := strconv.ParseFloat(bar.Low, 64)
			if topErr != nil || bottomErr != nil || bottom <= 0 {
				valid = false
				break
			}
			high, low = max(high, top), min(low, bottom)
		}
		if valid {
			value := high/low-1 < 0.15 && *location >= 65 && *dayLargeNet > 0 && *last4hVolume >= *volumeQ95 && *current.Width < *previous.Width
			result.Accumulation = &value
			if value {
				result.Reasons = append(result.Reasons, "低位横盘、放量与大额买入，价值区收窄")
			}
		}
	}
	if location != nil && current.VolumeRatio != nil && current.LargeNet != nil && previous.LargeNet != nil && current.POC != nil && previous.POC != nil && current.BinWidth != "" && current.BinWidth == previous.BinWidth {
		value := *location <= 20 && *current.VolumeRatio >= 2 && *current.LargeNet < 0 && *previous.LargeNet < 0 && *current.POC < *previous.POC
		result.Distribution = &value
		if value {
			result.Reasons = append(result.Reasons, "高位放量、大额持续卖出，成交重心下移")
		}
	}
	return result
}

type BehaviorHour struct {
	Width, LargeNet, POC, VolumeRatio *float64
	BinWidth                          string
}

func QuoteVolume(bar Bar) (float64, bool) {
	if !bar.Closed {
		return 0, false
	}
	value, err := strconv.ParseFloat(bar.QuoteVolume, 64)
	return value, err == nil && value >= 0
}

func Quantile(values []float64, minCount int, fraction float64) *float64 {
	if len(values) < minCount {
		return nil
	}
	sorted := append([]float64{}, values...)
	slices.Sort(sorted)
	value := sorted[int(math.Ceil(fraction*float64(len(sorted))))-1]
	return &value
}
