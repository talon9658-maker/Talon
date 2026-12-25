package storage

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"talon/internal/market"
)

var ErrBackfillQueueFull = errors.New("bar backfill queue full")

type BarBackfillRange struct {
	InstrumentID int64
	Interval     string
	From, To     int64
}

type BarBackfillJob struct {
	ID           string `json:"id"`
	InstrumentID string `json:"instrument_id"`
	Interval     string `json:"interval"`
	From         int64  `json:"from"`
	To           int64  `json:"to"`
	Next         int64  `json:"next_at"`
	State        string `json:"state"`
	Missing      int    `json:"missing_bars"`
	Failures     int    `json:"failure_count"`
	RetryAt      int64  `json:"retry_at,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

const backfillJobColumns = `id,instrument_id,interval,from_at,to_at,next_at,state,missing_bars,failure_count,retry_at,error_code,created_at,updated_at`

func scanBackfillJob(row rowScanner) (BarBackfillJob, error) {
	var job BarBackfillJob
	err := row.Scan(&job.ID, &job.InstrumentID, &job.Interval, &job.From, &job.To, &job.Next, &job.State, &job.Missing, &job.Failures,
		&job.RetryAt, &job.ErrorCode, &job.CreatedAt, &job.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return job, ErrNotFound
	}
	return job, err
}

func (store *Store) EnqueueBarBackfill(ctx context.Context, key string, span BarBackfillRange, now int64) (BarBackfillJob, error) {
	var job BarBackfillJob
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		existing, err := scanBackfillJob(tx.QueryRowContext(ctx, `SELECT `+backfillJobColumns+` FROM bar_backfill_job WHERE request_key=?`, key))
		if err == nil {
			if existing.InstrumentID != strconv.FormatInt(span.InstrumentID, 10) || existing.Interval != span.Interval || existing.From != span.From || existing.To != span.To {
				return ErrConflict
			}
			job = existing
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		var pending int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM bar_backfill_job WHERE state IN ('queued','running')`).Scan(&pending); err != nil {
			return err
		}
		if pending >= 20 {
			return ErrBackfillQueueFull
		}
		job, err = scanBackfillJob(tx.QueryRowContext(ctx, `INSERT INTO bar_backfill_job(request_key,instrument_id,interval,from_at,to_at,next_at,state,created_at,updated_at)
			VALUES(?1,?2,?3,?4,?5,?4,'queued',?6,?6) RETURNING `+backfillJobColumns, key, span.InstrumentID, span.Interval, span.From, span.To, now))
		return err
	})
	return job, err
}

func (store *Store) BarBackfillStatus(ctx context.Context, id int64) (BarBackfillJob, error) {
	return scanBackfillJob(store.db.QueryRowContext(ctx, `SELECT `+backfillJobColumns+` FROM bar_backfill_job WHERE id=?`, id))
}

func (store *Store) ListBarBackfills(ctx context.Context) ([]BarBackfillJob, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT `+backfillJobColumns+` FROM bar_backfill_job
		ORDER BY state NOT IN ('running','queued'),updated_at DESC,id DESC LIMIT 60`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]BarBackfillJob, 0)
	for rows.Next() {
		job, err := scanBackfillJob(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	return result, rows.Err()
}

func (store *Store) CancelBarBackfill(ctx context.Context, id, now int64) (BarBackfillJob, error) {
	job, err := scanBackfillJob(store.db.QueryRowContext(ctx, `UPDATE bar_backfill_job SET state='canceled',retry_at=0,error_code='',updated_at=?
		WHERE id=? AND state IN ('queued','running') RETURNING `+backfillJobColumns, now, id))
	if errors.Is(err, ErrNotFound) {
		return store.BarBackfillStatus(ctx, id)
	}
	return job, err
}

func (store *Store) RecoverBarBackfills(ctx context.Context) error {
	_, err := store.db.ExecContext(ctx, `UPDATE bar_backfill_job SET state='queued' WHERE state='running'`)
	return err
}

func (store *Store) ClaimBarBackfill(ctx context.Context, now int64, paused ...market.Kind) (BarBackfillJob, error) {
	var spotPaused, perpPaused bool
	for _, kind := range paused {
		spotPaused = spotPaused || kind == market.Spot
		perpPaused = perpPaused || kind == market.Perpetual
	}
	return scanBackfillJob(store.db.QueryRowContext(ctx, `UPDATE bar_backfill_job SET state='running',updated_at=?1
		WHERE id=(SELECT j.id FROM bar_backfill_job j JOIN instrument i ON i.id=j.instrument_id
			LEFT JOIN bar_backfill_source_retry source ON source.kind=i.kind
			WHERE j.state='queued' AND j.retry_at<=?1 AND COALESCE(source.retry_at,0)<=?1
			AND NOT (i.kind='SPOT' AND ?2<>0 OR i.kind='USDT_PERP' AND ?3<>0) ORDER BY j.updated_at,j.id LIMIT 1)
		RETURNING `+backfillJobColumns, now, spotPaused, perpPaused))
}

func (store *Store) DeferBarBackfillSource(ctx context.Context, kind market.Kind, until int64) error {
	_, err := store.db.ExecContext(ctx, `INSERT INTO bar_backfill_source_retry VALUES(?,?)
		ON CONFLICT(kind) DO UPDATE SET retry_at=CASE WHEN bar_backfill_source_retry.retry_at>excluded.retry_at THEN bar_backfill_source_retry.retry_at ELSE excluded.retry_at END`, kind, until)
	return err
}

func (store *Store) AdvanceBarBackfill(ctx context.Context, job BarBackfillJob, next int64, missing int, now int64) error {
	_, err := store.db.ExecContext(ctx, `UPDATE bar_backfill_job SET next_at=?1,missing_bars=missing_bars+?2,updated_at=?3,
		state=CASE WHEN ?1<to_at THEN 'queued' WHEN missing_bars+?2=0 THEN 'completed' ELSE 'partial' END,
		failure_count=0,retry_at=0,error_code='' WHERE id=?4 AND state='running' AND next_at=?5`, next, missing, now, job.ID, job.Next)
	return err
}

func (store *Store) DeferBarBackfill(ctx context.Context, job BarBackfillJob, code string, now, retryAt int64, countFailure bool) error {
	_, err := store.db.ExecContext(ctx, `UPDATE bar_backfill_job SET state=CASE WHEN ?1=0 THEN 'failed' ELSE 'queued' END,
		retry_at=?1,error_code=?2,updated_at=?3,failure_count=failure_count+?4 WHERE id=?5 AND state='running' AND next_at=?6`,
		retryAt, code, now, countFailure, job.ID, job.Next)
	return err
}
