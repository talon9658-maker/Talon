package binance

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"talon/internal/market"
	"time"
)

func (client Client) DepthSnapshot(ctx context.Context, symbol string) (market.DepthSnapshot, error) {
	return client.DepthSnapshotWithLimit(ctx, symbol, 500)
}

func (client Client) DepthSnapshotWithLimit(ctx context.Context, symbol string, limit int) (market.DepthSnapshot, error) {
	var snapshot market.DepthSnapshot
	if !token.MatchString(symbol) {
		return snapshot, errors.New("invalid depth symbol")
	}
	params := url.Values{"symbol": {symbol}, "limit": {strconv.Itoa(limit)}}
	err := client.get(ctx, "/depth?"+params.Encode(), &snapshot)
	return snapshot, err
}

func (client Client) DepthStream(ctx context.Context, symbol string, receive func(market.DepthUpdate) error) error {
	if !token.MatchString(symbol) {
		return errors.New("invalid depth symbol")
	}
	address, err := url.Parse(client.Endpoint.Combined)
	if err != nil {
		return err
	}
	query := address.Query()
	query.Set("streams", strings.ToLower(symbol)+"@depth")
	address.RawQuery = query.Encode()
	return client.readStream(ctx, address.String(), func(data []byte) error {
		var frame struct {
			Data struct {
				Type string `json:"e"`
				market.DepthUpdate
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &frame); err != nil {
			return err
		}
		update := frame.Data.DepthUpdate
		now := time.Now().UnixMilli()
		if frame.Data.Type != "depthUpdate" || update.Symbol != symbol || update.At > now+30000 || len(update.Bids) > 1500 || len(update.Asks) > 1500 {
			return errors.New("invalid Binance depth update")
		}
		return receive(update)
	})
}
