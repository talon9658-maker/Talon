package storage

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"talon/internal/news"
)

func TestNewsHeatUsesVisibleDeduplicatedHistoryAndExcludesOutage(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	end := time.Now().UTC().Truncate(time.Hour).UnixMilli()
	const day = int64(86400000)
	for _, source := range news.Sources() {
		for offset := int64(30); offset >= 0; offset-- {
			at := end - offset*day
			healthy := source.Key != "sec" || offset != 2
			if _, err := store.db.Exec(`INSERT INTO news_coverage VALUES(?,?,?,?)`, source.Key, end-32*day, at, healthy); err != nil {
				t.Fatal(err)
			}
		}
	}
	record := func(source, id, title, url string, published, available int64) {
		t.Helper()
		if err := store.SaveNews(ctx, news.Source{Key: source, Category: "regulation", CheckedAt: available}, []news.Article{{ExternalID: id, Title: title, URL: url, PublishedAt: published}}); err != nil {
			t.Fatal(err)
		}
	}
	const title = "SEC rejects Bitcoin exchange application"
	record("sec", "original", title, "https://example.com/btc", end-30, end-20)
	record("un", "syndicated", title, "https://example.com/btc", end-30, end-10)
	record("sec", "original", "SEC corrects prior application report", "https://example.com/btc", end-30, end+1)
	record("sec", "ethereum", "Ethereum ETF is approved", "https://example.com/eth", end-25, end-20)
	if err := store.SaveManualArticle(ctx, "regulation", news.Article{ExternalID: "extra", Title: "Bitcoin approval story", URL: "https://example.com/manual", PublishedAt: end - 10}, end-5); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNews(ctx, news.Source{Key: "fed", Status: "ready", CheckedAt: end + 1}, nil); err != nil {
		t.Fatal(err)
	}
	result, err := store.NewsHeat(ctx, "BTC", end)
	if err != nil || result.Status != "ready" || result.Current.Total == nil || *result.Current.Total != 80 || result.Current.Events != 1 || result.BaselineSamples != 29 || result.Percentile == nil || *result.Percentile != 100 {
		t.Fatalf("heat: %+v current=%+v, %v", result, result.Current, err)
	}
	if result.Baseline[1].Status != "coverage_insufficient" || result.Baseline[1].Total != nil || result.Baseline[0].Total == nil || *result.Baseline[0].Total != 0 {
		t.Fatalf("absence and outage must differ: %+v", result.Baseline[:2])
	}
	if _, err := store.db.Exec(`DELETE FROM news_coverage WHERE sampled_at<?`, end-25*day); err != nil {
		t.Fatal(err)
	}
	warmup, err := store.NewsHeat(ctx, "BTC", end)
	if err != nil || warmup.Status != "warmup" || warmup.Current.Total == nil || warmup.Percentile != nil {
		t.Fatalf("warm-up must withhold only the percentile: %+v, %v", warmup, err)
	}
	record("sec", "no-time", "Bitcoin guidance update", "https://example.com/undated", 0, end-55)
	undated, err := store.NewsHeat(ctx, "BTC", end)
	if err != nil || undated.Status != "publication_unknown" || undated.Current.Total != nil || undated.Percentile != nil {
		t.Fatalf("undated matched article must preclude a total: %+v, %v", undated, err)
	}
	articles := make([]news.Article, 301)
	for index := range articles {
		key := strconv.Itoa(index)
		articles[index] = news.Article{ExternalID: key, Title: "Unrelated archive " + key, URL: "https://example.com/archive/" + key, PublishedAt: end - 1000}
	}
	if err := store.SaveNews(ctx, news.Source{Key: "un", Category: "world", CheckedAt: end - 3}, articles); err != nil {
		t.Fatal(err)
	}
	limited, err := store.NewsHeat(ctx, "BTC", end)
	if err != nil || limited.Status != "scan_limit" || limited.Current.Total != nil || len(limited.Baseline) != 0 {
		t.Fatalf("bounded scan must not produce a total: %+v, %v", limited, err)
	}
}

func TestNewsCoverageRetainsEnoughDaysForHeatAndNothingOlder(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	end := time.Now().UnixMilli()
	source := news.Sources()[0]
	for _, daysAgo := range []int64{34, 32, 0} {
		source.Status, source.CheckedAt = "ready", end-daysAgo*newsHeatDay
		if err := store.SaveNews(ctx, source, nil); err != nil {
			t.Fatal(err)
		}
	}
	var samples, earliest int64
	if err := store.db.QueryRow(`SELECT count(*),MIN(sampled_at) FROM news_coverage WHERE source=?`, source.Key).Scan(&samples, &earliest); err != nil || samples != 2 || earliest != end-32*newsHeatDay {
		t.Fatalf("rolling coverage retention: count=%d earliest=%d error=%v", samples, earliest, err)
	}
}
