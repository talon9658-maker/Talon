package binance

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"talon/internal/market"
	"time"
)

func (client Client) PositionRatios(ctx context.Context, symbol string) ([]market.PositionRatio, error) {
	if !token.MatchString(symbol) {
		return nil, errors.New("invalid position ratio symbol")
	}
	client.Endpoint.REST = strings.TrimSuffix(client.Endpoint.REST, "/fapi/v1")
	query := url.Values{"symbol": {symbol}, "period": {"5m"}, "limit": {"1"}}.Encode()
	result := make([]market.PositionRatio, 0, 3)
	for _, metric := range []struct{ kind, path string }{{"top_account", "topLongShortAccountRatio"}, {"top_position", "topLongShortPositionRatio"}, {"global_account", "globalLongShortAccountRatio"}} {
		var rows []struct {
			Symbol string `json:"symbol"`
			Value  string `json:"longShortRatio"`
			Time   int64  `json:"timestamp"`
		}
		if err := client.get(ctx, "/futures/data/"+metric.path+"?"+query, &rows); err != nil {
			return result, err
		}
		now := time.Now().UnixMilli()
		if len(rows) == 0 {
			continue
		}
		if len(rows) != 1 || rows[0].Symbol != symbol || rows[0].Time <= 0 || rows[0].Time > now || positiveDecimal(rows[0].Value) == "" {
			return result, errors.New("invalid position ratio observation")
		}
		result = append(result, market.PositionRatio{Kind: metric.kind, Value: normalizeDecimal(rows[0].Value), ObservedAt: rows[0].Time, AvailableAt: now})
	}
	return result, nil
}
