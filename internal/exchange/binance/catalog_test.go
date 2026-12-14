package binance

import (
	"encoding/json"
	"testing"
	"time"

	"talon/internal/market"
)

func TestCatalogClassifiesAllSymbols(t *testing.T) {
	var spot []symbol
	if err := json.Unmarshal([]byte(`[
		{"symbol":"BTCUSDT","baseAsset":"BTC","quoteAsset":"USDT","status":"TRADING","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01000"},{"filterType":"LOT_SIZE","stepSize":"0.001"}]},
		{"symbol":"ETHBTC","baseAsset":"ETH","quoteAsset":"BTC"},
		{"symbol":"USDCUSDT","baseAsset":"USDC","quoteAsset":"USDT"},
		{"symbol":"BTCUPUSDT","baseAsset":"BTCUP","quoteAsset":"USDT"},
		{"symbol":"PENDINGUSDT","baseAsset":"PENDING","quoteAsset":"USDT"}
	]`), &spot); err != nil {
		t.Fatal(err)
	}
	result, err := normalize(spot, market.Spot)
	if err != nil || len(result.Listings) != 1 || len(result.Excluded) != 3 || len(result.Pending) != 1 || result.Listings[0].Tick != "0.01" {
		t.Fatalf("spot: %+v %v", result, err)
	}
	future := spot[0]
	future.Contract, future.Margin = "PERPETUAL", "USDT"
	bundle, next := future, future
	bundle.Symbol, bundle.Base = "1000PEPEUSDT", "1000PEPE"
	next.Symbol, next.Base, next.Contract = "ETHUSDT", "ETH", "CURRENT_QUARTER"
	result, err = normalize([]symbol{future, bundle, next}, market.Perpetual)
	if err != nil || len(result.Listings) != 1 || result.Pending[bundle.Symbol] != "unverified_contract_multiplier" || len(result.Excluded) != 1 {
		t.Fatalf("futures: %+v %v", result, err)
	}
	if _, err := normalize([]symbol{future, future}, market.Perpetual); err == nil {
		t.Fatal("accepted duplicate futures symbol")
	}
}

func TestTickerPreservesPriceAndPercentUnits(t *testing.T) {
	row, ok := ticker("BTCUSDT", "120000.500", "-2.5", "1000000000000.5", time.Now().UnixMilli())
	if !ok || row.Last != "120000.5" || row.Change24h != "-0.02500000000000000000000000" || row.QuoteVolume != "1000000000000.5" {
		t.Fatalf("unexpected ticker %v", row)
	}
	if _, ok := ticker("BTCUSDT", "0", "2.5", "5", time.Now().UnixMilli()); ok {
		t.Fatal("accepted zero price")
	}
}
