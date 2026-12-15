package market

import (
	"math"
	"math/big"
	"slices"
	"strconv"
)

type Feature struct {
	OpenAt           int64    `json:"open_at"`
	Return           *float64 `json:"return"`
	Range            *float64 `json:"range"`
	MA5              *float64 `json:"ma5"`
	MA20             *float64 `json:"ma20"`
	MA60             *float64 `json:"ma60"`
	EMA20            *float64 `json:"ema20"`
	DIF              *float64 `json:"macd_dif"`
	DEA              *float64 `json:"macd_dea"`
	MACD             *float64 `json:"macd_hist"`
	RSI              *float64 `json:"rsi14"`
	BollUpper        *float64 `json:"boll_upper"`
	BollLower        *float64 `json:"boll_lower"`
	ATR              *float64 `json:"atr14"`
	VolumeRatio      *float64 `json:"volume_ratio20"`
	VolumePercentile *float64 `json:"volume_percentile"`
}

type smoother struct {
	period, count int
	alpha, output float64
}

func (average *smoother) push(value float64) *float64 {
	if average.count < average.period {
		average.count++
		average.output += (value - average.output) / float64(average.count)
	} else {
		average.output += average.alpha * (value - average.output)
	}
	if average.count < average.period {
		return nil
	}
	return number(average.output)
}

type sampleWindow struct {
	values      []float64
	next, count int
	sum         float64
}

func window(size int) sampleWindow { return sampleWindow{values: make([]float64, size)} }

func (samples *sampleWindow) push(value float64) {
	if samples.count == len(samples.values) {
		samples.sum -= samples.values[samples.next]
	} else {
		samples.count++
	}
	samples.values[samples.next] = value
	samples.sum += value
	samples.next = (samples.next + 1) % len(samples.values)
}

type Indicators struct {
	step                                      int64
	last                                      int64
	previous                                  float64
	close5, close20, close60, volume20        sampleWindow
	ema12, ema26, ema20, dea, gain, loss, atr smoother
}

func NewIndicators(step int64) *Indicators {
	state := &Indicators{step: step}
	state.reset()
	return state
}

func (state *Indicators) reset() {
	step := state.step
	*state = Indicators{step: step, close5: window(5), close20: window(20), close60: window(60), volume20: window(20),
		ema12: smoother{period: 12, alpha: 2.0 / 13}, ema26: smoother{period: 26, alpha: 2.0 / 27}, ema20: smoother{period: 20, alpha: 2.0 / 21},
		dea: smoother{period: 9, alpha: 0.2}, gain: smoother{period: 14, alpha: 1.0 / 14}, loss: smoother{period: 14, alpha: 1.0 / 14}, atr: smoother{period: 14, alpha: 1.0 / 14}}
}

func (state *Indicators) Push(bar Bar, asOf int64) Feature {
	feature := Feature{OpenAt: bar.OpenAt}
	if !bar.Closed || bar.AvailableAt > asOf || bar.OpenAt <= state.last {
		return feature
	}
	if err := bar.Validate(state.step); err != nil {
		return feature
	}
	if state.last != 0 && bar.OpenAt-state.last != state.step {
		state.reset()
	}
	close, _ := strconv.ParseFloat(bar.Close, 64)
	high, _ := strconv.ParseFloat(bar.High, 64)
	low, _ := strconv.ParseFloat(bar.Low, 64)
	volume, _ := strconv.ParseFloat(bar.QuoteVolume, 64)
	feature.Range = number(high/low - 1)
	if state.last > 0 {
		feature.Return = number(close/state.previous - 1)
		change := close - state.previous
		gain, loss := state.gain.push(max(0, change)), state.loss.push(max(0, -change))
		if gain != nil && loss != nil {
			feature.RSI = number(50)
			if *gain+*loss > 0 {
				feature.RSI = number(100 * (*gain) / (*gain + *loss))
			}
		}
		feature.ATR = state.atr.push(max(high-low, math.Abs(high-state.previous), math.Abs(low-state.previous)))
	}
	state.last, state.previous = bar.OpenAt, close
	state.close5.push(close)
	state.close20.push(close)
	state.close60.push(close)
	if state.close5.count == 5 {
		feature.MA5 = number(state.close5.sum / 5)
	}
	if state.close60.count == 60 {
		feature.MA60 = number(state.close60.sum / 60)
	}
	if state.close20.count == 20 {
		mean := state.close20.sum / 20
		variance := 0.0
		for _, value := range state.close20.values {
			distance := value - mean
			variance += distance * distance
		}
		width := 2 * math.Sqrt(variance/20)
		feature.MA20, feature.BollUpper, feature.BollLower = number(mean), number(mean+width), number(mean-width)
	}
	feature.EMA20 = state.ema20.push(close)
	fast, slow := state.ema12.push(close), state.ema26.push(close)
	if fast != nil && slow != nil {
		feature.DIF = number(*fast - *slow)
		feature.DEA = state.dea.push(*feature.DIF)
		if feature.DEA != nil {
			feature.MACD = number(2 * (*feature.DIF - *feature.DEA))
		}
	}
	if state.volume20.count == 20 && state.volume20.sum > 0 {
		feature.VolumeRatio = number(20 * volume / state.volume20.sum)
	}
	state.volume20.push(volume)
	return feature
}

const VolumeRankLookback = int64(30 * 24 * 60 * 60 * 1000)

func VolumeRank(bars []Bar, target Bar, step, asOf int64) *float64 {
	if step <= 0 {
		return nil
	}
	minimum := volumeRankMinimum(step)
	value := closedVolume(target, asOf)
	if value == nil || len(bars) < minimum {
		return nil
	}
	count, below, equal := 0, 0, 0
	for _, bar := range bars {
		if bar.OpenAt < target.OpenAt-VolumeRankLookback || bar.OpenAt >= target.OpenAt {
			continue
		}
		prior := closedVolume(bar, asOf)
		if prior == nil {
			continue
		}
		count++
		switch prior.Cmp(value) {
		case -1:
			below++
		case 0:
			equal++
		}
	}
	if count < minimum {
		return nil
	}
	return rankFraction(below, equal, count)
}

func VolumeRanks(bars, targets []Bar, step, asOf int64) []*float64 {
	result := make([]*float64, len(targets))
	if step <= 0 || len(targets) == 0 {
		return result
	}
	if len(targets) == 1 {
		result[0] = VolumeRank(bars, targets[0], step, asOf)
		return result
	}
	minimum := volumeRankMinimum(step)
	if len(bars) < minimum {
		return result
	}
	points := make([]volumePoint, 0, len(bars))
	values := make([]*big.Rat, 0, len(bars))
	for _, bar := range bars {
		if bar.OpenAt < targets[0].OpenAt-VolumeRankLookback || bar.OpenAt >= targets[len(targets)-1].OpenAt {
			continue
		}
		value := closedVolume(bar, asOf)
		if value == nil {
			continue
		}
		points = append(points, volumePoint{open: bar.OpenAt, value: value})
		values = append(values, value)
	}
	if len(points) < minimum {
		return result
	}
	slices.SortFunc(values, (*big.Rat).Cmp)
	values = slices.CompactFunc(values, func(left, right *big.Rat) bool { return left.Cmp(right) == 0 })
	for index := range points {
		points[index].index, _ = slices.BinarySearchFunc(values, points[index].value, (*big.Rat).Cmp)
	}
	counts := make(volumeCounts, len(values)+1)
	left, right := 0, 0
	for index, target := range targets {
		for right < len(points) && points[right].open < target.OpenAt {
			counts.add(points[right].index, 1)
			right++
		}
		for left < right && points[left].open < target.OpenAt-VolumeRankLookback {
			counts.add(points[left].index, -1)
			left++
		}
		value := closedVolume(target, asOf)
		if right-left < minimum || value == nil {
			continue
		}
		rank, equal := slices.BinarySearchFunc(values, value, (*big.Rat).Cmp)
		below := counts.prefix(rank)
		atOrBelow := below
		if equal {
			atOrBelow = counts.prefix(rank + 1)
		}
		result[index] = rankFraction(below, atOrBelow-below, right-left)
	}
	return result
}

func volumeRankMinimum(step int64) int {
	return max(int((VolumeRankLookback/step*9+9)/10), 100)
}

func rankFraction(below, equal, count int) *float64 {
	return number((float64(below) + float64(equal)/2) / float64(count))
}

func closedVolume(bar Bar, asOf int64) *big.Rat {
	if !bar.Closed || bar.AvailableAt > asOf || !barDecimal.MatchString(bar.QuoteVolume) {
		return nil
	}
	value, _ := new(big.Rat).SetString(bar.QuoteVolume)
	return value
}

type volumePoint struct {
	open  int64
	value *big.Rat
	index int
}

type volumeCounts []int

func (counts volumeCounts) add(index, delta int) {
	for node := index + 1; node < len(counts); node += node & -node {
		counts[node] += delta
	}
}

func (counts volumeCounts) prefix(length int) int {
	total := 0
	for node := length; node > 0; node -= node & -node {
		total += counts[node]
	}
	return total
}

func number(value float64) *float64 { return &value }
