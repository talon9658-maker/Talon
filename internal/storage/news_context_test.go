package storage

import (
	"context"
	"path/filepath"
	"talon/internal/market"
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

func TestNewsAnomaliesUsesOnlyRevisionKnownAtTrigger(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const minute = int64(time.Minute / time.Millisecond)
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	listings := []market.Listing{
		{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"},
		{AssetKey: "binance:ETH", Ticker: "ETH", Symbol: "ETHUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"},
	}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, listings, time.UnixMilli(start)); err != nil {
		t.Fatal(err)
	}
	article := news.Article{ExternalID: "policy", URL: "https://example.com/policy", Title: "Bitcoin approval", PublishedAt: start}
	save := func(stamp int64, title string) {
		t.Helper()
		article.Title = title
		if err := store.SaveNews(ctx, news.Source{Key: "sec", Category: "regulation", CheckedAt: stamp}, []news.Article{article}); err != nil {
			t.Fatal(err)
		}
	}
	save(start+5*minute, "Bitcoin approval")
	save(start+7*minute, "Ethereum approval")
	add := func(id, asset, available, observed int64) {
		t.Helper()
		if _, err := store.db.Exec(`INSERT INTO anomaly_episode(id,asset_id,direction,start_at,end_at) VALUES(?,?,'up',?,?)`, id, asset, available, available+5*minute); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(`INSERT INTO anomaly_event(id,instrument_id,kind,phase,observed_at,available_at,value,baseline,threshold) VALUES(?,?,'price_up','triggered',?,?,0.1,0,0.03)`, id, asset, observed, available); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(`INSERT INTO anomaly_episode_member VALUES(?,?)`, id, id); err != nil {
			t.Fatal(err)
		}
	}
	add(1, 1, start+4*minute, start+3*minute)
	add(2, 1, start+6*minute, start+5*minute)
	add(3, 1, start+8*minute, start+7*minute)
	add(4, 2, start+9*minute, start+8*minute)
	add(5, 2, start+1450*minute, start+1449*minute)
	add(6, 2, start+11*minute, start-minute)
	historical, err := store.NewsEvent(ctx, 1, start+6*minute)
	if err != nil || len(historical.Articles) != 1 || historical.Articles[0].Title != "Bitcoin approval" {
		t.Fatalf("historical news: %+v %v", historical, err)
	}
	then, err := store.NewsAnomalies(ctx, 1, start+6*minute)
	if err != nil || then.State != "related" || len(then.Data) != 1 || then.Data[0].EpisodeID != "2" || then.Data[0].AsOf != start+6*minute || then.Data[0].ObservedAt != start+5*minute {
		t.Fatalf("historical reverse lookup: %+v %v", then, err)
	}
	now, err := store.NewsAnomalies(ctx, 1, start+1600*minute)
	if err != nil || len(now.Data) != 2 || now.Data[0].EpisodeID != "4" || now.Data[0].Symbol != "ETHUSDT" || now.Data[1].EpisodeID != "2" || now.Data[1].Symbol != "BTCUSDT" {
		t.Fatalf("must use the revision at each trigger and exclude impossible time matches: %+v %v", now, err)
	}
	if err := store.SaveManualArticle(ctx, "exchange", news.Article{ExternalID: "no-time", Title: "Bitcoin announcement", URL: "https://example.com/manual"}, start+4*minute); err != nil {
		t.Fatal(err)
	}
	unknown, err := store.NewsAnomalies(ctx, 2, start+12*minute)
	if err != nil || unknown.State != "published_time_unknown" || len(unknown.Data) != 0 {
		t.Fatalf("undated news must not imply no anomaly: %+v %v", unknown, err)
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
