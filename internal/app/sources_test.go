package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talon/internal/ingest"
	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
)

func TestMarketSourceSwitchPersistsAndCancelsOnlyItsMarket(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	settings, err := store.MarketIngestionSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	control := ingest.NewMarketControl(true, settings)
	spot, stopSpot, _ := control.Session(ctx, market.Spot)
	defer stopSpot()
	perpetual, stopPerpetual, _ := control.Session(ctx, market.Perpetual)
	defer stopPerpetual()
	mux := http.NewServeMux()
	registerSources(mux, store, market.NewQuotes(), true, control)
	set := func(body string) {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPut, "/api/v1/sources/markets/USDT_PERP", strings.NewReader(body)))
		if recorder.Code != 200 {
			t.Fatalf("switch returned %d: %s", recorder.Code, recorder.Body)
		}
	}
	set(`{"enabled":false}`)
	select {
	case <-perpetual.Done():
	case <-time.After(time.Second):
		t.Fatal("perpetual collector still running")
	}
	if spot.Err() != nil || !control.Enabled(market.Spot) || control.Enabled(market.Perpetual) {
		t.Fatal("markets did not pause independently")
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/sources", nil))
	var result struct {
		Markets map[market.Kind]marketSourceHealth
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if disabled := result.Markets[market.Perpetual]; disabled.Enabled || disabled.Stream != "paused" {
		t.Fatalf("paused state not reported: %+v", disabled)
	}
	settings, err = store.MarketIngestionSettings(ctx)
	if err != nil || !settings[market.Spot] || settings[market.Perpetual] {
		t.Fatalf("settings not persisted: %+v %v", settings, err)
	}
	set(`{"enabled":true}`)
	resumed, stopResumed, enabled := control.Session(ctx, market.Perpetual)
	defer stopResumed()
	if !enabled || resumed.Err() != nil || perpetual.Err() == nil {
		t.Fatal("perpetual did not start a new session")
	}
}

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
	if result.AsOf < now.UnixMilli() || result.IngestionEnabled || result.Markets[market.Spot].Catalog != "restricted" || result.Markets[market.Perpetual].Stream != "paused" || len(result.Feeds) != 6 || result.Feeds[0].Status != "offline" || result.Feeds[4].Key != "binance" || result.Feeds[5].Key != "fomc_calendar" {
		t.Fatalf("source distinctions lost: %+v", result)
	}
}

func TestNewsSourcesDoNotExposeRawCollectionErrors(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.SaveNews(ctx, news.Source{Key: "fed", Status: "unavailable", Error: "fixture-secret", CheckedAt: time.Now().UnixMilli()}, nil); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerNews(mux, store)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/news-sources", nil))
	var result struct {
		Data []news.Source `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusOK || strings.Contains(response.Body.String(), "fixture-secret") {
		t.Fatalf("news sources response %d: %s, %v", response.Code, response.Body, err)
	}
	if len(result.Data) != 6 || result.Data[0].Status != "unavailable" || result.Data[0].Error != "" || result.Data[0].CheckedAt == 0 || result.Data[4].Key != "binance" {
		t.Fatalf("news source health was lost or leaked: %+v", result.Data)
	}
}
