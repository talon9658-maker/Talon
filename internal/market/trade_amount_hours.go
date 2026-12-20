package market

import (
	"errors"
	"maps"
	"math"
	"slices"
)

const TradeAmountHistogramVersion = 1
const maxTradeAmountBins = 2048

type TradeAmountHour struct {
	OpenAt int64         `json:"open_at"`
	Count  int64         `json:"count"`
	Bins   map[int]int64 `json:"bins"`
}

func (hour TradeAmountHour) Validate() error {
	if hour.OpenAt <= 0 || hour.OpenAt%hourMS != 0 || hour.Count < 0 || hour.Bins == nil || len(hour.Bins) > maxTradeAmountBins {
		return errors.New("invalid trade amount hour")
	}
	remaining := hour.Count
	for bin, count := range hour.Bins {
		if bin < -6000 || bin > 6000 || count <= 0 || count > remaining {
			return errors.New("invalid trade amount histogram")
		}
		remaining -= count
	}
	if remaining != 0 {
		return errors.New("trade amount histogram count mismatch")
	}
	return nil
}

func (accumulator *TradeAccumulator) RestoreAmountHours(history []TradeAmountHour) {
	if accumulator.lastID != 0 {
		return
	}
	accumulator.hours = nil
	for _, hour := range history[max(0, len(history)-24):] {
		if hour.Validate() != nil {
			continue
		}
		accumulator.hours = append(accumulator.hours, hourAmounts{start: hour.OpenAt, full: true, counts: maps.Clone(hour.Bins), count: hour.Count})
	}
}

func (accumulator *TradeAccumulator) TakeAmountHour() *TradeAmountHour {
	result := accumulator.closedAmountHour
	accumulator.closedAmountHour = nil
	return result
}

func (accumulator *TradeAccumulator) rollAmountHour(newHour, observed int64, continuous bool) {
	accumulator.activeHour.full = accumulator.activeHour.full && newHour-accumulator.activeHour.start == hourMS && accumulator.lastAt >= newHour-minuteMS && observed < newHour+minuteMS && continuous
	if accumulator.activeHour.full {
		hour := accumulator.activeHour
		accumulator.closedAmountHour = &TradeAmountHour{OpenAt: hour.start, Count: hour.count, Bins: hour.counts}
		accumulator.hours = append(accumulator.hours, hour)
	}
	accumulator.freezeThresholds(newHour)
	accumulator.activeHour = hourAmounts{start: newHour, full: continuous && accumulator.lastAt >= newHour-minuteMS && observed < newHour+minuteMS, counts: make(map[int]int64)}
}

func (accumulator *TradeAccumulator) freezeThresholds(newHour int64) {
	accumulator.hours = slices.DeleteFunc(accumulator.hours, func(hour hourAmounts) bool { return hour.start < newHour-24*hourMS || hour.start >= newHour })
	accumulator.thresholds = nil
	if len(accumulator.hours) == 24 {
		complete := true
		for index, hour := range accumulator.hours {
			if hour.start != newHour-int64(24-index)*hourMS {
				complete = false
				break
			}
		}
		if complete {
			accumulator.thresholds = tradeThresholds(accumulator.hours)
		}
	}
}

func amountHistogramBin(amount float64) int {
	return int(math.Floor(math.Log(amount) / math.Log(amountRatio)))
}
