package ingest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

func TestDerivativeCollectorIsolatesSymbolFailureAndHonorsMarketLimit(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().Add(-time.Second)
	var listings []market.Listing
	for _, ticker := range []string{"BTC", "ETH", "SOL", "XRP"} {
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: ticker + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	if err := store.SaveCatalog(ctx, "binance", market.Perpetual, listings, now); err != nil {
		t.Fatal(err)
	}
	for index := range listings {
		if err := store.SetMonitorLock(ctx, int64(index+1), 2, now.Add(time.Duration(index)*time.Millisecond).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := r.URL.Query().Get("symbol")
		mu.Lock()
		calls = append(calls, symbol+r.URL.Path)
		mu.Unlock()
		switch {
		case symbol == "BTCUSDT":
			w.WriteHeader(404)
		case symbol == "SOLUSDT":
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(429)
		case r.URL.Path == "/openInterest":
			fmt.Fprintf(w, `{"symbol":%q,"openInterest":"124.001000","time":%d}`, symbol, now.UnixMilli())
		case r.URL.Path == "/premiumIndex":
			fmt.Fprintf(w, `{"symbol":%q,"lastFundingRate":"-0.0001","time":%d,"nextFundingTime":%d}`, symbol, now.UnixMilli(), now.Add(time.Hour).UnixMilli())
		default:
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(server.Close)
	client := binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL}}
	for range 2 {
		err := sampleDerivatives(ctx, client, store)
		if err == nil || !historySourceLimited(err) {
			t.Fatalf("missing source limit: %v", err)
		}
		if wait := retryDelay(err, time.Minute); wait < 115*time.Second {
			t.Fatalf("upstream Retry-After was ignored: %s", wait)
		}
	}
	mu.Lock()
	want := []string{"BTCUSDT/openInterest", "ETHUSDT/openInterest", "ETHUSDT/premiumIndex", "SOLUSDT/openInterest"}
	captured := slices.Clone(calls)
	mu.Unlock()
	if !slices.Equal(captured, append(slices.Clone(want), want...)) {
		t.Fatalf("symbol error starved later targets or rate limit was bypassed: %v", captured)
	}
	rows, err := store.Derivatives(ctx, 2, time.Now().UnixMilli(), 10)
	if err != nil || len(rows) != 1 || rows[0].OpenInterest != "124.001" || rows[0].FundingRate != "-0.0001" {
		t.Fatalf("duplicate sample or lost OI units: %+v %v", rows, err)
	}
	if err := store.SetMonitorLock(ctx, 2, 1, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	plan, err := store.MonitorAssetPlan(ctx, 2, time.Now().UnixMilli())
	if err != nil || plan.Markets[market.Perpetual].State != "level1" {
		t.Fatalf("releasing the lock kept collector selection: %+v %v", plan, err)
	}
}
