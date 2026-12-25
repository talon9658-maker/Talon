package market

import "slices"

type depthPoint struct {
	at     int64
	amount float64
}

// DepthSeries calculates changes against each price band's trailing five-minute median.
type DepthSeries struct {
	last, since int64
	history     map[int][]depthPoint
}

func (series *DepthSeries) Last() int64 { return series.last }

func (series *DepthSeries) Reset(at int64) {
	*series = DepthSeries{last: at}
}

func (series *DepthSeries) Record(view *DepthView) {
	if series.since == 0 || view.AvailableAt-series.last > 15000 {
		series.since = view.AvailableAt
		series.history = map[int][]depthPoint{}
	}
	series.last = view.AvailableAt
	view.ContinuousSince = series.since
	for index := range view.Bands {
		band := &view.Bands[index]
		if band.Bid == nil {
			delete(series.history, band.BasisPoints)
			continue
		}
		samples := series.history[band.BasisPoints]
		for len(samples) > 0 && samples[0].at < view.AvailableAt-300000 {
			samples = samples[1:]
		}
		if len(samples) > 0 && samples[0].at <= view.AvailableAt-285000 {
			values := make([]float64, len(samples))
			for index, point := range samples {
				values[index] = point.amount
			}
			slices.Sort(values)
			middle := len(values) / 2
			median := values[middle]
			if len(values)%2 == 0 {
				median = median/2 + values[middle-1]/2
			}
			if median > 0 {
				change := *band.Bid/median - 1
				band.BidDrop5m = &change
			}
		}
		series.history[band.BasisPoints] = append(samples, depthPoint{view.AvailableAt, *band.Bid})
	}
}
