package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrTrackBackfillWindow = errors.New("invalid strategy track backfill window")

type TrackBackfill struct {
	ID        string      `json:"id"`
	SignalID  string      `json:"signal_id"`
	DataAsOf  int64       `json:"data_as_of"`
	CreatedAt int64       `json:"created_at"`
	Result    TrackResult `json:"result"`
}

func scanTrackBackfill(row rowScanner) (TrackBackfill, error) {
	var record TrackBackfill
	var payload string
	err := row.Scan(&record.ID, &record.SignalID, &record.DataAsOf, &record.CreatedAt, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return record, ErrNotFound
	}
	if err != nil {
		return record, err
	}
	return record, json.Unmarshal([]byte(payload), &record.Result)
}

func (store *Store) BackfillStrategyTrack(ctx context.Context, signal, horizon, asOf int64) (TrackBackfill, bool, error) {
	const columns = `id,signal_id,data_as_of,created_at,result`
	const lookup = `SELECT ` + columns + ` FROM strategy_track_backfill WHERE (signal_id,horizon_ms,data_as_of)=(?,?,?)`
	if asOf <= 0 || asOf > time.Now().UnixMilli() {
		return TrackBackfill{}, false, ErrTrackBackfillWindow
	}
	if existing, err := scanTrackBackfill(store.db.QueryRowContext(ctx, lookup, signal, horizon, asOf)); !errors.Is(err, ErrNotFound) {
		return existing, false, err
	}
	var task TrackTask
	err := store.db.QueryRowContext(ctx, `SELECT t.signal_id,s.instrument_id,s.cutoff_at,t.due_at,t.horizon_ms,s.evaluated_at
		FROM strategy_track t JOIN strategy_signal s ON s.id=t.signal_id WHERE (t.signal_id,t.horizon_ms)=(?,?)`, signal, horizon).
		Scan(&task.Signal, &task.Instrument, &task.From, &task.Due, &task.Horizon, &task.SignalAvailableAt)
	if errors.Is(err, sql.ErrNoRows) {
		return TrackBackfill{}, false, ErrNotFound
	}
	if err != nil {
		return TrackBackfill{}, false, err
	}
	if asOf < task.Due+time.Minute.Milliseconds() || asOf < task.SignalAvailableAt {
		return TrackBackfill{}, false, ErrTrackBackfillWindow
	}
	result, err := store.calculateTrack(ctx, task, asOf)
	if err != nil {
		return TrackBackfill{}, false, err
	}
	createdAt := time.Now().UnixMilli()
	result.SettledAt = &createdAt
	payload, err := json.Marshal(result)
	if err != nil {
		return TrackBackfill{}, false, err
	}
	record, err := scanTrackBackfill(store.db.QueryRowContext(ctx, `INSERT INTO strategy_track_backfill(signal_id,horizon_ms,data_as_of,created_at,result)
		VALUES(?,?,?,?,?) ON CONFLICT(signal_id,horizon_ms,data_as_of) DO NOTHING RETURNING `+columns,
		signal, horizon, asOf, createdAt, string(payload)))
	if errors.Is(err, ErrNotFound) {
		record, err := scanTrackBackfill(store.db.QueryRowContext(ctx, lookup, signal, horizon, asOf))
		return record, false, err
	}
	return record, err == nil, err
}

func (store *Store) StrategyTrackBackfills(ctx context.Context, signal, before int64, limit int) ([]TrackBackfill, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT id,signal_id,data_as_of,created_at,result FROM strategy_track_backfill
		WHERE signal_id=?1 AND (?2=0 OR id<?2) ORDER BY id DESC LIMIT ?3`, signal, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TrackBackfill, 0)
	for rows.Next() {
		record, err := scanTrackBackfill(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, record)
	}
	return result, rows.Err()
}
