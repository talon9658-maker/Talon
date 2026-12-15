package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talon/internal/news"
	"talon/internal/storage"
)

func TestNewsCorroborationEndpointKeepsConflictingFactsOutOfDirection(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	start := time.Now().Add(-time.Minute).UnixMilli()
	for _, source := range news.Sources() {
		for stamp := start - (24*time.Hour + 5*time.Minute).Milliseconds(); stamp <= start; stamp += (5 * time.Minute).Milliseconds() {
			source.Status, source.CheckedAt = "ready", stamp
			if err := store.SaveNews(ctx, source, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	primary := news.Article{ExternalID: "sec-release", Title: "SEC rejects Bitcoin application", URL: "https://www.sec.gov/news/primary", PublishedAt: start - 1}
	compared := news.Article{ExternalID: "related", Title: "Federal Reserve reports custody permit is still pending", URL: "https://www.federalreserve.gov/news/notice", PublishedAt: start - 1}
	if err := store.SaveNews(ctx, news.Source{Key: "sec", Category: "regulation", CheckedAt: start + 1}, []news.Article{primary}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNews(ctx, news.Source{Key: "fed", Category: "macro", CheckedAt: start + 2}, []news.Article{compared}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReviewNewsDirection(ctx, 1, 1, 0, "negative", "原稿记录拒绝", start+3); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerNews(mux, store)
	post := func(query, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/news-events/1/corroboration"+query, strings.NewReader(body)))
		if response.Code != want {
			t.Fatalf("expected HTTP %d, got %d: %s", want, response.Code, response.Body)
		}
		return response
	}
	const conflict = `{"revision_id":"1","compared_revision_id":"2","review_id":"","verdict":"conflict","note":"两份原站公告对资产许可状态的陈述不一致"}`
	post("?as_of=1", conflict, 400)
	post("", `{"revision_id":"1","compared_revision_id":"1","verdict":"independent","note":"同稿"}`, 422)
	response := post("", conflict, 201)
	post("", conflict, 409)
	var created struct {
		Data storage.NewsCorroborationReview
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil || created.Data.Bonus != 0 || created.Data.Verdict != "conflict" {
		t.Fatalf("unexpected conflict evidence: %+v %v", created, err)
	}
	before, err := store.DirectionalNews(ctx, created.Data.ReviewedAt-1)
	if err != nil || len(before.ForAsset("BTC").MajorNegativeIDs) != 1 {
		t.Fatalf("later conflict changed old signal input: %+v %v", before.ForAsset("BTC"), err)
	}
	after, err := store.DirectionalNews(ctx, created.Data.ReviewedAt)
	if result := after.ForAsset("BTC"); err != nil || result.State != "unreviewed" || result.Negative != nil || len(result.MajorNegativeIDs) != 0 {
		t.Fatalf("conflicting facts treated as known direction: %+v %v", result, err)
	}
}
