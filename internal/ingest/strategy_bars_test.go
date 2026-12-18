package ingest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
	"testing"
	"time"
)

func TestHourlyRadarBackfillUsesBoundedPagesForL3Only(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now()
	var listings []market.Listing
	for _, symbol := range []string{"BTC", "ETH"} {
		listings = append(listings, market.Listing{AssetKey: "binance:" + symbol, Ticker: symbol, Symbol: symbol + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, listings, now); err != nil {
		t.Fatal(err)
	}
	for index := range listings {
		if err := store.SetMonitorLock(ctx, int64(index+1), 3-index, now.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	limits := map[string][]int{}
	var limitsMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		if query.Get("interval") != "1h" {
			_, _ = writer.Write([]byte(`[]`))
			return
		}
		limit, _ := strconv.Atoi(query.Get("limit"))
		from, _ := strconv.ParseInt(query.Get("startTime"), 10, 64)
		to, _ := strconv.ParseInt(query.Get("endTime"), 10, 64)
		if limit > 500 || to-from+1 != int64(limit)*market.RadarHour {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		symbol := query.Get("symbol")
		limitsMu.Lock()
		limits[symbol] = append(limits[symbol], limit)
		limitsMu.Unlock()
		rows := make([][]any, 0, limit)
		for start := from; start <= to; start += market.RadarHour {
			rows = append(rows, []any{start, "100", "100", "100", "100", "1", start + market.RadarHour - 1, "100"})
		}
		_ = json.NewEncoder(writer).Encode(rows)
	}))
	defer server.Close()
	client := binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL}}
	targets := []storage.BarTarget{{ID: 1, Symbol: "BTCUSDT"}, {ID: 2, Symbol: "ETHUSDT"}}
	paused, err := store.SetResearchPaused(ctx, true, 0, now)
	if err != nil || !paused.Paused {
		t.Fatalf("pause: %+v %v", paused, err)
	}
	// Even when regular K-line slots omit BTC, its L3 baseline is needed.
	if err := seedStrategyBars(ctx, market.Spot, client, store, targets[1:], now); err != nil {
		t.Fatal(err)
	}
	limitsMu.Lock()
	btc, eth := limits["BTCUSDT"], limits["ETHUSDT"]
	limitsMu.Unlock()
	if !reflect.DeepEqual(btc, []int{168}) || !reflect.DeepEqual(eth, []int{168}) {
		t.Fatalf("pause affected core baseline or fetched extended research: BTC %v, ETH %v", btc, eth)
	}
	if _, err := store.SetResearchPaused(ctx, false, paused.Revision, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	resumedAt := time.Now()
	if err := seedStrategyBars(ctx, market.Spot, client, store, targets, resumedAt); err != nil {
		t.Fatal(err)
	}
	limitsMu.Lock()
	btc, eth = limits["BTCUSDT"], limits["ETHUSDT"]
	limitsMu.Unlock()
	wantBTC, wantETH := []int{168, 500, 54}, []int{168}
	if resumedAt.Truncate(time.Hour).After(now.Truncate(time.Hour)) {
		wantBTC, wantETH = []int{168, 1, 500, 53}, []int{168, 1}
	}
	if !reflect.DeepEqual(btc, wantBTC) || !reflect.DeepEqual(eth, wantETH) {
		t.Fatalf("resumed research did not fill only bounded excess history: BTC %v, ETH %v", btc, eth)
	}
	end := resumedAt.Truncate(time.Hour).UnixMilli()
	rows, err := store.BarsAsOf(ctx, 1, market.RadarHour, end-722*market.RadarHour, end, time.Now().UnixMilli())
	if err != nil || len(rows) != 722 {
		t.Fatalf("read back %d hourly bars: %v", len(rows), err)
	}
}
