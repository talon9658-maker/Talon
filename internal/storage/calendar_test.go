package storage

import (
	"context"
	"errors"
	"path/filepath"
	"talon/internal/market"
	"talon/internal/news"
	"testing"
	"time"
)

func TestCalendarRevisionsReminderExpiryAndLease(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	const minute = 60000
	now := base.UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, base); err != nil {
		t.Fatal(err)
	}
	entry := news.CalendarEntry{Key: "cpi", Title: "CPI", Category: "macro", TimeZone: "UTC", LocalDate: "2026-12-14", ScheduledAt: now + 60*minute, Importance: 3, AssetID: "1"}
	if version, err := store.SaveCalendarManual(ctx, entry, 0, now); err != nil || version.Revision != 1 {
		t.Fatalf("initial version: %+v %v", version, err)
	}
	if err := store.EmitCalendarReminders(ctx, now); err != nil {
		t.Fatal(err)
	}
	old := entry
	entry.ScheduledAt += 60 * minute
	if _, err := store.SaveCalendarManual(ctx, entry, 0, now+minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected revision conflict, got %v", err)
	}
	if _, err := store.SaveCalendarManual(ctx, entry, 1, now+minute); err != nil {
		t.Fatal(err)
	}
	prior, err := store.Calendar(ctx, now)
	if err != nil || len(prior) != 1 || prior[0].ScheduledAt != old.ScheduledAt || prior[0].Forecast != "" {
		t.Fatalf("time-visible calendar %+v %v", prior, err)
	}
	for _, at := range []int64{now + 45*minute, now + 64*minute, now + 105*minute, now + 105*minute, now + 120*minute} {
		if err := store.EmitCalendarReminders(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.CalendarReminders(ctx)
	if err != nil || len(rows) != 3 || rows[0].Offset != 0 || rows[1].Offset != -15 || !rows[2].Superseded {
		t.Fatalf("reminders: %+v %v", rows, err)
	}
	pool, err := store.MonitorPool(ctx, now+110*minute)
	if err != nil || len(pool) != 1 || pool[0].Assigned != 3 {
		t.Fatalf("calendar monitor: %+v %v", pool, err)
	}
	entry.Cancelled = true
	if _, err := store.SaveCalendarManual(ctx, entry, 2, now+121*minute); err != nil {
		t.Fatal(err)
	}
	if err := store.EmitCalendarReminders(ctx, now+125*minute); err != nil {
		t.Fatal(err)
	}
	rows, err = store.CalendarReminders(ctx)
	if err != nil || len(rows) != 3 || !rows[0].Superseded {
		t.Fatalf("cancelled reminders: %+v %v", rows, err)
	}
	pool, err = store.MonitorPool(ctx, now+125*minute)
	if err != nil || len(pool) != 0 {
		t.Fatalf("cancelled event kept its monitoring lease: %+v %v", pool, err)
	}
}
