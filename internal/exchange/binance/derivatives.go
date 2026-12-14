package binance

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"talon/internal/market"
)

func (client Client) Derivatives(ctx context.Context, symbol string) (market.DerivativeSample, error) {
	if !token.MatchString(symbol) {
		return market.DerivativeSample{}, errors.New("invalid derivatives symbol")
	}
	query := url.Values{"symbol": {symbol}}.Encode()
	var interest struct {
		Symbol string `json:"symbol"`
		Value  string `json:"openInterest"`
		Time   int64  `json:"time"`
	}
	if err := client.get(ctx, "/openInterest?"+query, &interest); err != nil {
		return market.DerivativeSample{}, err
	}
	var funding struct {
		Symbol string `json:"symbol"`
		Rate   string `json:"lastFundingRate"`
		Time   int64  `json:"time"`
		Next   int64  `json:"nextFundingTime"`
	}
	if err := client.get(ctx, "/premiumIndex?"+query, &funding); err != nil {
		return market.DerivativeSample{}, err
	}
	now := time.Now().UnixMilli()
	if interest.Symbol != symbol || funding.Symbol != symbol || !decimal.MatchString(interest.Value) || !decimal.MatchString(strings.TrimPrefix(funding.Rate, "-")) ||
		interest.Time <= 0 || funding.Time <= 0 || interest.Time > now+30000 || funding.Time > now+30000 || funding.Next < funding.Time {
		return market.DerivativeSample{}, errors.New("invalid Binance derivatives observation")
	}
	rate := normalizeDecimal(strings.TrimPrefix(funding.Rate, "-"))
	if rate != "0" && strings.HasPrefix(funding.Rate, "-") {
		rate = "-" + rate
	}
	return market.DerivativeSample{ObservedAt: interest.Time, AvailableAt: max(now, interest.Time, funding.Time), OpenInterest: normalizeDecimal(interest.Value),
		FundingRate: rate, FundingObservedAt: funding.Time, NextFundingAt: funding.Next}, nil
}
