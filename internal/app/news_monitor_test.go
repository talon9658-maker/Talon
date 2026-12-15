package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
)

func TestNewsAlertAndMonitorIntentAreVisibleWithoutSavingAStrategy(t *testing.T) {
	server, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	ctx := context.Background()
	now := time.Now()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := server.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	source := news.Source{Key: "sec", Category: "regulation", CheckedAt: now.UnixMilli(), Status: "ready"}
	article := news.Article{ExternalID: "approval", Title: "Bitcoin ETF approval", URL: "https://example.com/policy", PublishedAt: now.Add(-time.Minute).UnixMilli()}
	if err := server.store.SaveNews(ctx, source, []news.Article{article}); err != nil {
		t.Fatal(err)
	}
	get := func(endpoint string, payload any) {
		t.Helper()
		client := &http.Client{Timeout: 3 * time.Second}
		response, err := client.Get("http://" + server.Addr() + "/api/v1/" + endpoint)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if err := json.NewDecoder(response.Body).Decode(payload); err != nil || response.StatusCode != 200 {
			t.Fatalf("%s: %d %v", endpoint, response.StatusCode, err)
		}
	}
	var alerts struct{ Data []storage.NewsAlert }
	get("news-alerts", &alerts)
	if len(alerts.Data) != 1 || alerts.Data[0].Title != article.Title || alerts.Data[0].Rule != "S022" || alerts.Data[0].MonitorCount != 1 {
		t.Fatalf("unexpected alerts %+v", alerts)
	}
	var pool struct{ Data []market.MonitorAllocation }
	get("monitor-pool", &pool)
	if len(pool.Data) != 1 || pool.Data[0].Ticker != "BTC" || pool.Data[0].Assigned != 3 || !slices.Contains(pool.Data[0].Sources, "news") {
		t.Fatalf("temporary news monitoring not visible: %+v", pool)
	}
	var signals struct{ Data []storage.StrategySignal }
	get("strategy-signals", &signals)
	if len(signals.Data) != 0 {
		t.Fatalf("news must not activate a user strategy or synthesize a price signal: %+v", signals)
	}
}
