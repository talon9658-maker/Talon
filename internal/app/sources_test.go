package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
)

func TestSourcesCombinesPublicHealthWithoutExposingRawErrors(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now()
	if err := store.SaveNews(ctx, news.Source{Key: "fed", Status: "offline", Error: "fixture-secret", CheckedAt: now.UnixMilli()}, nil); err != nil {
		t.Fatal(err)
	}
	quotes := market.NewQuotes()
	quotes.CatalogStatus(market.Spot, "restricted", "fixture-proxy", now)
	quotes.StreamStatus(market.Perpetual, "paused", "fixture-market-error")
	mux := http.NewServeMux()
	registerSources(mux, store, quotes, false)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/sources", nil))
	var result struct {
		AsOf             int64                              `json:"as_of"`
		IngestionEnabled bool                               `json:"ingestion_enabled"`
		Markets          map[market.Kind]market.SourceState `json:"markets"`
		Feeds            []news.Source                      `json:"feeds"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != 200 || strings.Contains(response.Body.String(), "fixture-") {
		t.Fatalf("invalid source response %d: %s, %v", response.Code, response.Body, err)
	}
	if result.AsOf < now.UnixMilli() || result.IngestionEnabled || result.Markets[market.Spot].Catalog != "restricted" || result.Markets[market.Perpetual].Stream != "paused" || len(result.Feeds) != 5 || result.Feeds[0].Status != "offline" || result.Feeds[4].Key != "fomc_calendar" {
		t.Fatalf("source distinctions lost: %+v", result)
	}
}
