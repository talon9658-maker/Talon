package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"talon/internal/market"
)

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
