package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestResearchControlUpgradesPersistsAndCancelsOnlyOptionalTasks(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "talon.db")
	legacy, err := sql.Open("sqlite", sqliteURI(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = legacy.Close() })
	if err := migrate(ctx, legacy, migrationPrefix(t, "migrations/039_news_corroboration.sql")); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO asset(asset_key,ticker) VALUES('binance:BTC','BTC')`); err != nil {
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
	if state := store.ResearchStatus(); state != (ResearchStatus{}) {
		t.Fatalf("migration changed default: %+v", state)
	}
	work, cancel, ok := store.BeginOptionalResearch(ctx)
	if !ok {
		t.Fatal("optional work should be allowed by default")
	}
	defer cancel()
	now := time.Now()
	paused, err := store.SetResearchPaused(ctx, true, 0, now)
	if err != nil || paused != (ResearchStatus{Paused: true, Revision: 1, UpdatedAt: now.UnixMilli()}) {
		t.Fatalf("pause: %+v %v", paused, err)
	}
	select {
	case <-work.Done():
	case <-time.After(time.Second):
		t.Fatal("pause did not cancel in-flight optional work")
	}
	if _, _, ok := store.BeginOptionalResearch(ctx); ok || ctx.Err() != nil {
		t.Fatal("pause allowed research or canceled its parent")
	}
	if _, err := store.SetWatch(ctx, "1", true, 0); err != nil {
		t.Fatalf("pause affected core asset updates: %v", err)
	}
	if _, err := store.SetResearchPaused(ctx, false, 0, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	if same, err := store.SetResearchPaused(ctx, true, 1, now.Add(time.Second)); err != nil || same != paused {
		t.Fatalf("duplicate request changed revision: %+v %v", same, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenCurrent(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if store.ResearchStatus() != paused {
		t.Fatalf("restart lost pause: %+v", store.ResearchStatus())
	}
	if state, err := store.SetResearchPaused(ctx, false, paused.Revision, now.Add(time.Second)); err != nil || state.Paused || state.Revision != 2 {
		t.Fatalf("resume: %+v %v", state, err)
	}
	next, finish, ok := store.BeginOptionalResearch(ctx)
	if !ok || next.Err() != nil || work.Err() == nil {
		t.Fatal("resume did not create a new live research context")
	}
	finish()
}
