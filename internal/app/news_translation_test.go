package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"talon/internal/news"
	"talon/internal/storage"
	"testing"
	"time"
)

func TestNewsTranslationValidatesConfigurationAndArticleRevision(t *testing.T) {
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "translation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().Add(-time.Minute).UnixMilli()
	if err := store.SaveNews(t.Context(), news.Source{Key: "fed", Category: "macro", CheckedAt: now}, []news.Article{{ExternalID: "a", Title: "Policy announcement", URL: "https://www.federalreserve.gov/test", PublishedAt: now - 1}}); err != nil {
		t.Fatal(err)
	}
	events, err := store.NewsEvents(t.Context(), "", time.Now().UnixMilli(), 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("fixture events: %+v %v", events, err)
	}
	t.Setenv("TALON_NEWS_API_KEY", "")
	mux := http.NewServeMux()
	registerNewsTranslation(mux, store)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("POST", "/api/v1/news-events/1/translation", strings.NewReader("{}")))
	if response.Code != 503 || !strings.Contains(response.Body.String(), "translation_not_configured") {
		t.Fatalf("configuration response: %d %s", response.Code, response.Body)
	}
	t.Setenv("TALON_NEWS_API_KEY", "test-secret")
	t.Setenv("TALON_NEWS_BASE_URL", "https://models.example/v1")
	t.Setenv("TALON_NEWS_PROXY_URL", "")
	mux = http.NewServeMux()
	registerNewsTranslation(mux, store)
	for _, item := range []struct {
		id, body string
		status   int
		code     string
	}{
		{"bad", `{"revision_id":"1"}`, 400, "invalid_event"},
		{events[0].ID, "{}", 400, "invalid_translation"},
		{events[0].ID, `{"revision_id":"1","url":"https://evil.example"}`, 400, "invalid_translation"},
		{events[0].ID, `{"revision_id":"1"}{}`, 400, "invalid_translation"},
		{events[0].ID, `{"revision_id":"not-in-this-event"}`, 404, "article_not_found"},
		{"99999999", `{"revision_id":"1"}`, 404, "news_not_found"},
	} {
		t.Run(fmt.Sprint(item.status, item.code, item.body), func(t *testing.T) {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest("POST", "/api/v1/news-events/"+item.id+"/translation", strings.NewReader(item.body)))
			if response.Code != item.status || !strings.Contains(response.Body.String(), item.code) || strings.Contains(response.Body.String(), "test-secret") {
				t.Fatalf("response: %d %s", response.Code, response.Body)
			}
		})
	}
}
