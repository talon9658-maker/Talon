package market

import (
	"math/big"
	"time"
)

const OIStep = int64(15 * time.Minute / time.Millisecond)
const OIBaseline = 30 * 24 * 4

type OIPoint struct {
	ObservedAt  int64
	AvailableAt int64
	Quantity    string
}

type OIGrowth struct {
	Change          *big.Rat
	Rank            *big.Rat
	AvailableAt     int64
	RankAvailableAt int64
	Samples         int
}

func HistoricalOIGrowth(points []OIPoint, cutoff, asOf int64) OIGrowth {
	result := OIGrowth{}
	visible := make(map[int64]OIPoint, len(points))
	for _, point := range points {
		if point.ObservedAt <= 0 || point.ObservedAt%OIStep != 0 || point.ObservedAt > cutoff || point.AvailableAt < point.ObservedAt || point.AvailableAt > asOf {
			continue
		}
		if prior, ok := visible[point.ObservedAt]; !ok || point.AvailableAt > prior.AvailableAt {
			visible[point.ObservedAt] = point
		}
	}
	change := func(end int64) (*big.Rat, int64) {
		current, ok := visible[end]
		base, previous := visible[end-OIStep]
		if !ok || !previous {
			return nil, 0
		}
		quantity, ok := new(big.Rat).SetString(current.Quantity)
		prior, valid := new(big.Rat).SetString(base.Quantity)
		if !ok || !valid || prior.Sign() <= 0 || quantity.Sign() < 0 {
			return nil, 0
		}
		return new(big.Rat).Sub(new(big.Rat).Quo(quantity, prior), big.NewRat(1, 1)), max(current.AvailableAt, base.AvailableAt)
	}
	result.Change, result.AvailableAt = change(cutoff)
	if result.Change == nil {
		return result
	}
	result.RankAvailableAt = result.AvailableAt
	var less, equal int64
	for offset := int64(1); offset <= OIBaseline; offset++ {
		value, at := change(cutoff - offset*OIStep)
		if value == nil {
			continue
		}
		result.Samples++
		result.RankAvailableAt = max(result.RankAvailableAt, at)
		switch value.Cmp(result.Change) {
		case -1:
			less++
		case 0:
			equal++
		}
	}
	if result.Samples >= OIBaseline*9/10 {
		result.Rank = big.NewRat(2*less+equal, 2*int64(result.Samples))
	}
	return result
}
