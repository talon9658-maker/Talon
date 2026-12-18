package binance

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"talon/internal/market"
	"time"
)

func (client Client) TradeStream(ctx context.Context, symbols []string, receive func(market.Trade, int64) error) error {
	if len(symbols) == 0 || len(symbols) > 20 {
		return errors.New("invalid trade stream subscription")
	}
	address, err := url.Parse(client.Endpoint.Combined)
	if err != nil {
		return err
	}
	allowed := map[string]bool{}
	streams := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		if !token.MatchString(symbol) || allowed[symbol] {
			return errors.New("invalid trade stream symbol")
		}
		allowed[symbol] = true
		streams = append(streams, strings.ToLower(symbol)+"@aggTrade")
	}
	query := address.Query()
	query.Set("streams", strings.Join(streams, "/"))
	address.RawQuery = query.Encode()
	return client.readStream(ctx, address.String(), func(data []byte) error {
		var raw struct {
			Data struct {
				Type       string `json:"e"`
				EventAt    int64  `json:"E"`
				Symbol     string `json:"s"`
				ID         int64  `json:"a"`
				ObservedAt int64  `json:"T"`
				Price      string `json:"p"`
				Quantity   string `json:"q"`
				BuyerMaker *bool  `json:"m"`
				BestMatch  bool   `json:"M"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		trade := raw.Data
		now := time.Now().UnixMilli()
		if trade.Type != "aggTrade" || !allowed[trade.Symbol] || trade.ID <= 0 || trade.ObservedAt <= 0 || trade.ObservedAt > now+30000 || trade.BuyerMaker == nil || positiveDecimal(trade.Price) == "" || positiveDecimal(trade.Quantity) == "" {
			return errors.New("invalid aggregate trade event")
		}
		if trade.ObservedAt > now {
			return nil
		}
		return receive(market.Trade{Symbol: trade.Symbol, ID: trade.ID, ObservedAt: trade.ObservedAt, Price: trade.Price, Quantity: trade.Quantity, BuyerMaker: *trade.BuyerMaker}, now)
	})
}
