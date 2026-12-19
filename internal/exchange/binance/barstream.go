package binance

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"talon/internal/market"
)

func (client Client) BarStream(ctx context.Context, symbols []string, interval string, receive func(string, market.Bar) error) error {
	step := market.Interval(interval).Milliseconds()
	if interval == "1w" {
		step = (7 * 24 * time.Hour).Milliseconds()
	}
	if step == 0 || len(symbols) == 0 || len(symbols) > 20 {
		return errors.New("invalid Binance K-line subscription")
	}
	address, err := url.Parse(client.Endpoint.Combined)
	if err != nil {
		return err
	}
	streams := make([]string, 0, len(symbols))
	allowed := make(map[string]bool, len(symbols))
	for _, symbol := range symbols {
		if !token.MatchString(symbol) || allowed[symbol] {
			return errors.New("invalid Binance K-line symbol")
		}
		allowed[symbol] = true
		streams = append(streams, strings.ToLower(symbol)+"@kline_"+interval)
	}
	query := address.Query()
	query.Set("streams", strings.Join(streams, "/"))
	address.RawQuery = query.Encode()
	latest := make(map[string]int64, len(symbols))
	return client.readStream(ctx, address.String(), func(data []byte) error {
		var raw struct {
			Data struct {
				Type    string `json:"e"`
				EventAt int64  `json:"E"`
				Symbol  string `json:"s"`
				Kline   struct {
					// Binance keys are case-sensitive. Bind both cases to prevent
					// encoding/json from folding L, V and Q onto low and total volumes.
					LastTradeID int64  `json:"L"`
					TakerBase   string `json:"V"`
					TakerQuote  string `json:"Q"`
					Symbol      string `json:"s"`
					Interval    string `json:"i"`
					OpenAt      int64  `json:"t"`
					EndAt       int64  `json:"T"`
					Open        string `json:"o"`
					High        string `json:"h"`
					Low         string `json:"l"`
					Close       string `json:"c"`
					BaseVolume  string `json:"v"`
					QuoteVolume string `json:"q"`
					Closed      bool   `json:"x"`
				} `json:"k"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		event, kline := raw.Data, raw.Data.Kline
		if event.Type != "kline" || !allowed[event.Symbol] || event.Symbol != kline.Symbol || kline.Interval != interval || kline.EndAt-kline.OpenAt != step-1 {
			return errors.New("unexpected Binance K-line event")
		}
		stamp := time.Now().UnixMilli()
		if event.EventAt < kline.OpenAt || event.EventAt > stamp+30000 || kline.Closed && event.EventAt < kline.EndAt {
			return errors.New("invalid Binance K-line event time")
		}
		if event.EventAt <= latest[event.Symbol] {
			return nil
		}
		latest[event.Symbol] = event.EventAt
		bar := market.Bar{OpenAt: kline.OpenAt, Open: kline.Open, High: kline.High, Low: kline.Low, Close: kline.Close,
			BaseVolume: kline.BaseVolume, QuoteVolume: kline.QuoteVolume, Closed: kline.Closed, AvailableAt: max(event.EventAt, stamp)}
		if bar.Closed {
			bar.AvailableAt = max(bar.AvailableAt, kline.OpenAt+step)
		}
		if err := bar.Validate(step); err != nil {
			return err
		}
		bar.Open, bar.High, bar.Low, bar.Close = normalizeDecimal(bar.Open), normalizeDecimal(bar.High), normalizeDecimal(bar.Low), normalizeDecimal(bar.Close)
		bar.BaseVolume, bar.QuoteVolume = normalizeDecimal(bar.BaseVolume), normalizeDecimal(bar.QuoteVolume)
		return receive(event.Symbol, bar)
	})
}
