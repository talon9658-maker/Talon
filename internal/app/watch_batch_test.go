package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestWatchBatchIsAtomicWithAssetRevisionsAcrossMarkets(t *testing.T) {
	config := Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()}
	server, stop := startForTest(t, config)
	ctx := context.Background()
	now := time.Now()
	btc := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	eth := market.Listing{AssetKey: "binance:ETH", Ticker: "ETH", Symbol: "ETHUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := server.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{btc, eth}, now); err != nil {
		t.Fatal(err)
	}
	if err := server.store.SaveCatalog(ctx, "binance", market.Perpetual, []market.Listing{btc}, now); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	cookie, token := openTestSession(t, server)
	send := func(payload string, expected int) []storage.WatchResult {
		t.Helper()
		request, err := http.NewRequest(http.MethodPut, "http://"+server.Addr()+"/api/v1/watch-batch", strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		request.AddCookie(cookie)
		request.Header.Set(csrfHeader, token)
		resp, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result struct{ Data []storage.WatchResult }
		if err := json.NewDecoder(resp.Body).Decode(&result); resp.StatusCode != expected || err != nil {
			t.Fatalf("status=%d expected=%d result=%+v error=%v", resp.StatusCode, expected, result, err)
		}
		return result.Data
	}
	for _, test := range []struct {
		json string
		code int
	}{
		{`{"watched":true,"items":[{"asset_id":"1","revision":0},{"asset_id":"2","revision":1}]}`, 409},
		{`{"watched":true,"items":[{"asset_id":"1","revision":0},{"asset_id":"999","revision":0}]}`, 404},
		{`{"watched":true,"items":[{"asset_id":"1","revision":0},{"asset_id":"01","revision":0}]}`, 400},
		{`{"watched":true,"items":[{"asset_id":"1"}]}`, 400},
	} {
		if results := send(test.json, test.code); len(results) != 0 {
			t.Fatalf("invalid transaction exposed partial results: %+v", results)
		}
		instruments, err := server.store.Instruments(ctx, "", 0, 10)
		if err != nil || len(instruments) != 3 || instruments[0].Watched || instruments[0].WatchRevision != 0 {
			t.Fatalf("failed batch changed catalog: %+v %v", instruments, err)
		}
	}
	results := send(`{"watched":true,"items":[{"asset_id":"1","revision":0},{"asset_id":"2","revision":0}]}`, 200)
	if len(results) != 2 || !results[0].Watched || results[0].Revision != 1 || !results[1].Watched {
		t.Fatalf("successful batch did not update both assets: %+v", results)
	}
	results = send(`{"watched":false,"items":[{"asset_id":"2","revision":1}]}`, 200)
	if len(results) != 1 || results[0].Watched || results[0].Revision != 2 {
		t.Fatalf("batch unwatch: %+v", results)
	}
	send(`{"items":[{"asset_id":"1","revision":1,"watched":false},{"asset_id":"2","revision":0,"watched":true}]}`, 409)
	results = send(`{"items":[{"asset_id":"1","revision":1,"watched":false},{"asset_id":"2","revision":2,"watched":true}]}`, 200)
	if len(results) != 2 || results[0].Watched || !results[1].Watched {
		t.Fatalf("mixed batch: %+v", results)
	}
	stop()
	reopened, _ := startForTest(t, config)
	instruments, err := reopened.store.Instruments(ctx, "", 0, 10)
	if err != nil || len(instruments) != 3 || instruments[0].Watched || !instruments[1].Watched || instruments[2].Watched || instruments[2].WatchRevision != 2 {
		t.Fatalf("restart or market sharing had wrong state: %+v %v", instruments, err)
	}
}
