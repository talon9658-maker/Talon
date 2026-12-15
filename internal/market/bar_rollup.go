package market

import (
	"math/big"
	"strings"
)

func RollupBars(rows []Bar, from, step, outputStep, asOf int64) (Bar, bool) {
	if step <= 0 || outputStep <= step || outputStep%step != 0 || from%outputStep != 0 || len(rows) == 0 || int64(len(rows)) != outputStep/step {
		return Bar{}, false
	}
	var high, low *big.Rat
	var base, quote big.Rat
	result := Bar{OpenAt: from, Open: rows[0].Open, Close: rows[len(rows)-1].Close, Closed: true, AvailableAt: from + outputStep}
	for index, bar := range rows {
		if !bar.Closed || bar.OpenAt != from+int64(index)*step || bar.AvailableAt > asOf || bar.Validate(step) != nil {
			return Bar{}, false
		}
		peak, _ := new(big.Rat).SetString(bar.High)
		trough, _ := new(big.Rat).SetString(bar.Low)
		if high == nil || peak.Cmp(high) > 0 {
			high, result.High = peak, bar.High
		}
		if low == nil || trough.Cmp(low) < 0 {
			low, result.Low = trough, bar.Low
		}
		quantity, _ := new(big.Rat).SetString(bar.BaseVolume)
		amount, _ := new(big.Rat).SetString(bar.QuoteVolume)
		base.Add(&base, quantity)
		quote.Add(&quote, amount)
		result.AvailableAt = max(result.AvailableAt, bar.AvailableAt)
	}
	result.BaseVolume = strings.TrimRight(strings.TrimRight(base.FloatString(24), "0"), ".")
	result.QuoteVolume = strings.TrimRight(strings.TrimRight(quote.FloatString(24), "0"), ".")
	return result, result.Validate(outputStep) == nil
}
