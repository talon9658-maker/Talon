package market

type DerivativeSample struct {
	ObservedAt        int64  `json:"observed_at"`
	AvailableAt       int64  `json:"available_at"`
	OpenInterest      string `json:"open_interest"`
	FundingRate       string `json:"funding_rate"`
	FundingObservedAt int64  `json:"funding_observed_at"`
	NextFundingAt     int64  `json:"next_funding_at"`
}
