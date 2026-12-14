package storage

import (
	"context"
	"path/filepath"
	"talon/internal/news"
	"testing"
	"time"
)

func TestNewsContextUsesPublicationAndAvailability(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().UnixMilli()
	const minute = 60000
	add := func(id, title string, published, available int64) {
		t.Helper()
		if err := store.SaveNews(ctx, news.Source{Key: "fed", Category: "macro", CheckedAt: available}, []news.Article{{ExternalID: id, Title: title, URL: "https://example.com/" + id, PublishedAt: published}}); err != nil {
			t.Fatal(err)
		}
	}
	add("market", "FOMC statement", now-100*minute, now-99*minute)
	add("asset", "Bitcoin approval", now-4*minute, now-3*minute)
	add("late", "Bitcoin update", now-2*minute, now+minute)
	add("unrelated", "One institution released a statement", now-minute, now)
	windows, err := store.newsWindows(ctx, "BTC", now)
	if err != nil || len(windows) != 3 || len(windows[0].Articles) != 1 || windows[0].Articles[0].Match != "asset" || len(windows[1].Articles) != 2 || windows[1].Articles[1].Match != "market" {
		t.Fatalf("windows: %+v %v", windows, err)
	}
	windows, err = store.newsWindows(ctx, "ONE", now)
	if err != nil || windows[0].State != "coverage_insufficient" || len(windows[0].Articles) != 0 {
		t.Fatalf("ambiguous ticker or coverage: %+v %v", windows, err)
	}
	alerts, err := store.NewsAlerts(ctx)
	if err != nil || len(alerts) != 2 {
		t.Fatalf("news alerts: %+v %v", alerts, err)
	}
}

func TestNewsCoverageDistinguishesOutageAndHealthyEmptyWindow(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	end := time.Now().Truncate(time.Minute).UnixMilli()
	for _, source := range news.Sources() {
		for offset := 24; offset >= 0; offset-- {
			source.Status = "ready"
			source.CheckedAt = end - int64(offset)*300000
			if err := store.SaveNews(ctx, source, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	windows, err := store.newsWindows(ctx, "BTC", end)
	if err != nil || windows[1].State != "no_match_in_tracked_sources" || windows[2].State != "coverage_insufficient" {
		t.Fatalf("coverage windows %+v %v", windows, err)
	}
	failure := news.Sources()[0]
	failure.Status, failure.CheckedAt = "unavailable", end+1
	if err := store.SaveNews(ctx, failure, nil); err != nil {
		t.Fatal(err)
	}
	current, err := store.newsWindows(ctx, "BTC", end+2)
	if err != nil || current[1].State != "coverage_insufficient" {
		t.Fatalf("failed source %+v %v", current, err)
	}
	article := news.Article{ExternalID: "late", Title: "Bitcoin release", URL: "https://example.com/a", PublishedAt: end - 30000}
	failure.Status, failure.CheckedAt = "ready", end+3
	if err := store.SaveNews(ctx, failure, []news.Article{article}); err != nil {
		t.Fatal(err)
	}
	current, err = store.newsWindows(ctx, "BTC", end)
	if err != nil || current[1].State != "no_match_in_tracked_sources" || len(current[1].Articles) != 0 {
		t.Fatalf("late source changed saved historical view %+v %v", current, err)
	}
}
