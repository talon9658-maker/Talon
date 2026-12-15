package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestNewsDirectionReviewAndStrategyTimeBoundary(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	mux := http.NewServeMux()
	registerNews(mux, store)
	day := (24 * time.Hour).Milliseconds()
	stamp := time.Now().UnixMilli() - 10000
	for _, source := range news.Sources() {
		for at := stamp - day - 60000; at <= stamp; at += (5 * time.Minute).Milliseconds() {
			source.CheckedAt, source.SuccessAt, source.Status = at, at, "ready"
			if err := store.SaveNews(ctx, source, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(stamp)); err != nil {
		t.Fatal(err)
	}
	assertCount := func(asOf int64, want string) {
		t.Helper()
		node := strategy.Node{Indicator: "confirmed_negative_news", Market: "asset", Window: "24h", Unit: "count", Compare: "eq", Value: "0"}
		if result := strategyObservation(ctx, store, storage.ContractPair{AssetID: 1, Spot: 1}, node, asOf, asOf); result.Value != want {
			t.Fatalf("expected count %q at %d, got %+v", want, asOf, result)
		}
	}
	assertCount(stamp-2, "0")
	article := news.Article{ExternalID: "case", Title: "SEC rejects Bitcoin ETF", URL: "https://www.sec.gov/test", PublishedAt: stamp - 1}
	source := news.Source{Key: "sec", Category: "regulation", CheckedAt: stamp}
	if err := store.SaveNews(ctx, source, []news.Article{article}); err != nil {
		t.Fatal(err)
	}
	assertCount(stamp, "")
	post := func(payload string, status int) {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/news-events/1/direction-review", bytes.NewBufferString(payload)))
		if recorder.Code != status {
			t.Fatalf("review HTTP %d instead of %d: %s", recorder.Code, status, recorder.Body)
		}
	}
	post(`{"revision_id":"1","review_id":"","direction":"negative","note":"原文确认拒绝，采用本地分析判断"}`, 201)
	post(`{"revision_id":"1","review_id":"","direction":"positive","note":"另一个标签页提交"}`, 409)
	eventAt := func(at int64) struct {
		Revision string `json:"revision_id"`
		Review   *struct {
			ID         string `json:"id"`
			Direction  string `json:"direction"`
			ReviewedAt int64  `json:"reviewed_at"`
		} `json:"direction_review"`
	} {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/news-events/1?as_of="+strconv.FormatInt(at, 10), nil))
		var result struct {
			Data json.RawMessage `json:"data"`
		}
		var event struct {
			Revision string `json:"revision_id"`
			Review   *struct {
				ID         string `json:"id"`
				Direction  string `json:"direction"`
				ReviewedAt int64  `json:"reviewed_at"`
			} `json:"direction_review"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); recorder.Code != 200 || err != nil {
			t.Fatalf("news event HTTP %d: %s", recorder.Code, recorder.Body)
		}
		if err := json.Unmarshal(result.Data, &event); err != nil {
			t.Fatal(err)
		}
		return event
	}
	event := eventAt(time.Now().UnixMilli())
	if event.Revision != "1" || event.Review == nil || event.Review.Direction != "negative" {
		t.Fatalf("review not exposed: %+v", event)
	}
	assertCount(event.Review.ReviewedAt-1, "")
	assertCount(event.Review.ReviewedAt, "1")
	if err := store.SetMonitorLock(ctx, 1, 3, stamp); err != nil {
		t.Fatal(err)
	}
	radar, err := computeRadar(ctx, store, market.NewDepthCache(), time.UnixMilli(event.Review.ReviewedAt))
	if err != nil || len(radar.Rows) != 1 || radar.Rows[0].NewsImpactState != "ready" {
		t.Fatalf("review not loaded into radar: %+v, %v", radar, err)
	}
	negative := radar.Rows[0].Risk.Factors[3].Score
	if negative == nil || *negative != 80 || radar.Rows[0].Risk.Value != nil {
		t.Fatalf("review must not bypass missing radar factors: %+v", radar.Rows[0].Risk)
	}
	source.CheckedAt = event.Review.ReviewedAt + 1
	article.Title = "SEC withdraws prior notice"
	if err := store.SaveNews(ctx, source, []news.Article{article}); err != nil {
		t.Fatal(err)
	}
	assertCount(source.CheckedAt, "")
	assertCount(event.Review.ReviewedAt, "1")
	post(`{"revision_id":"1","review_id":"`+event.Review.ID+`","direction":"neutral","note":"旧版本不得继续核验"}`, 409)
	if time.Now().UnixMilli() < source.CheckedAt {
		time.Sleep(time.Millisecond)
	}
	post(`{"revision_id":"2","review_id":"","direction":"neutral","note":"原公告已经撤销"}`, 201)
	current := eventAt(time.Now().UnixMilli())
	if current.Review == nil || current.Review.Direction != "neutral" {
		t.Fatalf("new revision review: %+v", current)
	}
	assertCount(current.Review.ReviewedAt, "0")
	disconnected := news.Sources()[0]
	disconnected.Status, disconnected.CheckedAt = "unavailable", current.Review.ReviewedAt+1
	if err := store.SaveNews(ctx, disconnected, nil); err != nil {
		t.Fatal(err)
	}
	assertCount(disconnected.CheckedAt, "")
}
