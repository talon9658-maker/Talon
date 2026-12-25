package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"talon/internal/market"
)

const TradeReplayDay = 24 * int64(time.Hour/time.Millisecond)

func (store *Store) TradeReplayTempDir() (string, error) {
	directory := filepath.Join(store.dataDir, "trade-replay-temp")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), "talon-aggtrades-") {
			if err := os.Remove(filepath.Join(directory, entry.Name())); err != nil {
				return "", err
			}
		}
	}
	return directory, nil
}

type TradeReplayJob struct {
	ID           string `json:"id"`
	InstrumentID string `json:"instrument_id"`
	Symbol       string `json:"symbol"`
	From         int64  `json:"from"`
	To           int64  `json:"to"`
	Next         int64  `json:"next_at"`
	State        string `json:"state"`
	Phase        string `json:"phase"`
	Missing      int    `json:"missing_hours"`
	Flow         int    `json:"flow_hours"`
	Profile      int    `json:"profile_hours"`
	Failures     int    `json:"-"`
	RetryAt      int64  `json:"retry_at,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	Carry        string `json:"-"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

const tradeReplayColumns = `id,instrument_id,(SELECT symbol FROM instrument WHERE id=instrument_id),from_at,to_at,next_at,
	state,phase,missing_hours,flow_hours,profile_hours,failure_count,retry_at,error_code,carry,created_at,updated_at`

func scanTradeReplay(row rowScanner) (TradeReplayJob, error) {
	var job TradeReplayJob
	err := row.Scan(&job.ID, &job.InstrumentID, &job.Symbol, &job.From, &job.To, &job.Next, &job.State, &job.Phase, &job.Missing, &job.Flow, &job.Profile,
		&job.Failures, &job.RetryAt, &job.ErrorCode, &job.Carry, &job.CreatedAt, &job.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return job, err
}

func (store *Store) SpotReplayTarget(ctx context.Context, id int64) (symbol, tick string, err error) {
	err = store.db.QueryRowContext(ctx, `SELECT i.symbol,(SELECT tick FROM instrument_rule WHERE instrument_id=i.id ORDER BY version DESC LIMIT 1)
		FROM instrument i JOIN venue v ON v.id=i.venue_id WHERE i.id=? AND i.kind='SPOT' AND v.code='binance'`, id).Scan(&symbol, &tick)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func (store *Store) EnqueueTradeReplay(ctx context.Context, instrument, from, to, now int64) (TradeReplayJob, error) {
	var job TradeReplayJob
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		var err error
		job, err = scanTradeReplay(tx.QueryRowContext(ctx, `SELECT `+tradeReplayColumns+` FROM trade_replay_job WHERE instrument_id=? AND state IN ('queued','running')`, instrument))
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		var active int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM trade_replay_job WHERE state IN ('queued','running')`).Scan(&active); err != nil {
			return err
		}
		if active >= 20 {
			return ErrBackfillQueueFull
		}
		job, err = scanTradeReplay(tx.QueryRowContext(ctx, `INSERT INTO trade_replay_job(instrument_id,from_at,to_at,next_at,state,created_at,updated_at)
			VALUES(?1,?2,?3,?2,'queued',?4,?4) RETURNING `+tradeReplayColumns, instrument, from, to, now))
		return err
	})
	return job, err
}

func (store *Store) ListTradeReplays(ctx context.Context, instrument int64) ([]TradeReplayJob, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT `+tradeReplayColumns+` FROM trade_replay_job WHERE ?1=0 OR instrument_id=?1
		ORDER BY state NOT IN ('running','queued'),updated_at DESC,id DESC LIMIT 60`, instrument)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TradeReplayJob, 0)
	for rows.Next() {
		job, err := scanTradeReplay(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	return result, rows.Err()
}

func (store *Store) CancelTradeReplay(ctx context.Context, id, now int64) (TradeReplayJob, error) {
	return scanTradeReplay(store.db.QueryRowContext(ctx, `UPDATE trade_replay_job SET state='canceled',phase='',retry_at=0,error_code='',updated_at=?,carry=''
		WHERE id=? AND state IN ('queued','running') RETURNING `+tradeReplayColumns, now, id))
}

func (store *Store) RecoverTradeReplays(ctx context.Context) error {
	_, err := store.db.ExecContext(ctx, `UPDATE trade_replay_job SET state='queued',phase='' WHERE state='running'`)
	return err
}

func (store *Store) TradeReplayRunning(ctx context.Context, job TradeReplayJob) (bool, error) {
	var running bool
	err := store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM trade_replay_job WHERE id=? AND state='running' AND next_at=?)`, job.ID, job.Next).Scan(&running)
	return running, err
}

func (store *Store) ClaimTradeReplay(ctx context.Context, now int64) (TradeReplayJob, error) {
	return scanTradeReplay(store.db.QueryRowContext(ctx, `UPDATE trade_replay_job SET state='running',phase='checking',updated_at=?1,error_code='',retry_at=0
		WHERE id=(SELECT id FROM trade_replay_job WHERE state='queued' AND retry_at<=?1 ORDER BY updated_at,id LIMIT 1)
		RETURNING `+tradeReplayColumns, now))
}

func (store *Store) SetTradeReplayPhase(ctx context.Context, job TradeReplayJob, phase string) error {
	result, err := store.db.ExecContext(ctx, `UPDATE trade_replay_job SET phase=?,updated_at=? WHERE id=? AND state='running' AND next_at=?`,
		phase, time.Now().UnixMilli(), job.ID, job.Next)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrNotFound, err)
	}
	return nil
}

func (store *Store) DeferTradeReplay(ctx context.Context, job TradeReplayJob, code string, retryAt int64, failure bool) error {
	_, err := store.db.ExecContext(ctx, `UPDATE trade_replay_job SET state=CASE WHEN ?1=0 THEN 'failed' ELSE 'queued' END,
		phase='',retry_at=?1,error_code=?2,failure_count=failure_count+?3,updated_at=?4 WHERE id=?5 AND state='running' AND next_at=?6`,
		retryAt, code, failure, time.Now().UnixMilli(), job.ID, job.Next)
	return err
}

// Commit scores and the job cursor together so a resumed job counts each day once.
func (store *Store) FinishTradeReplayDay(ctx context.Context, job TradeReplayJob, rows []market.ReplayedTradeHour, carry []market.TradeAmountHour, note string) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var active bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM trade_replay_job WHERE id=? AND state='running' AND next_at=?)`, job.ID, job.Next).Scan(&active); err != nil {
			return err
		}
		if !active {
			return nil
		}
		now, next := time.Now().UnixMilli(), job.Next+TradeReplayDay
		before, err := readRadarHours(ctx, tx, job.InstrumentID, job.Next, next, now)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			for _, row := range rows {
				if row.OpenAt < job.Next || row.OpenAt >= next {
					return errors.New("replayed hour outside requested day")
				}
				// An hour can have either factor already. Keep its original evidence.
				if _, err := tx.ExecContext(ctx, `INSERT INTO trade_replay_hour VALUES(?1,?2,?4,CASE WHEN ?4 IS NOT NULL THEN ?3 END,?5,CASE WHEN ?5 IS NOT NULL THEN ?3 END,?6,?7)
					ON CONFLICT(instrument_id,open_at) DO UPDATE SET large_net=coalesce(trade_replay_hour.large_net,excluded.large_net),
					large_available_at=coalesce(trade_replay_hour.large_available_at,excluded.large_available_at),
					width=coalesce(trade_replay_hour.width,excluded.width),
					profile_available_at=coalesce(trade_replay_hour.profile_available_at,excluded.profile_available_at),
					poc=CASE WHEN trade_replay_hour.width IS NULL THEN excluded.poc ELSE trade_replay_hour.poc END,
					bin_width=CASE WHEN trade_replay_hour.width IS NULL THEN excluded.bin_width ELSE trade_replay_hour.bin_width END
					WHERE trade_replay_hour.large_net IS NULL AND excluded.large_net IS NOT NULL OR trade_replay_hour.width IS NULL AND excluded.width IS NOT NULL`,
					job.InstrumentID, row.OpenAt, now, row.LargeNet, row.Width, row.POC, row.BinWidth); err != nil {
					return err
				}
			}
		}
		after, err := readRadarHours(ctx, tx, job.InstrumentID, job.Next, next, now)
		if err != nil {
			return err
		}
		oldFlow, oldProfile, _ := ReplayCoverage(before)
		flow, profile, full := ReplayCoverage(after)
		missing := int(TradeReplayDay/market.RadarHour) - full
		checkpoint := ""
		if next < job.To && len(carry) > 0 {
			payload, err := json.Marshal(carry)
			if err != nil {
				return err
			}
			checkpoint = string(payload)
		}
		_, err = tx.ExecContext(ctx, `UPDATE trade_replay_job SET next_at=?1,missing_hours=missing_hours+?2,flow_hours=flow_hours+?3,profile_hours=profile_hours+?4,
			state=CASE WHEN ?1<to_at THEN 'queued' WHEN missing_hours+?2=0 THEN 'completed' ELSE 'partial' END,
			phase='',failure_count=0,retry_at=0,error_code=?5,carry=?6,updated_at=?7 WHERE id=?8`,
			next, missing, flow-oldFlow, profile-oldProfile, note, checkpoint, now, job.ID)
		return err
	})
}

func ReplayCoverage(rows []RadarHour) (flow, profile, full int) {
	for _, row := range rows {
		if row.LargeNet != nil {
			flow++
		}
		if row.Width != nil {
			profile++
		}
		if row.LargeNet != nil && row.Width != nil {
			full++
		}
	}
	return
}

func (store *Store) PruneTradeReplayHours(ctx context.Context, now time.Time) error {
	_, err := store.db.ExecContext(ctx, `DELETE FROM trade_replay_hour WHERE open_at<?`, now.Add(-32*24*time.Hour).UnixMilli())
	return err
}
