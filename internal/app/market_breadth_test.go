package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestMarketBreadthDoesNotDisplayPersistedScanAsLiveOnDisconnect(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().Add(-time.Second)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordPriceScan(ctx, now, true, nil, nil); err != nil {
		t.Fatal(err)
	}
	quotes := market.NewQuotes()
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		quotes.Directory(kind, []string{listing.Symbol})
		quotes.CatalogStatus(kind, "ready", "", now)
		quotes.Apply(kind, []market.Ticker{{Symbol: listing.Symbol, Last: "100", ObservedAt: now.UnixMilli()}}, now, true)
	}
	mux := http.NewServeMux()
	registerMarketBreadth(mux, store, quotes)
	check := func(want string) {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/market-breadth", nil))
		var result struct {
			State  string
			Latest *storage.MarketBreadthSample
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || recorder.Code != 200 || result.State != want || result.Latest == nil || result.Latest.Status != "coverage_insufficient" {
			t.Fatalf("breadth state HTTP %d: %s, %v", recorder.Code, recorder.Body, err)
		}
	}
	check("coverage_insufficient")
	quotes.StreamStatus(market.Perpetual, "offline", "")
	check("sources_unavailable")
	back := time.Now()
	quotes.Apply(market.Perpetual, []market.Ticker{{Symbol: listing.Symbol, Last: "100", ObservedAt: back.UnixMilli()}}, back, true)
	check("warming_up")
}
