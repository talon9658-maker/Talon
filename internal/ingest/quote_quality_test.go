package ingest

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestQuoteQualityRecoveryWaitsForAcceptedFreshFrame(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	quotes := market.NewQuotes()
	quotes.Directory(market.Spot, []string{"BTCUSDT"})
	var recorder quoteQualityRecorder
	logger := slog.Default()
	old := time.Now().Add(-2 * market.QuoteFreshness)
	apply := func(symbol string, observed, received time.Time) bool {
		t.Helper()
		return recorder.applyStream(ctx, store, quotes, logger, market.Spot, []market.Ticker{{Symbol: symbol, Last: "100", ObservedAt: observed.UnixMilli()}}, received)
	}
	if !apply("BTCUSDT", old, old) {
		t.Fatal("failed to establish initial stream")
	}
	recorder.checkSilence(ctx, store, quotes, logger, market.Spot)
	recorder.checkSilence(ctx, store, quotes, logger, market.Spot)
	now := time.Now()
	if apply("BTCUSDT", old, now) || apply("BTCUSDT", old.Add(time.Second), now) || apply("OTHERUSDT", now, now) || apply("BTCUSDT", now.Add(time.Second), now) {
		t.Fatal("duplicate, stale, unlisted or future data was treated as fresh")
	}
	rows, err := store.QuoteQualityIncidents(ctx)
	if err != nil || len(rows) != 1 || rows[0].State != "stale" || rows[0].EndedAt != nil {
		t.Fatalf("expected one unresolved silence incident: %+v %v", rows, err)
	}
	if !apply("BTCUSDT", now, now) {
		t.Fatal("fresh listed quote did not recover the market")
	}
	recorder.checkSilence(ctx, store, quotes, logger, market.Spot)
	rows, err = store.QuoteQualityIncidents(ctx)
	if err != nil || len(rows) != 1 || rows[0].EndedAt == nil || rows[0].EndState != "recovered" {
		t.Fatalf("expected a single recovered incident: %+v %v", rows, err)
	}
}
