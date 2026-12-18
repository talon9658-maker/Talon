package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestWatchUsesSpareL3CapacityAndRespectsLock(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var listings []market.Listing
	var watches []storage.WatchTarget
	for index := range market.DefaultCollectorLimit + 1 {
		id := fmt.Sprint(index + 1)
		ticker := "ALT" + id
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: ticker + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
		watches = append(watches, storage.WatchTarget{AssetID: id, Watched: true})
	}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, listings, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetWatchBatch(ctx, watches); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	pool, err := store.MonitorPool(ctx, now)
	if err != nil || len(pool) != len(watches) || pool[19].Assigned != 3 || pool[20].Assigned != 2 || pool[20].Requested != 3 {
		t.Fatalf("watch overflow: %+v %v", pool, err)
	}
	if err := store.SetMonitorLock(ctx, 1, 2, now); err != nil {
		t.Fatal(err)
	}
	pool, err = store.MonitorPool(ctx, now)
	if err != nil || len(pool) != len(watches) || !pool[0].Locked || pool[0].Assigned != 2 || pool[20].Assigned != 3 {
		t.Fatalf("manual override and promotion: %+v %v", pool, err)
	}
}

func TestMonitorPoolDetailsDistinguishBudgetAndSampleFreshness(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().Truncate(time.Second)
	var listings []market.Listing
	for index := range 21 {
		ticker := fmt.Sprintf("ALT%d", index+1)
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: ticker + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	if err := store.SaveCatalog(ctx, "binance", market.Perpetual, listings, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for index := range listings {
		if err := store.SetMonitorLock(ctx, int64(index+1), 2, now.Add(time.Duration(index-21)*time.Second).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	fresh := market.DerivativeSample{ObservedAt: now.UnixMilli(), FundingObservedAt: now.Add(-4 * time.Minute).UnixMilli(), AvailableAt: now.UnixMilli(), OpenInterest: "123.456", FundingRate: "0.0001", NextFundingAt: now.Add(time.Hour).UnixMilli()}
	if err := store.SaveDerivative(ctx, 1, fresh, 0); err != nil {
		t.Fatal(err)
	}
	future := fresh
	future.ObservedAt, future.AvailableAt, future.FundingObservedAt = now.Add(time.Minute).UnixMilli(), now.Add(time.Minute).UnixMilli(), now.Add(time.Minute).UnixMilli()
	if err := store.SaveDerivative(ctx, 1, future, 0); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerDerivatives(mux, store)
	get := func(path string, code int, result any) {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/"+path, nil))
		if response.Code != code {
			t.Fatalf("%s got %d, expected %d: %s", path, response.Code, code, response.Body)
		}
		if result != nil {
			if err := json.Unmarshal(response.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	type detail struct {
		Data struct {
			Assigned int `json:"assigned"`
			Markets  map[market.Kind]struct {
				InstrumentID        string `json:"instrument_id"`
				State               string `json:"state"`
				OpenInterestQuality string `json:"open_interest_quality"`
				FundingQuality      string `json:"funding_quality"`
			} `json:"markets"`
		} `json:"data"`
	}
	var selected, overflow detail
	get("monitor-pool/1", 200, &selected)
	get("monitor-pool/21", 200, &overflow)
	perpetual := selected.Data.Markets[market.Perpetual]
	if selected.Data.Assigned != 2 || perpetual.State != "selected" || perpetual.InstrumentID != "1" || perpetual.OpenInterestQuality != "OK" || perpetual.FundingQuality != "STALE" || selected.Data.Markets[market.Spot].State != "no_trading_instrument" {
		t.Fatalf("selected market state: %+v", selected)
	}
	if overflow.Data.Assigned != 2 || overflow.Data.Markets[market.Perpetual].State != "collector_capacity" {
		t.Fatalf("market collector cap must be separate from pool level: %+v", overflow)
	}
	var sample struct {
		Data                []market.DerivativeSample `json:"data"`
		Quality             string                    `json:"quality"`
		OpenInterestQuality string                    `json:"open_interest_quality"`
		FundingQuality      string                    `json:"funding_quality"`
		AsOf                int64                     `json:"as_of"`
	}
	get(fmt.Sprintf("derivatives?instrument_id=1&as_of=%d&limit=1", now.UnixMilli()), 200, &sample)
	if sample.AsOf != now.UnixMilli() || len(sample.Data) != 1 || sample.Data[0].OpenInterest != "123.456" || sample.Quality != "STALE" || sample.OpenInterestQuality != "OK" || sample.FundingQuality != "STALE" {
		t.Fatalf("visible derivative sample: %+v", sample)
	}
	get("derivatives?instrument_id=1&limit=121", 400, nil)
	get("monitor-pool/999", 404, nil)
}
