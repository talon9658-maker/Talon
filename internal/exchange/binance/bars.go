package binance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"talon/internal/market"
)

func (client Client) Bars(ctx context.Context, symbol, interval string, from, to int64, limit int) ([]market.Bar, error) {
	step := market.Interval(interval).Milliseconds()
	if !token.MatchString(symbol) || step <= 0 || from < 0 || from >= to || from%step != 0 || to%step != 0 || limit < 1 || limit > 500 {
		return nil, errors.New("invalid bar request")
	}
	query := url.Values{"symbol": {symbol}, "interval": {interval}, "startTime": {strconv.FormatInt(from, 10)}, "endTime": {strconv.FormatInt(to-1, 10)}, "limit": {strconv.Itoa(limit)}}
	var raw [][]json.RawMessage
	requestedAt := time.Now().UnixMilli()
	if err := client.get(ctx, "/klines?"+query.Encode(), &raw); err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, errors.New("kline response exceeds requested limit")
	}
	seen := map[int64]bool{}
	observed := time.Now().UnixMilli()
	result := make([]market.Bar, 0, len(raw))
	for _, row := range raw {
		bar, err := decodeBar(row, step, observed)
		if err != nil {
			return nil, err
		}
		if bar.OpenAt < from || bar.OpenAt >= to {
			return nil, errors.New("kline outside requested range")
		}
		if seen[bar.OpenAt] {
			return nil, errors.New("duplicate kline in page")
		}
		if bar.OpenAt+step > requestedAt {
			bar.Closed = false
		}
		seen[bar.OpenAt] = true
		result = append(result, bar)
	}
	return result, nil
}

func decodeBar(row []json.RawMessage, step, observed int64) (market.Bar, error) {
	if len(row) < 8 {
		return market.Bar{}, errors.New("invalid kline columns")
	}
	var bar market.Bar
	var closeAt int64
	if err := json.Unmarshal(row[0], &bar.OpenAt); err != nil {
		return bar, err
	}
	if err := json.Unmarshal(row[6], &closeAt); err != nil {
		return bar, err
	}
	if bar.OpenAt >= 100000000000000 {
		if bar.OpenAt%1000 != 0 || closeAt%1000 != 999 {
			return bar, errors.New("unexpected microsecond bucket boundary")
		}
		bar.OpenAt, closeAt = bar.OpenAt/1000, closeAt/1000
	}
	if closeAt-bar.OpenAt != step-1 || observed < bar.OpenAt {
		return bar, errors.New("unexpected kline close boundary")
	}
	for index, dest := range map[int]*string{1: &bar.Open, 2: &bar.High, 3: &bar.Low, 4: &bar.Close, 5: &bar.BaseVolume, 7: &bar.QuoteVolume} {
		if err := json.Unmarshal(row[index], dest); err != nil {
			return bar, fmt.Errorf("kline column %d: %w", index, err)
		}
		if !decimal.MatchString(*dest) {
			return bar, fmt.Errorf("invalid decimal in kline column %d", index)
		}
		*dest = normalizeDecimal(*dest)
	}
	bar.AvailableAt = observed
	bar.Closed = closeAt < observed
	return bar, bar.Validate(step)
}
