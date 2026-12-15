package binance

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"talon/internal/market"
	"time"
)

func (client Client) OpenInterestHistory(ctx context.Context, symbol string, from, to int64) ([]market.OIPoint, error) {
	if !token.MatchString(symbol) || from <= 0 || from > to || from%market.OIStep != 0 || to%market.OIStep != 0 || (to-from)/market.OIStep >= 500 {
		return nil, errors.New("invalid open interest history window")
	}
	client.Endpoint.REST = strings.TrimSuffix(client.Endpoint.REST, "/fapi/v1")
	query := url.Values{"symbol": {symbol}, "period": {"15m"}, "limit": {"500"}, "startTime": {strconv.FormatInt(from, 10)}, "endTime": {strconv.FormatInt(to, 10)}}
	var raw []struct {
		Symbol    string `json:"symbol"`
		Quantity  string `json:"sumOpenInterest"`
		Timestamp int64  `json:"timestamp"`
	}
	if err := client.get(ctx, "/futures/data/openInterestHist?"+query.Encode(), &raw); err != nil {
		return nil, err
	}
	if len(raw) > 500 {
		return nil, errors.New("open interest page exceeds Binance page limit")
	}
	stamp := time.Now().UnixMilli()
	result := make([]market.OIPoint, 0, len(raw))
	seen := make(map[int64]bool, len(raw))
	for _, row := range raw {
		if row.Symbol != symbol || row.Timestamp < from || row.Timestamp > to || row.Timestamp%market.OIStep != 0 || row.Timestamp > stamp || !decimal.MatchString(row.Quantity) || seen[row.Timestamp] {
			return nil, errors.New("invalid open interest history observation")
		}
		seen[row.Timestamp] = true
		result = append(result, market.OIPoint{ObservedAt: row.Timestamp, AvailableAt: stamp, Quantity: normalizeDecimal(row.Quantity)})
	}
	sort.Slice(result, func(left, right int) bool { return result[left].ObservedAt < result[right].ObservedAt })
	return result, nil
}
