package storage

import (
	"context"
	"path/filepath"
	"talon/internal/news"
	"testing"
	"time"
)

func TestNewsDeduplicatesAndRespectsAvailableTime(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	stamp := time.Now().Add(-time.Hour).UnixMilli()
	article := news.Article{ExternalID: "a", Title: "Policy decisions announced", URL: "https://example.com/test", PublishedAt: stamp - 60000}
	save := func(key string, at int64, article news.Article) {
		t.Helper()
		if err := store.SaveNews(ctx, news.Source{Key: key, Category: "macro", Status: "ready", CheckedAt: at, SuccessAt: at}, []news.Article{article}); err != nil {
			t.Fatal(err)
		}
	}
	save("fed", stamp, article)
	save("fed", stamp+1, article)
	copy := article
	copy.ExternalID, copy.Title, copy.URL = "b", "Policy decisions announced!", "https://other.example/test"
	save("sec", stamp+2, copy)
	article.Title = "Corrected policy decision"
	save("fed", stamp+3, article)
	for offset, expected := range []int{1, 1, 2, 3} {
		events, err := store.NewsEvents(ctx, "macro", stamp+int64(offset), 20)
		if err != nil || len(events) != 1 || len(events[0].Articles) != expected || events[0].FirstAvailableAt != stamp {
			t.Fatalf("snapshot %d: %+v %v", offset, events, err)
		}
	}
}
