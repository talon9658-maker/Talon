package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
)

func TestQuoteQualityTransitionsDeduplicateAndPreserveUnresolvedIncidents(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().UnixMilli()
	record := func(kind market.Kind, component, state string, status int, offset int64) {
		t.Helper()
		if err := store.RecordQuoteQuality(ctx, kind, component, state, status, now+offset); err != nil {
			t.Fatal(err)
		}
	}
	record(market.Perpetual, "catalog", "restricted", 451, 1)
	record(market.Perpetual, "catalog", "restricted", 451, 2)
	record(market.Spot, "stream", "offline", 0, 3)
	record(market.Spot, "stream", "rate_limited", 429, 4)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	record(market.Perpetual, "catalog", "restricted", 451, 5)
	record(market.Spot, "stream", "healthy", 0, 3)
	record(market.Spot, "stream", "healthy", 0, 6)
	record(market.Spot, "stream", "offline", 0, 6)
	record(market.Spot, "stream", "healthy", 0, 7)
	rows, err := store.QuoteQualityIncidents(ctx)
	if err != nil || len(rows) != 4 {
		t.Fatalf("missing state transition: %+v %v", rows, err)
	}
	if rows[1].State != "offline" || rows[1].StartedAt != now+6 || rows[1].EndState != "recovered" || rows[2].State != "rate_limited" || rows[2].EndState != "recovered" || rows[2].EndedAt == nil || *rows[2].EndedAt != now+6 || rows[3].EndState != "changed" || rows[0].EndedAt != nil || rows[0].HTTPStatus != 451 {
		t.Fatalf("unexpected diagnostics: %+v %v", rows, err)
	}
	if err := store.PruneQuoteQuality(ctx, time.UnixMilli(now).Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, err = store.QuoteQualityIncidents(ctx)
	if err != nil || len(rows) != 1 || rows[0].EndedAt != nil || rows[0].Market != market.Perpetual {
		t.Fatalf("retention erased open incident: %+v %v", rows, err)
	}
}

func TestMarketQualityUpgradeAndSubscriptionScope(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "talon.db")
	legacy, err := sql.Open("sqlite", sqliteURI(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = legacy.Close() })
	if err := migrate(ctx, legacy, migrationPrefix(t, "migrations/036_quote_quality_incidents.sql")); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO quote_quality_incident VALUES (1,'SPOT','catalog','restricted',451,1,2,'recovered'),(2,'USDT_PERP','stream','offline',0,3,NULL,'')`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	observe := func(kind market.Kind, component, symbol, state string, at int64) {
		t.Helper()
		if err := store.RecordMarketQuality(ctx, MarketQualitySource{Market: kind, Component: component, Symbol: symbol}, state, 0, at); err != nil {
			t.Fatal(err)
		}
	}
	observe(market.Spot, "trades", "", "offline", 4)
	observe(market.Spot, "trades", "BTCUSDT", "gap", 5)
	observe(market.Spot, "trades", "BTCUSDT", "gap", 6)
	observe(market.Spot, "trades", "ETHUSDT", "processing", 7)
	observe(market.Spot, "depth", "ETHUSDT", "stale", 8)
	observe(market.Spot, "depth", "ETHUSDT", "healthy", 9)
	if err := store.CloseUnsubscribedMarketQuality(ctx, market.Spot, "trades", []string{"ETHUSDT"}, time.UnixMilli(10)); err != nil {
		t.Fatal(err)
	}
	rows, err := store.QuoteQualityIncidents(ctx)
	if err != nil || len(rows) != 6 {
		t.Fatalf("lost upgraded or scoped records: %+v %v", rows, err)
	}
	for _, row := range rows {
		switch row.ID {
		case "1":
			if row.State != "restricted" || row.Symbol != "" || row.HTTPStatus != 451 || row.EndState != "recovered" {
				t.Fatalf("legacy record changed: %+v", row)
			}
		case "4":
			if row.Symbol != "BTCUSDT" || row.EndState != "unsubscribed" || row.EndedAt == nil || *row.EndedAt != 10 {
				t.Fatalf("withdrawn symbol did not close as unsubscribed: %+v", row)
			}
		case "6":
			if row.Component != "depth" || row.EndState != "recovered" {
				t.Fatalf("depth recovery changed: %+v", row)
			}
		default:
			if row.EndedAt != nil {
				t.Fatalf("unrelated connection or target closed: %+v", row)
			}
		}
	}
	if err := store.CloseUnsubscribedMarketQuality(ctx, market.Spot, "trades", nil, time.UnixMilli(11)); err != nil {
		t.Fatal(err)
	}
	if err := store.PruneQuoteQuality(ctx, time.UnixMilli(11).Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, err = store.QuoteQualityIncidents(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != "2" || rows[0].EndedAt != nil {
		t.Fatalf("expected only legacy unresolved market: %+v %v", rows, err)
	}
}
