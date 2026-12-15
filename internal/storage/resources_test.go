package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestDiskPressureWatermarks(t *testing.T) {
	for _, test := range []struct {
		used           int64
		free           uint64
		pause, protect bool
	}{{89, 100, false, false}, {90, 100, true, false}, {94, 100, true, false}, {95, 100, true, true}, {1, 1, true, true}} {
		disk := DiskUsage{Total: test.used, Budget: 100, Available: test.free, Reserve: 2}
		disk.applyPressure()
		if disk.Protected != test.protect || disk.HistoryPaused != test.pause {
			t.Fatalf("%+v: %+v", test, disk)
		}
	}
}

func TestOptionalHistoryWatermarksFailClosedAndResumeBelow85(t *testing.T) {
	ctx := t.Context()
	store := &Store{}
	start := time.Now()
	reading := DiskUsage{Budget: 100, Available: 100, Reserve: 2}
	var failure error
	reads := 0
	measure := func(context.Context) (DiskUsage, error) {
		reads++
		reading.applyPressure()
		return reading, failure
	}
	assert := func(seconds int, used int64, want bool) {
		t.Helper()
		reading.Total = used
		allowed, err := store.optionalHistoryAllowed(ctx, start.Add(time.Duration(seconds)*time.Second), measure)
		if err != failure || allowed != want {
			t.Fatalf("at %d, used %d%%: allowed=%t err=%v", seconds, used, allowed, err)
		}
	}
	assert(0, 95, false)
	assert(1, 83, false)
	if reads != 1 {
		t.Fatal("storage usage should be shared across near-simultaneous checks")
	}
	assert(10, 89, false)
	assert(20, 85, false)
	assert(30, 84, true)
	reading.Available = 1
	assert(40, 2, false)
	reading.Available = 100
	failure = errors.New("volume usage unavailable")
	assert(50, 2, false)
	failure = nil
	assert(51, 2, true)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if allowed, err := store.optionalHistoryAllowed(canceled, start.Add(52*time.Second), measure); allowed || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled call passed cached watermark: %t %v", allowed, err)
	}
}

func TestStorageGrowthUsesBoundedPersistedBaselineAndResetsOnRestore(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 12, 14, 10, 5, 0, 0, time.UTC)
	dir := t.TempDir()
	store, err := Open(ctx, filepath.Join(dir, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if result, err := store.DailyStorageGrowth(ctx, base, 1000); err != nil || result != nil {
		t.Fatalf("missing baseline: %+v %v", result, err)
	}
	if err := store.recordStorageUsage(ctx, base.AddDate(0, 0, -10), 2000); err != nil {
		t.Fatal(err)
	}
	if err := store.recordStorageUsage(ctx, base, 1200); err != nil {
		t.Fatal(err)
	}
	if err := store.recordStorageUsage(ctx, base.Add(time.Minute), 1500); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := store.db.QueryRow(`SELECT count(*) FROM storage_usage_sample`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("retained samples: %d %v", rows, err)
	}
	now := base.Add(24*time.Hour + 10*time.Minute)
	if result, err := store.DailyStorageGrowth(ctx, now, 1000); err != nil || result == nil || result.Bytes != -200 || result.SinceAt != base.UnixMilli() || result.WindowMS != now.Sub(base).Milliseconds() {
		t.Fatalf("net shrinkage: %+v %v", result, err)
	}
	if result, err := store.DailyStorageGrowth(ctx, now.Add(2*time.Hour), 1000); err != nil || result != nil {
		t.Fatalf("stale baseline: %+v %v", result, err)
	}
	name, _, err := store.createBackup(ctx, now, false, true)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "restored")
	if err := RestoreBackup(ctx, filepath.Join(dir, "backups", name), dest); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(ctx, filepath.Join(dest, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if result, err := restored.DailyStorageGrowth(ctx, now, 1000); err != nil || result != nil {
		t.Fatalf("restored local footprint should start unmeasured: %+v %v", result, err)
	}
}
