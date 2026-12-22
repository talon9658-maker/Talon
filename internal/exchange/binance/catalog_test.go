package binance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"talon/internal/market"
)

func TestCatalogOmitsSpotPermissionSets(t *testing.T) {
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		t.Run(string(kind), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				want := ""
				if kind == market.Spot {
					want = "false"
				}
				if r.URL.Path != "/exchangeInfo" || r.URL.Query().Get("showPermissionSets") != want {
					http.Error(w, "unexpected exchangeInfo query", http.StatusBadRequest)
					return
				}
				io.WriteString(w, `{"symbols":[{"symbol":"BTCUSDT","baseAsset":"BTC","quoteAsset":"USDT","marginAsset":"USDT","contractType":"PERPETUAL","status":"TRADING","isSpotTradingAllowed":true,"filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01"},{"filterType":"LOT_SIZE","stepSize":"0.001"}]}]}`)
			}))
			defer server.Close()
			client := Client{HTTP: server.Client(), Endpoint: Endpoint{REST: server.URL}}
			catalog, err := client.Catalog(context.Background(), kind)
			if err != nil || len(catalog.Listings) != 1 || catalog.Listings[0].Symbol != "BTCUSDT" {
				t.Fatalf("unexpected catalog: %+v, %v", catalog, err)
			}
		})
	}
}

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

func TestStreamTickersDerivesSpotChangeFromOpeningPrice(t *testing.T) {
	payload := []byte(`[
		{"e":"24hrMiniTicker","s":"BTCUSDT","c":"99.5","o":"100","q":"12000.50","E":1790000000000},
		{"e":"24hrMiniTicker","s":"ETHUSDT","c":"105","o":"100","q":"500","E":1790000000001},
		{"e":"24hrMiniTicker","s":"BADUSDT","c":"3","o":"0","q":"10","E":1790000000000},
		{"e":"24hrTicker","s":"SOLUSDT","c":"10","P":"2.5","p":"0.24","q":"120","Q":"2","O":1789913600002,"E":1790000000002}
	]`)
	rows, err := streamTickers(payload)
	if err != nil || len(rows) != 3 {
		t.Fatalf("unexpected tickers: %+v, %v", rows, err)
	}
	if rows[2].QuoteVolume != "120" {
		t.Fatalf("last quantity overwrote quote volume: %+v", rows[2])
	}
	if rows[0].Symbol != "BTCUSDT" || rows[0].Last != "99.5" || rows[0].Change24h != "-0.00500000000000000000000000" || rows[0].QuoteVolume != "12000.5" || rows[0].ObservedAt != 1790000000000 || rows[1].Change24h != "0.05000000000000000000000000" || rows[2].Change24h != "0.02500000000000000000000000" {
		t.Fatalf("unexpected ticker values: %+v", rows)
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

func TestSnapshotSymbolsRequestsWatchedAssetsInBoundedBatches(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var symbols []string
		if err := json.Unmarshal([]byte(r.URL.Query().Get("symbols")), &symbols); err != nil || len(symbols) == 0 || len(symbols) > 20 {
			http.Error(w, "invalid symbol batch", http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `[{"symbol":%q,"lastPrice":"1","priceChangePercent":"0","quoteVolume":"1","closeTime":%d}]`, symbols[0], time.Now().UnixMilli())
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), Endpoint: Endpoint{REST: server.URL}}
	symbols := make([]string, 21)
	for index := range symbols {
		symbols[index] = fmt.Sprintf("COIN%dUSDT", index)
	}
	rows, err := client.SnapshotSymbols(context.Background(), symbols)
	if err != nil || requests != 2 || len(rows) != 2 {
		t.Fatalf("snapshot batches were not bounded: requests=%d rows=%d err=%v", requests, len(rows), err)
	}
}
