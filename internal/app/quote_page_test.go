package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestQuotesFrozenPageSortsExactDecimalsAndKeepsCoverage(t *testing.T) {
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now()
	var listings []market.Listing
	var symbols []string
	for _, ticker := range []string{"BTC", "ETH", "SOL", "XRP"} {
		symbol := ticker + "USDT"
		symbols = append(symbols, symbol)
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: symbol, Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	if err := store.SaveCatalog(t.Context(), "binance", market.Spot, listings, now); err != nil {
		t.Fatal(err)
	}
	quotes := market.NewQuotes()
	quotes.Directory(market.Spot, symbols)
	quotes.Apply(market.Spot, []market.Ticker{
		{Symbol: symbols[0], QuoteVolume: "9007199254740992.01", ObservedAt: now.UnixMilli()},
		{Symbol: symbols[1], QuoteVolume: "9007199254740992.02", ObservedAt: now.UnixMilli()},
		{Symbol: symbols[2], QuoteVolume: "9007199254740992.02", ObservedAt: now.UnixMilli()},
	}, now, true)
	handler := newQuotePageHandler(store, quotes, func() time.Time { return now })
	type responsePage struct {
		Data     []market.Quote     `json:"data"`
		Next     *string            `json:"next_cursor"`
		AsOf     int64              `json:"as_of"`
		Source   market.SourceState `json:"source"`
		Coverage quoteCoverage      `json:"coverage"`
		Snapshot string             `json:"snapshot_id"`
	}
	get := func(query string, status int) responsePage {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/quotes?"+query, nil))
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", query, response.Code, status, response.Body)
		}
		var result responsePage
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	base := "kind=SPOT&sort=quote_volume_desc&limit=1"
	first := get(base, 200)
	if len(first.Data) != 1 || first.Data[0].Symbol != symbols[1] || first.Next == nil || first.Snapshot == "" {
		t.Fatalf("wrong numeric order or no frozen snapshot: %+v", first)
	}
	now = now.Add(time.Second)
	quotes.Apply(market.Spot, []market.Ticker{{Symbol: symbols[0], QuoteVolume: "9900000000000000", ObservedAt: now.UnixMilli()}}, now, true)
	quotes.StreamStatus(market.Spot, "offline", "test disconnect")
	secondQuery := base + "&cursor=" + url.QueryEscape(*first.Next)
	second := get(secondQuery, 200)
	if len(second.Data) != 1 || second.Data[0].Symbol != symbols[2] || second.Next == nil || second.Source.Stream != "online" || second.Source.Events != first.Source.Events || second.AsOf != first.AsOf || second.Snapshot != first.Snapshot || second.Coverage.Valid != 1 {
		t.Fatalf("snapshot mutated after a newer quote and disconnect: %+v", second)
	}
	third := get(base+"&cursor="+url.QueryEscape(*second.Next), 200)
	if len(third.Data) != 1 || third.Data[0].QuoteVolume != "9007199254740992.01" || third.Next == nil {
		t.Fatalf("incorrect frozen third page: %+v", third)
	}
	fourth := get(base+"&cursor="+url.QueryEscape(*third.Next), 200)
	if len(fourth.Data) != 0 || fourth.Next != nil || fourth.Coverage.Expected != 1 {
		t.Fatalf("snapshot lost an asset without a quote: %+v", fourth)
	}
	get(secondQuery+"&q=btc", 409)
	get("kind=SPOT&sort=bogus", 400)
	get(base+"&cursor=1", 400)
	now = now.Add(31 * time.Second)
	get(secondQuery, 409)
}
