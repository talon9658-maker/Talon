package binance

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"

	"talon/internal/market"
)

func (client Client) Snapshot(ctx context.Context) ([]market.Ticker, error) {
	var raw []struct {
		Symbol string `json:"symbol"`
		Last   string `json:"lastPrice"`
		Change string `json:"priceChangePercent"`
		Volume string `json:"quoteVolume"`
		Close  int64  `json:"closeTime"`
	}
	if err := client.get(ctx, "/ticker/24hr", &raw); err != nil {
		return nil, err
	}
	items := make([]market.Ticker, 0, len(raw))
	for _, item := range raw {
		if row, valid := ticker(item.Symbol, item.Last, item.Change, item.Volume, item.Close); valid {
			items = append(items, row)
		}
	}
	if len(items) == 0 {
		return nil, errors.New("Binance returned no valid tickers")
	}
	return items, nil
}

func (client Client) SnapshotSymbols(ctx context.Context, symbols []string) ([]market.Ticker, error) {
	items := make([]market.Ticker, 0, len(symbols))
	for start := 0; start < len(symbols); start += 20 {
		end := min(start+20, len(symbols))
		encoded, err := json.Marshal(symbols[start:end])
		if err != nil {
			return nil, err
		}
		var raw []struct {
			Symbol string `json:"symbol"`
			Last   string `json:"lastPrice"`
			Change string `json:"priceChangePercent"`
			Volume string `json:"quoteVolume"`
			Close  int64  `json:"closeTime"`
		}
		path := "/ticker/24hr?symbols=" + url.QueryEscape(string(encoded))
		if err := client.get(ctx, path, &raw); err != nil {
			return nil, err
		}
		for _, item := range raw {
			if row, valid := ticker(item.Symbol, item.Last, item.Change, item.Volume, item.Close); valid {
				items = append(items, row)
			}
		}
	}
	return items, nil
}

func (client Client) Stream(ctx context.Context, update func([]market.Ticker, time.Time)) error {
	return client.readStream(ctx, client.Endpoint.Stream, func(data []byte) error {
		received := time.Now()
		rows, err := streamTickers(data)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			update(rows, received)
		}
		return nil
	})
}

func (client Client) readStream(ctx context.Context, address string, receive func([]byte) error) error {
	dialCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	conn, response, err := websocket.Dial(dialCtx, address, &websocket.DialOptions{HTTPClient: client.HTTP})
	cancel()
	if err != nil {
		if response != nil && response.StatusCode != http.StatusSwitchingProtocols {
			return responseError(response)
		}
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(8 << 20)
	for {
		readCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		format, data, err := conn.Read(readCtx)
		cancel()
		if err != nil {
			return err
		}
		if format != websocket.MessageText {
			continue
		}
		if err := receive(data); err != nil {
			return err
		}
	}
}

func streamTickers(data []byte) ([]market.Ticker, error) {
	var raw []struct {
		Type    string `json:"e"`
		Symbol  string `json:"s"`
		Last    string `json:"c"`
		Open    string `json:"o"`
		OpenAt  int64  `json:"O"`
		Delta   string `json:"p"`
		Change  string `json:"P"`
		LastQty string `json:"Q"`
		Volume  string `json:"q"`
		Close   int64  `json:"C"`
		Event   int64  `json:"E"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	items := make([]market.Ticker, 0, len(raw))
	for _, item := range raw {
		stamp := item.Event
		if stamp == 0 {
			stamp = item.Close
		}
		var row market.Ticker
		var valid bool
		switch item.Type {
		case "24hrTicker":
			row, valid = ticker(item.Symbol, item.Last, item.Change, item.Volume, stamp)
		case "24hrMiniTicker":
			row, valid = miniTicker(item.Symbol, item.Last, item.Open, item.Volume, stamp)
		}
		if valid {
			items = append(items, row)
		}
	}
	return items, nil
}

func ticker(symbol, last, percent, volume string, stamp int64) (market.Ticker, bool) {
	if !decimal.MatchString(strings.TrimPrefix(percent, "-")) {
		return market.Ticker{}, false
	}
	ratio, valid := new(big.Rat).SetString(percent)
	if !valid {
		return market.Ticker{}, false
	}
	ratio.Quo(ratio, big.NewRat(100, 1))
	return quoteTicker(symbol, last, volume, stamp, ratio)
}

func miniTicker(symbol, last, open, volume string, stamp int64) (market.Ticker, bool) {
	if !decimal.MatchString(last) || positiveDecimal(open) == "" {
		return market.Ticker{}, false
	}
	closePrice, _ := new(big.Rat).SetString(last)
	openPrice, _ := new(big.Rat).SetString(open)
	change := closePrice.Sub(closePrice, openPrice)
	return quoteTicker(symbol, last, volume, stamp, change.Quo(change, openPrice))
}

func quoteTicker(symbol, last, volume string, stamp int64, ratio *big.Rat) (market.Ticker, bool) {
	if !token.MatchString(symbol) || positiveDecimal(last) == "" || !decimal.MatchString(volume) || stamp <= 0 || stamp > time.Now().Add(time.Minute).UnixMilli() {
		return market.Ticker{}, false
	}
	return market.Ticker{Symbol: symbol, Last: normalizeDecimal(last), Change24h: ratio.FloatString(26), QuoteVolume: normalizeDecimal(volume), ObservedAt: stamp}, true
}
