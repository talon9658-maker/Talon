package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
)

type barTestTransport func(*http.Request) (*http.Response, error)

func (transport barTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestBarBackfillRestrictionIsIsolatedByMarket(t *testing.T) {
	server, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	now := time.Now()
	start := now.Truncate(time.Minute).Add(-time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := server.store.SaveCatalog(t.Context(), "binance", kind, []market.Listing{listing}, now); err != nil {
			t.Fatal(err)
		}
	}
	var spotCalls, perpetualCalls int
	client := &http.Client{Transport: barTestTransport(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Hostname() {
		case "fapi.binance.com":
			perpetualCalls++
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("restricted"))}, nil
		case "data-api.binance.vision":
			spotCalls++
			body := fmt.Sprintf(`[[%d,"10","12","9","11","2",%d,"22"]]`, start, start+59999)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		default:
			return nil, fmt.Errorf("unexpected upstream %s", request.URL.Host)
		}
	})}
	mux := http.NewServeMux()
	registerBars(mux, server.store, true, client)
	for _, test := range []struct {
		instrument, status int
		code               string
	}{{2, 503, "bar_source_failed"}, {2, 429, "backfill_deferred"}, {1, 200, `"close":"11"`}} {
		response := httptest.NewRecorder()
		path := fmt.Sprintf("/api/v1/bars/backfill?instrument_id=%d&interval=1m&from=%d&to=%d", test.instrument, start, start+60000)
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, nil))
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.code) {
			t.Fatalf("instrument %d got %d %s", test.instrument, response.Code, response.Body.String())
		}
	}
	if spotCalls != 1 || perpetualCalls != 1 {
		t.Fatalf("unexpected source request counts: spot=%d perpetual=%d", spotCalls, perpetualCalls)
	}
}

func TestBarsAndFeaturesExposeCoverage(t *testing.T) {
	server, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	ctx := context.Background()
	now := time.Now()
	const step = 60000
	start := now.Truncate(time.Minute).Add(-2 * time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := server.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	closed := market.Bar{OpenAt: start, Open: "10", High: "12", Low: "9", Close: "11", BaseVolume: "2", QuoteVolume: "22", Closed: true, AvailableAt: start + step}
	preview := closed
	preview.OpenAt, preview.AvailableAt, preview.Closed = start+2*step, now.UnixMilli(), false
	if err := server.store.SaveBars(ctx, 1, step, []market.Bar{closed, preview}); err != nil {
		t.Fatal(err)
	}
	query := fmt.Sprintf("?instrument_id=1&interval=1m&from=%d&to=%d", start, start+3*step)
	client := &http.Client{Timeout: 2 * time.Second}
	for path, expected := range map[string]int{"bars": 2, "features": 1} {
		response, err := client.Get("http://" + server.Addr() + "/api/v1/" + path + query)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Data []json.RawMessage `json:"data"`
			Gaps []market.Gap      `json:"gaps"`
		}
		err = json.NewDecoder(response.Body).Decode(&result)
		response.Body.Close()
		if err != nil || response.StatusCode != 200 || len(result.Data) != expected || len(result.Gaps) != 1 || result.Gaps[0] != (market.Gap{From: start + step, To: start + 2*step}) {
			t.Fatalf("%s response %d: %+v, %v", path, response.StatusCode, result, err)
		}
	}
}

func TestFeatureQueryUsesClosedWarmupAndRanksEveryRequestedBar(t *testing.T) {
	server, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	ctx := t.Context()
	const step = 4 * int64(time.Hour/time.Millisecond)
	const buckets = 180
	from := time.Now().Truncate(4 * time.Hour).Add(-12 * time.Hour).UnixMilli()
	known := from + 2*step
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := server.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(from-buckets*step)); err != nil {
		t.Fatal(err)
	}
	bar := market.Bar{Open: "10", High: "10", Low: "10", Close: "10", BaseVolume: "2", QuoteVolume: "9007199254740992.01", Closed: true}
	rows := make([]market.Bar, 0, buckets+2)
	for offset := -buckets; offset < 2; offset++ {
		bar.OpenAt = from + int64(offset)*step
		bar.AvailableAt = bar.OpenAt + step
		if offset == 0 {
			bar.QuoteVolume = "9007199254740992.02"
		} else if offset == 1 {
			bar.QuoteVolume = "9007199254740992.00"
		}
		rows = append(rows, bar)
	}
	if err := server.store.SaveBars(ctx, 1, step, rows); err != nil {
		t.Fatal(err)
	}
	revision := rows[buckets-1]
	revision.Close, revision.High, revision.AvailableAt = "30", "30", known+step
	if err := server.store.SaveBars(ctx, 1, step, []market.Bar{revision}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerBars(mux, server.store, false, nil)
	get := func(first, visible int64) []market.Feature {
		t.Helper()
		path := fmt.Sprintf("/api/v1/features?instrument_id=1&interval=4h&from=%d&to=%d&as_of=%d", first, from+2*step, visible)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		var result struct {
			Data       []market.Feature `json:"data"`
			WarmupFrom int64            `json:"warmup_from"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != 200 || result.WarmupFrom >= first {
			t.Fatalf("response %d: %+v %v", response.Code, result, err)
		}
		return result.Data
	}
	visible := get(from, known)
	if len(visible) != 2 || visible[0].MA5 == nil || *visible[0].MA5 != 10 || visible[0].MA20 == nil || *visible[0].MA20 != 10 || visible[0].MA60 == nil || *visible[0].MA60 != 10 || visible[0].MACD == nil || visible[0].VolumePercentile == nil || *visible[0].VolumePercentile != 1 || visible[1].VolumePercentile == nil || *visible[1].VolumePercentile != 0 {
		t.Fatalf("missing warmup or wrong exact rank: %+v", visible)
	}
	rebuilt := get(from-35*step, known+step)
	recent := get(from, known+step)
	if len(rebuilt) != 37 || len(recent) != 2 || recent[0].MA20 == nil || *recent[0].MA20 != 11 || rebuilt[35].MA20 == nil || *recent[0].MA20 != *rebuilt[35].MA20 || recent[0].EMA20 == nil || rebuilt[35].EMA20 == nil || *recent[0].EMA20 != *rebuilt[35].EMA20 {
		t.Fatalf("revised warmup diverged from full replay: recent=%+v full=%+v", recent, rebuilt)
	}
	path := fmt.Sprintf("/api/v1/features?instrument_id=1&interval=4h&from=%d&to=%d&as_of=%d", from, from+2*step, known)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"&ids=I03,I10", nil))
	var selected struct{ Data []map[string]json.RawMessage }
	if err := json.Unmarshal(response.Body.Bytes(), &selected); err != nil || response.Code != 200 || len(selected.Data) != 2 || len(selected.Data[0]) != 5 || string(selected.Data[0]["ma60"]) != "10" || string(selected.Data[0]["volume_percentile"]) != "1" {
		t.Fatalf("unexpected feature projection: %d %+v %v", response.Code, selected, err)
	}
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+"&ids=I99", nil))
	if response.Code != 400 {
		t.Fatalf("unknown feature returned %d", response.Code)
	}
}
