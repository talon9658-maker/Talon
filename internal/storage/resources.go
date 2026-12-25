package storage

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

type DiskUsage struct {
	Total         int64  `json:"total_bytes"`
	SQLite        int64  `json:"sqlite_bytes"`
	Postgres      int64  `json:"postgres_bytes,omitempty"`
	Archive       int64  `json:"archive_bytes"`
	Backups       int64  `json:"backup_bytes"`
	Available     uint64 `json:"available_bytes"`
	Budget        int64  `json:"budget_bytes"`
	Reserve       int64  `json:"reserve_bytes"`
	Protected     bool   `json:"protected"`
	HistoryPaused bool   `json:"history_paused"`
	Quarantine    int64  `json:"quarantine_bytes"`
}

func (store *Store) StorageUse(ctx context.Context) (DiskUsage, error) {
	result := DiskUsage{Budget: archiveFootprint, Reserve: archiveDiskReserve}
	free, err := diskAvailable(store.dataDir)
	if err != nil {
		return result, err
	}
	result.Available = free
	err = filepath.WalkDir(store.dataDir, func(path string, entry fs.DirEntry, err error) error {
		if path != store.dataDir && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		name, err := filepath.Rel(store.dataDir, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		result.Total += info.Size()
		switch {
		case name == "talon.db" || strings.HasPrefix(name, "talon.db-"):
			result.SQLite += info.Size()
		case strings.HasPrefix(name, "market-bars/"):
			result.Archive += info.Size()
		case strings.HasPrefix(name, "backups/"):
			result.Backups += info.Size()
		case strings.HasPrefix(name, "archive-quarantine/"):
			result.Quarantine += info.Size()
		}
		return nil
	})
	if err == nil && store.postgresDSN != "" {
		err = store.db.QueryRowContext(ctx, "SELECT pg_database_size(current_database())").Scan(&result.Postgres)
		result.Total += result.Postgres
	}
	result.applyPressure()
	return result, err
}

func (usage *DiskUsage) applyPressure() {
	usage.Protected = usage.Total >= usage.Budget*95/100 || usage.Available < uint64(usage.Reserve)
	usage.HistoryPaused = usage.Protected || usage.Total >= usage.Budget*90/100
}

func (store *Store) OptionalHistoryAllowed(ctx context.Context) (bool, error) {
	return store.optionalHistoryAllowed(ctx, time.Now(), store.StorageUse)
}

func (store *Store) optionalHistoryAllowed(ctx context.Context, now time.Time, measure func(context.Context) (DiskUsage, error)) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	store.spaceMu.Lock()
	defer store.spaceMu.Unlock()
	if elapsed := now.Sub(store.spaceAt); elapsed >= 0 && elapsed < 10*time.Second {
		return !store.spacePaused, nil
	}
	usage, err := measure(ctx)
	if err != nil {
		return false, err
	}
	store.spaceAt = now
	store.spacePaused = historyPaused(usage, store.spacePaused)
	return !store.spacePaused, nil
}

func (store *Store) WithHistoryWatermark(usage DiskUsage) DiskUsage {
	store.spaceMu.Lock()
	defer store.spaceMu.Unlock()
	usage.HistoryPaused = historyPaused(usage, store.spacePaused)
	return usage
}

func historyPaused(usage DiskUsage, previouslyPaused bool) bool {
	return usage.HistoryPaused || previouslyPaused && usage.Total >= usage.Budget*85/100
}

type StorageGrowth struct {
	Bytes    int64 `json:"bytes"`
	SinceAt  int64 `json:"since_at"`
	WindowMS int64 `json:"window_ms"`
}

func (store *Store) SampleStorageUse(ctx context.Context, now time.Time) error {
	hour := now.UnixMilli() / time.Hour.Milliseconds()
	var recorded bool
	if err := store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM storage_usage_sample WHERE sample_hour=?)`, hour).Scan(&recorded); err != nil || recorded {
		return err
	}
	usage, err := store.StorageUse(ctx)
	if err != nil {
		return err
	}
	return store.recordStorageUsage(ctx, now, usage.Total)
}

func (store *Store) recordStorageUsage(ctx context.Context, now time.Time, total int64) error {
	hour := now.UnixMilli() / time.Hour.Milliseconds()
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO storage_usage_sample VALUES(?,?,?) ON CONFLICT DO NOTHING`, hour, now.UnixMilli(), total); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM storage_usage_sample WHERE sample_hour<?`, hour-8*24)
		return err
	})
}

func (store *Store) DailyStorageGrowth(ctx context.Context, now time.Time, total int64) (*StorageGrowth, error) {
	const margin = 75 * time.Minute
	dayAgo := now.Add(-24 * time.Hour)
	var result StorageGrowth
	var baseline int64
	err := store.db.QueryRowContext(ctx, `SELECT sampled_at,total_bytes FROM storage_usage_sample
		WHERE sample_hour BETWEEN ? AND ? ORDER BY ABS(sampled_at-?),sampled_at DESC LIMIT 1`,
		dayAgo.Add(-margin).UnixMilli()/time.Hour.Milliseconds(), dayAgo.Add(margin).UnixMilli()/time.Hour.Milliseconds(), dayAgo.UnixMilli()).Scan(&result.SinceAt, &baseline)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	result.WindowMS = now.UnixMilli() - result.SinceAt
	if distance := result.WindowMS - (24 * time.Hour).Milliseconds(); distance < -margin.Milliseconds() || distance > margin.Milliseconds() {
		return nil, nil
	}
	result.Bytes = total - baseline
	return &result, nil
}

type QueueStatus struct {
	StationPending  int `json:"station_pending"`
	ExternalPending int `json:"external_pending"`
	ExternalSending int `json:"external_sending"`
	TrackingDue     int `json:"tracking_due"`
}

func (store *Store) QueueStatus(ctx context.Context, now time.Time) (QueueStatus, error) {
	var result QueueStatus
	stamp := now.UnixMilli()
	err := store.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM strategy_outbox WHERE delivered_at IS NULL AND suppressed_at IS NULL AND expires_at>=?1),
		(SELECT count(*) FROM strategy_external WHERE status='pending' AND expires_at>?1),
		(SELECT count(*) FROM strategy_external WHERE status='sending'),
		(SELECT count(*) FROM strategy_track t WHERE due_at<=?2 AND NOT EXISTS (
			SELECT 1 FROM strategy_track_result r WHERE r.signal_id=t.signal_id AND r.horizon_ms=t.horizon_ms))`,
		stamp, now.Add(-time.Minute).UnixMilli()).Scan(&result.StationPending, &result.ExternalPending, &result.ExternalSending, &result.TrackingDue)
	return result, err
}
