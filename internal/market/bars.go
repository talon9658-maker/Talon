package market

import (
	"errors"
	"math/big"
	"regexp"
	"time"
)

type Bar struct {
	OpenAt      int64  `json:"open_at"`
	Open        string `json:"open"`
	High        string `json:"high"`
	Low         string `json:"low"`
	Close       string `json:"close"`
	BaseVolume  string `json:"base_volume"`
	QuoteVolume string `json:"quote_volume"`
	Closed      bool   `json:"closed"`
	AvailableAt int64  `json:"available_at"`
}

type Gap struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

func Interval(value string) time.Duration {
	switch value {
	case "1m":
		return time.Minute
	case "5m":
		return 5 * time.Minute
	case "15m":
		return 15 * time.Minute
	case "1h":
		return time.Hour
	case "4h":
		return 4 * time.Hour
	case "1d":
		return 24 * time.Hour
	default:
		return 0
	}
}

var barDecimal = regexp.MustCompile(`^[0-9]{1,24}(\.[0-9]{1,24})?$`)

func (bar Bar) Validate(step int64) error {
	// Binance weeks open Monday at 00:00 UTC, four days after the Unix epoch.
	var offset int64
	if step == (7 * 24 * time.Hour).Milliseconds() {
		offset = (4 * 24 * time.Hour).Milliseconds()
	}
	if step <= 0 || bar.OpenAt <= 0 || (bar.OpenAt-offset)%step != 0 || bar.AvailableAt < bar.OpenAt || bar.Closed && bar.AvailableAt-bar.OpenAt < step {
		return errors.New("invalid bar time bucket")
	}
	values := make([]*big.Rat, 0, 6)
	for _, text := range []string{bar.Open, bar.High, bar.Low, bar.Close, bar.BaseVolume, bar.QuoteVolume} {
		if !barDecimal.MatchString(text) {
			return errors.New("invalid bar decimal")
		}
		value, _ := new(big.Rat).SetString(text)
		values = append(values, value)
	}
	open, high, low, close := values[0], values[1], values[2], values[3]
	if low.Sign() <= 0 || low.Cmp(open) > 0 || low.Cmp(close) > 0 || high.Cmp(open) < 0 || high.Cmp(close) < 0 {
		return errors.New("invalid OHLC range")
	}
	return nil
}

func MissingBars(bars []Bar, from, to, step, asOf int64) []Gap {
	gaps := make([]Gap, 0)
	if step <= 0 {
		return gaps
	}
	stop := min(to, asOf-asOf%step)
	start := from
	for _, bar := range bars {
		if !bar.Closed || bar.AvailableAt > asOf || bar.OpenAt < start || bar.OpenAt >= stop {
			continue
		}
		if bar.OpenAt > start {
			gaps = append(gaps, Gap{start, bar.OpenAt})
		}
		start = bar.OpenAt + step
	}
	if start < stop {
		gaps = append(gaps, Gap{start, stop})
	}
	return gaps
}
