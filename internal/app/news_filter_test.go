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
	"talon/internal/news"
	"talon/internal/storage"
)

func TestNewsEventFiltersUseVisibleCorrectionAndPublicationTime(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().UTC().Truncate(time.Minute)
	first, corrected := now.Add(-10*time.Minute).UnixMilli(), now.Add(-5*time.Minute).UnixMilli()
	published := first - 60000
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	source := news.Source{Key: "sec", Category: "regulation", CheckedAt: first}
	article := news.Article{ExternalID: "fixture", Title: "Bitcoin announcement", URL: "https://www.sec.gov/fixture", PublishedAt: published}
	dateOnly := news.Article{ExternalID: "undated", Title: "BTCUSDT unknown publication", URL: "https://www.sec.gov/undated"}
	if err := store.SaveNews(ctx, source, []news.Article{article, dateOnly}); err != nil {
		t.Fatal(err)
	}
	source.CheckedAt, article.Title = corrected, "Ethereum announcement correction"
	if err := store.SaveNews(ctx, source, []news.Article{article}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerNews(mux, store)
	get := func(query string, status int) []storage.NewsEvent {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/news-events?"+query, nil))
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", query, response.Code, status, response.Body)
		}
		var result struct{ Data []storage.NewsEvent }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	window := fmt.Sprintf("asset_id=1&category=regulation&from=%d&to=%d", published, published+1)
	if rows := get(fmt.Sprintf("%s&as_of=%d", window, first), 200); len(rows) != 1 || rows[0].Articles[0].Title != "Bitcoin announcement" {
		t.Fatalf("earlier visible asset match lost: %+v", rows)
	}
	if rows := get(fmt.Sprintf("%s&as_of=%d", window, corrected), 200); len(rows) != 0 {
		t.Fatalf("old title or undated item entered the filtered window: %+v", rows)
	}
	if rows := get("asset_id=1", 200); len(rows) != 1 || rows[0].Articles[0].PublishedAt != 0 {
		t.Fatalf("asset-only lookup incorrectly discarded undated news: %+v", rows)
	}
	get("asset_id=999", 404)
	get("from=100&to=100", 400)
}
