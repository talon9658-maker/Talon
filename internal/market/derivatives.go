package market

import "time"

type DerivativeSample struct {
	ObservedAt        int64  `json:"observed_at"`
	AvailableAt       int64  `json:"available_at"`
	OpenInterest      string `json:"open_interest"`
	FundingRate       string `json:"funding_rate"`
	FundingObservedAt int64  `json:"funding_observed_at"`
	NextFundingAt     int64  `json:"next_funding_at"`
}

func DerivativeQualities(sample DerivativeSample, asOf int64) (openInterest, funding string) {
	quality := func(observedAt int64) string {
		if observedAt <= 0 || observedAt > asOf || sample.AvailableAt <= 0 || sample.AvailableAt > asOf {
			return "WARMUP"
		}
		if asOf-observedAt > (3 * time.Minute).Milliseconds() {
			return "STALE"
		}
		return "OK"
	}
	return quality(sample.ObservedAt), quality(sample.FundingObservedAt)
}
