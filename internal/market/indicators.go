package market

import (
	"math"
	"strconv"
)

type Feature struct {
	OpenAt           int64    `json:"open_at"`
	Return           *float64 `json:"return"`
	Range            *float64 `json:"range"`
	MA20             *float64 `json:"ma20"`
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
	close20, volume20                         sampleWindow
	ema12, ema26, ema20, dea, gain, loss, atr smoother
}

func NewIndicators(step int64) *Indicators {
	state := &Indicators{step: step}
	state.reset()
	return state
}

func (state *Indicators) reset() {
	step := state.step
	*state = Indicators{step: step, close20: window(20), volume20: window(20),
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
	state.close20.push(close)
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

func VolumeRank(bars []Bar, target Bar, step, asOf int64) *float64 {
	if step <= 0 || !target.Closed || target.AvailableAt > asOf {
		return nil
	}
	const month = 2592000000
	minimum := int((month/step*9 + 9) / 10)
	volume, err := strconv.ParseFloat(target.QuoteVolume, 64)
	if err != nil {
		return nil
	}
	count, below, equal := 0, 0, 0
	for _, bar := range bars {
		if bar.OpenAt >= target.OpenAt || bar.OpenAt < target.OpenAt-month || !bar.Closed || bar.AvailableAt > asOf {
			continue
		}
		prior, err := strconv.ParseFloat(bar.QuoteVolume, 64)
		if err != nil {
			continue
		}
		count++
		if prior < volume {
			below++
		} else if prior == volume {
			equal++
		}
	}
	if count < max(minimum, 100) {
		return nil
	}
	return number((float64(below) + 0.5*float64(equal)) / float64(count))
}

func number(value float64) *float64 { return &value }
