package storage

import (
	"context"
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
