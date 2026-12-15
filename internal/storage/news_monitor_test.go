package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/news"
)

func TestNewsAlertsRequestOnlyBoundedExplicitMonitoring(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().Truncate(time.Minute).UnixMilli()
	var listings []market.Listing
	for index := 1; index <= 13; index++ {
		ticker := fmt.Sprintf("TEST%02d", index)
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: ticker + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	listings = append(listings, market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	if err := store.SaveCatalog(ctx, "binance", market.Spot, listings, time.UnixMilli(now)); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMonitorLock(ctx, 1, 2, now); err != nil {
		t.Fatal(err)
	}
	add := func(key, title string, available, published int64) {
		t.Helper()
		category := "regulation"
		if key == "fed" {
			category = "macro"
		}
		article := news.Article{ExternalID: fmt.Sprint(published), URL: "https://example.com/" + fmt.Sprint(published), Title: title, PublishedAt: published}
		if key == "manual" {
			if err := store.SaveManualArticle(ctx, category, article, available); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := store.SaveNews(ctx, news.Source{Key: key, Category: category, CheckedAt: available, Status: "ready"}, []news.Article{article}); err != nil {
			t.Fatal(err)
		}
	}
	add("sec", "Approval for TEST01USDT TEST02USDT TEST03USDT TEST04USDT TEST05USDT", now+1, now-1)
	add("sec", "Corrected approval for TEST06USDT", now+2, now-1)
	add("fed", "FOMC statement", now+3, now-2)
	add("manual", "Approval for TEST12USDT", now+4, now-3)
	add("sec", "Approval for TEST13USDT", now+5, now-time.Hour.Milliseconds()-5000)
	add("sec", "Review of TEST11USDT", now+6, now-6)
	add("sec", "Approval for TEST05USDT TEST06USDT TEST07USDT", now+7, now-7)
	add("sec", "Approval for TEST08USDT TEST09USDT TEST10USDT", now+8, now-8)
	alerts, err := store.NewsAlerts(ctx)
	if err != nil || len(alerts) != 4 {
		t.Fatalf("alerts %d: %+v %v", len(alerts), alerts, err)
	}
	if alerts[0].MonitorCount != 2 || alerts[1].MonitorCount != 3 || alerts[2].Title != "FOMC statement" || alerts[2].MonitorCount != 0 || alerts[3].MonitorCount != 3 || alerts[3].Rule != "S022" {
		t.Fatalf("invalid policy actions: %+v", alerts)
	}
	pool, err := store.MonitorPool(ctx, now+10)
	if err != nil || len(pool) != 9 || pool[0].AssetID != "1" || pool[0].Assigned != 2 || !pool[0].Locked || slices.Contains(pool[0].Sources, "news") {
		t.Fatalf("manual lock and bounded allocations %+v %v", pool, err)
	}
	for _, item := range pool[1:] {
		if !slices.Contains(item.Sources, "news") || item.Assigned != 3 {
			t.Fatalf("missing news attribution: %+v", item)
		}
	}
	expired, err := store.MonitorPool(ctx, now+newsMonitorTTL.Milliseconds()+10)
	if err != nil || len(expired) != 1 || expired[0].AssetID != "1" {
		t.Fatalf("expired demand remained in pool: %+v %v", expired, err)
	}
	historical, err := store.OfficialPolicyAlerts(ctx, now-100, now+1)
	if err != nil || len(historical) != 1 || historical[0].Title != alerts[3].Title {
		t.Fatalf("policy window changed by later revisions: %+v %v", historical, err)
	}
}

func TestNewsMonitorFailureDoesNotLeaveAnUnpairedAlert(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`CREATE TRIGGER fail_news_monitor BEFORE INSERT ON news_monitor_request BEGIN SELECT RAISE(ABORT,'fixture failure'); END`); err != nil {
		t.Fatal(err)
	}
	article := news.Article{ExternalID: "approval", URL: "https://example.com/news", Title: "Bitcoin ETF approval", PublishedAt: now.Add(-time.Minute).UnixMilli()}
	if err := store.SaveNews(ctx, news.Source{Key: "sec", Category: "regulation", CheckedAt: now.UnixMilli()}, []news.Article{article}); err == nil {
		t.Fatal("failed monitor intent unexpectedly committed")
	}
	events, err := store.NewsEvents(ctx, "", now.UnixMilli(), 20)
	if err != nil || len(events) != 0 {
		t.Fatalf("failed transaction published news: %+v %v", events, err)
	}
	alerts, err := store.NewsAlerts(ctx)
	if err != nil || len(alerts) != 0 {
		t.Fatalf("failed transaction left a dangling alert: %+v %v", alerts, err)
	}
}
