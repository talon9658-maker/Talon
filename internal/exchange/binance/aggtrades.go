package binance

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"

	"talon/internal/market"
)

const aggregateTradePageSize = 1000

var (
	errInvalidAggregateTradeRequest  = errors.New("invalid aggregate trade request")
	errInvalidAggregateTradeResponse = errors.New("invalid aggregate trade response")
)

func (client Client) AggregateTrades(ctx context.Context, symbol string, fromID int64) ([]market.Trade, error) {
	if !token.MatchString(symbol) || fromID <= 0 {
		return nil, errInvalidAggregateTradeRequest
	}
	query := url.Values{
		"symbol": {symbol},
		"fromId": {strconv.FormatInt(fromID, 10)},
		"limit":  {strconv.Itoa(aggregateTradePageSize)},
	}
	var payload []struct {
		ID         int64  `json:"a"`
		Price      string `json:"p"`
		Quantity   string `json:"q"`
		FirstID    int64  `json:"f"`
		LastID     int64  `json:"l"`
		ObservedAt int64  `json:"T"`
		BuyerMaker *bool  `json:"m"`
		BestMatch  bool   `json:"M"`
	}
	if err := client.get(ctx, "/aggTrades?"+query.Encode(), &payload); err != nil {
		return nil, err
	}
	trades := make([]market.Trade, 0, len(payload))
	now := time.Now().UnixMilli()
	expected := fromID
	for _, row := range payload {
		if row.ID != expected || row.FirstID <= 0 || row.LastID < row.FirstID || row.ObservedAt <= 0 || row.ObservedAt > now+30000 || row.BuyerMaker == nil || positiveDecimal(row.Price) == "" || positiveDecimal(row.Quantity) == "" {
			return nil, errInvalidAggregateTradeResponse
		}
		trades = append(trades, market.Trade{Symbol: symbol, ID: row.ID, ObservedAt: row.ObservedAt, Price: row.Price, Quantity: row.Quantity, BuyerMaker: *row.BuyerMaker})
		expected++
	}
	return trades, nil
}
