package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"talon/internal/market"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestStrategyPreviewUsesAsOfBarsAndMissingCoverage(t *testing.T) {
	instance, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	ctx := context.Background()
	step := int64(time.Hour / time.Millisecond)
	end := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour).UnixMilli()
	ticker := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := instance.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{ticker}, time.Now()); err != nil {
		t.Fatal(err)
	}
	initial := market.Bar{OpenAt: end - step, AvailableAt: end + 100, Closed: true, Open: "10", High: "11", Low: "10", Close: "10", BaseVolume: "10", QuoteVolume: "100"}
	revised := initial
	revised.AvailableAt, revised.QuoteVolume = end+300, "120"
	if err := instance.store.SaveBars(ctx, 1, step, []market.Bar{initial, revised}); err != nil {
		t.Fatal(err)
	}
	filter := strategy.Node{Indicator: "quote_volume", Market: "spot", Window: "1h", Unit: "USDT", Compare: "gte", Value: "120"}
	tree := strategy.Tree{Schema: 1, Scope: "static", Clock: "close:1h", Mode: "observation", ConfirmWindows: 1, InstrumentIDs: []string{"1"}, Root: filter}
	invoke := func(asOf int64, want strategy.Truth) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"tree": tree, "as_of": asOf})
		client := http.Client{Timeout: 2 * time.Second}
		response, err := client.Post("http://"+instance.Addr()+"/api/v1/strategies/preview", "application/json", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var result struct {
			Data []previewRow `json:"data"`
		}
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil || response.StatusCode != 200 || len(result.Data) != 1 || result.Data[0].Evidence.Truth != want {
			t.Fatalf("preview HTTP %d at %d: %+v, %v", response.StatusCode, asOf, result, err)
		}
	}
	invoke(end+10, strategy.Unknown)
	invoke(end+200, strategy.False)
	invoke(end+400, strategy.True)
	tree.Root = strategy.Node{Op: "AND", Children: []strategy.Node{filter, {Indicator: "confirmed_negative_news", Market: "asset", Window: "24h", Unit: "count", Compare: "eq", Value: "0"}}}
	invoke(end+400, strategy.Unknown)
}
