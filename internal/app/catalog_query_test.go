package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestCatalogHTTPFiltersAndPaginatesDistinctAssets(t *testing.T) {
	server, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	btc := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	eth := btc
	eth.AssetKey, eth.Ticker, eth.Symbol, eth.Status = "binance:ETH", "ETH", "ETHUSDT", "HALTED"
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		listings := []market.Listing{btc}
		if kind == market.Spot {
			listings = append(listings, eth)
		}
		if err := server.store.SaveCatalog(t.Context(), "binance", kind, listings, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := server.store.SetWatch(t.Context(), "1", true, 0); err != nil {
		t.Fatal(err)
	}
	type catalogPage struct {
		Data []struct {
			ID      string `json:"id"`
			Ticker  string `json:"ticker"`
			Symbol  string `json:"symbol"`
			Watched bool   `json:"watched"`
		} `json:"data"`
		Next string `json:"next_cursor"`
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	get := func(path string, wantStatus int) catalogPage {
		t.Helper()
		response, err := client.Get("http://" + server.Addr() + "/api/v1/" + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != wantStatus {
			t.Fatalf("GET %s status %d, want %d", path, response.StatusCode, wantStatus)
		}
		var page catalogPage
		if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := get("assets?limit=1", 200)
	if len(first.Data) != 1 || first.Data[0].Ticker != "BTC" || !first.Data[0].Watched || first.Next != "1" {
		t.Fatalf("first assets page: %+v", first)
	}
	if next := get("assets?limit=1&cursor="+first.Next, 200); len(next.Data) != 1 || next.Data[0].Ticker != "ETH" || next.Next != "" {
		t.Fatalf("second assets page: %+v", next)
	}
	if filtered := get("assets?kind=USDT_PERP&q=btcusdt&status=TRADING", 200); len(filtered.Data) != 1 || filtered.Data[0].ID != "1" {
		t.Fatalf("asset filters: %+v", filtered)
	}
	if filtered := get("assets?kind=USDT_PERP&status=HALTED", 200); len(filtered.Data) != 0 {
		t.Fatalf("filters matched different instruments of a single asset: %+v", filtered)
	}
	if filtered := get("instruments?kind=SPOT&q=eth&status=HALTED", 200); len(filtered.Data) != 1 || filtered.Data[0].Symbol != "ETHUSDT" {
		t.Fatalf("instrument filters: %+v", filtered)
	}
	if filtered := get("instruments?q=%25", 200); len(filtered.Data) != 0 {
		t.Fatalf("literal search matched wildcard: %+v", filtered)
	}
	get("assets?status=nope", 400)
	get("instruments?kind=invalid", 400)
}

func TestQuotesHTTPFiltersByIDsAndPagesCatalogCoverage(t *testing.T) {
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now()
	btc := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	eth := btc
	eth.AssetKey, eth.Ticker, eth.Symbol = "binance:ETH", "ETH", "ETHUSDT"
	if err := store.SaveCatalog(t.Context(), "binance", market.Spot, []market.Listing{btc, eth}, now); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCatalog(t.Context(), "binance", market.Perpetual, []market.Listing{btc}, now); err != nil {
		t.Fatal(err)
	}
	quotes := market.NewQuotes()
	quotes.Directory(market.Spot, []string{btc.Symbol, eth.Symbol})
	quotes.Apply(market.Spot, []market.Ticker{{Symbol: btc.Symbol, Last: "100", ObservedAt: now.UnixMilli()}}, now, true)
	mux := http.NewServeMux()
	registerQuotes(mux, store, quotes, &feedCounters{}, false)
	get := func(query string, status int) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/quotes?"+query, nil))
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", query, response.Code, status, response.Body)
		}
		return response
	}
	var page struct {
		Data     []market.Quote `json:"data"`
		Next     *string        `json:"next_cursor"`
		Coverage struct {
			Valid    int `json:"valid"`
			Expected int `json:"expected"`
		} `json:"coverage"`
	}
	read := func(query string) {
		t.Helper()
		if err := json.Unmarshal(get(query, 200).Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
	}
	read("kind=SPOT&ids=2,1,3&limit=1")
	if len(page.Data) != 1 || page.Data[0].InstrumentID != "1" || page.Next == nil || *page.Next != "1" || page.Coverage.Valid != 1 || page.Coverage.Expected != 1 {
		t.Fatalf("first quotes page: %+v", page)
	}
	read("kind=SPOT&ids=2,1,3&limit=1&cursor=" + *page.Next)
	if len(page.Data) != 0 || page.Next != nil || page.Coverage.Valid != 0 || page.Coverage.Expected != 1 {
		t.Fatalf("missing quote should not erase catalog coverage: %+v", page)
	}
	read("kind=SPOT&q=eth&status=TRADING")
	if len(page.Data) != 0 || page.Coverage.Expected != 1 {
		t.Fatalf("directory filters were not applied before quotes: %+v", page)
	}
	read("kind=SPOT&ids=2,02")
	if len(page.Data) != 0 || page.Coverage.Expected != 1 {
		t.Fatalf("ID filtering must exclude BTC and deduplicate ETH: %+v", page)
	}
	read("kind=SPOT&ids=3,99")
	if len(page.Data) != 0 || page.Coverage.Expected != 0 {
		t.Fatalf("foreign and unknown IDs counted toward spot coverage: %+v", page)
	}
	get("kind=SPOT&ids=0", 400)
	get("kind=SPOT&ids=1,,2", 400)
	get("kind=SPOT&ids=1&q=btc", 400)
}
