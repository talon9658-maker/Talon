package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"time"

	"talon/internal/market"
)

type TrackTask struct{ Signal, Instrument, From, Due, Horizon, SignalAvailableAt, LeaseUntil int64 }

var ErrTrackLeaseLost = errors.New("strategy track lease lost")

const trackLeaseDuration = 30 * time.Second

type TrackResult struct {
	Horizon           int64                 `json:"horizon_ms"`
	Due               int64                 `json:"due_at"`
	MeasuredAt        *int64                `json:"measured_at"`
	SettledAt         *int64                `json:"settled_at,omitempty"`
	Status            string                `json:"status"`
	StartPrice        string                `json:"start_price"`
	EndPrice          string                `json:"end_price"`
	Return            string                `json:"return_ratio"`
	Benchmark         string                `json:"benchmark_return"`
	Excess            string                `json:"excess_return"`
	MFE               string                `json:"mfe"`
	MAE               string                `json:"mae"`
	Covered           int                   `json:"covered_bars"`
	Expected          int                   `json:"expected_bars"`
	PathVersion       int                   `json:"path_version"`
	MFEBar            *int64                `json:"mfe_bar_open_at"`
	MAEBar            *int64                `json:"mae_bar_open_at"`
	ReversalAt        *int64                `json:"reversal_at"`
	ReversalDirection string                `json:"reversal_direction"`
	ReturnIssue       string                `json:"return_issue,omitempty"`
	PathIssue         string                `json:"path_issue,omitempty"`
	BenchmarkIssue    string                `json:"benchmark_issue,omitempty"`
	RetryAt           *int64                `json:"retry_at"`
	SectorBenchmark   *SectorTrackBenchmark `json:"sector_benchmark,omitempty"`
	DelistedAt        *int64                `json:"delisted_at,omitempty"`
}

func (store *Store) DueTracks(ctx context.Context, now int64, limit int) ([]TrackTask, error) {
	return store.dueTracks(ctx, now, now, limit)
}

func (store *Store) DueTracksWithGrace(ctx context.Context, now int64, limit int) ([]TrackTask, error) {
	return store.dueTracks(ctx, now-time.Minute.Milliseconds(), now, limit)
}

func (store *Store) dueTracks(ctx context.Context, cutoff, now int64, limit int) ([]TrackTask, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT t.signal_id,s.instrument_id,s.cutoff_at,t.due_at,t.horizon_ms,s.evaluated_at
		FROM strategy_track t JOIN strategy_signal s ON s.id=t.signal_id LEFT JOIN strategy_track_result r ON (r.signal_id,r.horizon_ms)=(t.signal_id,t.horizon_ms)
		WHERE t.due_at<=?1 AND t.lease_until<=?2 AND r.signal_id IS NULL AND NOT EXISTS(SELECT 1 FROM strategy_track_retry x
		WHERE (x.signal_id,x.horizon_ms)=(t.signal_id,t.horizon_ms) AND x.retry_at>?2) ORDER BY t.due_at,t.signal_id LIMIT ?3`, cutoff, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TrackTask, 0)
	for rows.Next() {
		var task TrackTask
		if err := rows.Scan(&task.Signal, &task.Instrument, &task.From, &task.Due, &task.Horizon, &task.SignalAvailableAt); err != nil {
			return nil, err
		}
		result = append(result, task)
	}
	return result, rows.Err()
}

func (store *Store) ClaimDueTrack(ctx context.Context, now int64) (TrackTask, bool, error) {
	var task TrackTask
	err := store.db.QueryRowContext(ctx, `UPDATE strategy_track SET lease_until=?3
		WHERE (signal_id,horizon_ms)=(SELECT t.signal_id,t.horizon_ms FROM strategy_track t
		WHERE t.due_at<=?1 AND t.lease_until<=?2
		AND NOT EXISTS(SELECT 1 FROM strategy_track_result r WHERE (r.signal_id,r.horizon_ms)=(t.signal_id,t.horizon_ms))
		AND NOT EXISTS(SELECT 1 FROM strategy_track_retry x WHERE (x.signal_id,x.horizon_ms)=(t.signal_id,t.horizon_ms) AND x.retry_at>?2)
		ORDER BY t.due_at,t.signal_id,t.horizon_ms LIMIT 1)
		RETURNING signal_id,horizon_ms,due_at,lease_until,
		(SELECT instrument_id FROM strategy_signal WHERE id=strategy_track.signal_id),
		(SELECT cutoff_at FROM strategy_signal WHERE id=strategy_track.signal_id),
		(SELECT evaluated_at FROM strategy_signal WHERE id=strategy_track.signal_id)`,
		now-time.Minute.Milliseconds(), now, now+trackLeaseDuration.Milliseconds()).
		Scan(&task.Signal, &task.Horizon, &task.Due, &task.LeaseUntil, &task.Instrument, &task.From, &task.SignalAvailableAt)
	if errors.Is(err, sql.ErrNoRows) {
		return TrackTask{}, false, nil
	}
	return task, err == nil, err
}

func releaseTrackLease(ctx context.Context, tx *sql.Tx, task TrackTask, now int64) error {
	var signal int64
	err := tx.QueryRowContext(ctx, `UPDATE strategy_track SET lease_until=0 WHERE (signal_id,horizon_ms)=(?,?)
		AND lease_until=? AND (lease_until=0 OR lease_until>?) RETURNING signal_id`, task.Signal, task.Horizon, task.LeaseUntil, now).Scan(&signal)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTrackLeaseLost
	}
	return err
}

func (store *Store) DeferTrack(ctx context.Context, task TrackTask, now int64) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		if err := releaseTrackLease(ctx, tx, task, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO strategy_track_retry(signal_id,horizon_ms,attempts,retry_at)
		SELECT signal_id,horizon_ms,1,?3+60000 FROM strategy_track WHERE (signal_id,horizon_ms)=(?1,?2)
		AND NOT EXISTS(SELECT 1 FROM strategy_track_result WHERE (signal_id,horizon_ms)=(?1,?2))
		ON CONFLICT(signal_id,horizon_ms) DO UPDATE SET attempts=CASE WHEN strategy_track_retry.attempts<16 THEN strategy_track_retry.attempts+1 ELSE 16 END,
			retry_at=?3+CASE WHEN strategy_track_retry.attempts>=6 THEN 3600000 ELSE 60000 << CAST(strategy_track_retry.attempts AS INT) END
		WHERE strategy_track_retry.retry_at<=?3`, task.Signal, task.Horizon, now)
		return err
	})
}

func (store *Store) FinishTrack(ctx context.Context, task TrackTask, asOf int64) error {
	result, err := store.calculateTrack(ctx, task, asOf)
	if err != nil {
		return err
	}
	var sectorPayload any
	if result.SectorBenchmark != nil {
		encoded, err := json.Marshal(result.SectorBenchmark)
		if err != nil {
			return err
		}
		sectorPayload = string(encoded)
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		settledAt := time.Now().UnixMilli()
		if err := releaseTrackLease(ctx, tx, task, settledAt); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO strategy_track_result(signal_id,horizon_ms,measured_at,status,start_price,end_price,return_ratio,mfe,mae,covered_bars,expected_bars,benchmark_return,excess_return,path_version,mfe_bar_open_at,mae_bar_open_at,reversal_at,reversal_direction,return_issue,path_issue,benchmark_issue,sector_benchmark,settled_at,delisted_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, task.Signal, task.Horizon, asOf, result.Status, result.StartPrice, result.EndPrice,
			result.Return, result.MFE, result.MAE, result.Covered, result.Expected, result.Benchmark, result.Excess, result.PathVersion, result.MFEBar, result.MAEBar,
			result.ReversalAt, result.ReversalDirection, result.ReturnIssue, result.PathIssue, result.BenchmarkIssue, sectorPayload, settledAt, result.DelistedAt)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM strategy_track_retry WHERE (signal_id,horizon_ms)=(?,?)`, task.Signal, task.Horizon)
		return err
	})
}

func (store *Store) calculateTrack(ctx context.Context, task TrackTask, asOf int64) (TrackResult, error) {
	const minute = int64(time.Minute / time.Millisecond)
	if asOf < task.Due || task.Due <= task.From || task.From%minute != 0 || task.Due%minute != 0 {
		return TrackResult{}, errors.New("invalid strategy track window")
	}
	extremaFrom := max(task.From, (task.SignalAvailableAt+minute-1)/minute*minute)
	if extremaFrom >= task.Due {
		extremaFrom = task.Due
	}
	var rows []market.Bar
	var pathErr error
	if extremaFrom < task.Due {
		rows, pathErr = store.BarsAsOf(ctx, task.Instrument, minute, extremaFrom, task.Due, asOf)
	}
	if pathErr != nil && !errors.Is(pathErr, ErrArchiveUnavailable) {
		return TrackResult{}, pathErr
	}
	status, returns, mfe, mae := "missing", "", "", ""
	startValue, start, startErr := store.trackClose(ctx, task.Instrument, task.From, task.SignalAvailableAt)
	if startErr != nil && !errors.Is(startErr, ErrArchiveUnavailable) {
		return TrackResult{}, startErr
	}
	endValue, end := trackClosingBar(rows, task.Due), ""
	var endErr error
	if endValue != nil {
		end = rows[len(rows)-1].Close
	} else if pathErr != nil || extremaFrom == task.Due {
		endValue, end, endErr = store.trackClose(ctx, task.Instrument, task.Due, asOf)
	}
	if endErr != nil && !errors.Is(endErr, ErrArchiveUnavailable) {
		return TrackResult{}, endErr
	}
	var delistedAt *int64
	if endValue == nil && endErr == nil {
		var status string
		var observedAt int64
		err := store.db.QueryRowContext(ctx, `SELECT status,observed_at FROM instrument_status_history
			WHERE instrument_id=? AND observed_at<=? ORDER BY observed_at DESC LIMIT 1`, task.Instrument, task.Due).Scan(&status, &observedAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return TrackResult{}, err
		}
		if status == "DELISTED" && observedAt >= task.From {
			delistedAt = &observedAt
		}
	}
	returnIssue := trackReturnIssue(startValue, endValue, startErr, endErr)
	pathIssue := returnIssue
	if pathErr != nil {
		pathIssue = "archive_unavailable"
	}
	if err := ctx.Err(); err != nil {
		return TrackResult{}, err
	}
	var high, low *big.Rat
	var highBar, lowBar, reversalAt *int64
	reversalDirection := ""
	firstSide := 0
	covered, expected := 0, int((task.Due-extremaFrom)/minute)
	for _, bar := range rows {
		if !bar.Closed {
			continue
		}
		closeValue, validClose := new(big.Rat).SetString(bar.Close)
		if !validClose || closeValue.Sign() <= 0 {
			continue
		}
		if bar.OpenAt < extremaFrom {
			continue
		}
		upper, uok := new(big.Rat).SetString(bar.High)
		lower, lok := new(big.Rat).SetString(bar.Low)
		if !uok || !lok || upper.Sign() <= 0 || lower.Sign() <= 0 {
			continue
		}
		covered++
		if high == nil || upper.Cmp(high) > 0 {
			high, highBar = upper, &bar.OpenAt
		}
		if low == nil || lower.Cmp(low) < 0 {
			low, lowBar = lower, &bar.OpenAt
		}
		if startValue != nil && reversalAt == nil {
			side := closeValue.Cmp(startValue)
			if side != 0 {
				if firstSide == 0 {
					firstSide = side
				} else if side != firstSide {
					stamp := bar.OpenAt + minute
					reversalAt, reversalDirection = &stamp, "above"
					if side < 0 {
						reversalDirection = "below"
					}
				}
			}
		}
	}
	if startValue != nil && endValue != nil {
		status = "partial"
		returns = trackRatio(endValue, startValue)
		if pathErr == nil && covered == expected && high != nil && low != nil {
			status = "covered"
			if high.Cmp(startValue) <= 0 {
				high, highBar = startValue, nil
			}
			if low.Cmp(startValue) >= 0 {
				low, lowBar = startValue, nil
			}
			mfe, mae = trackRatio(high, startValue), trackRatio(low, startValue)
		} else if pathIssue == "" && expected == 0 {
			pathIssue = "no_full_minutes"
		} else if pathIssue == "" {
			pathIssue = "minutes_missing"
		}
	}
	if status != "covered" {
		highBar, lowBar, reversalAt, reversalDirection = nil, nil, nil, ""
	}
	benchmark, excess, benchmarkIssue := "", "", "target_return_missing"
	var targetReturn *big.Rat
	if startValue != nil && endValue != nil {
		targetReturn = new(big.Rat).Sub(new(big.Rat).Quo(endValue, startValue), big.NewRat(1, 1))
		btc, issue, err := store.benchmarkReturn(ctx, task, asOf)
		if err != nil {
			return TrackResult{}, err
		}
		benchmarkIssue = issue
		if btc != nil {
			benchmark = btc.FloatString(12)
			excess = new(big.Rat).Sub(targetReturn, btc).FloatString(12)
		}
	}
	sector, err := store.evaluateSectorTrack(ctx, task, asOf, targetReturn)
	if err != nil {
		return TrackResult{}, err
	}
	return TrackResult{
		Horizon: task.Horizon, Due: task.Due, MeasuredAt: &asOf, Status: status, StartPrice: start, EndPrice: end,
		Return: returns, Benchmark: benchmark, Excess: excess, MFE: mfe, MAE: mae, Covered: covered, Expected: expected,
		PathVersion: 1, MFEBar: highBar, MAEBar: lowBar, ReversalAt: reversalAt, ReversalDirection: reversalDirection,
		ReturnIssue: returnIssue, PathIssue: pathIssue, BenchmarkIssue: benchmarkIssue, SectorBenchmark: sector, DelistedAt: delistedAt,
	}, nil
}

func trackReturnIssue(start, end *big.Rat, startErr, endErr error) string {
	switch {
	case errors.Is(startErr, ErrArchiveUnavailable) || errors.Is(endErr, ErrArchiveUnavailable):
		return "archive_unavailable"
	case start == nil && end == nil:
		return "both_missing"
	case start == nil:
		return "anchor_missing"
	case end == nil:
		return "endpoint_missing"
	default:
		return ""
	}
}

func (store *Store) benchmarkReturn(ctx context.Context, task TrackTask, asOf int64) (*big.Rat, string, error) {
	var instrument int64
	err := store.db.QueryRowContext(ctx, `SELECT btc.id FROM instrument base JOIN instrument btc ON btc.venue_id=base.venue_id AND btc.kind=base.kind AND btc.symbol='BTCUSDT' WHERE base.id=?`, task.Instrument).Scan(&instrument)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "market_missing", nil
	}
	if err != nil {
		return nil, "", err
	}
	start, _, err := store.trackClose(ctx, instrument, task.From, task.SignalAvailableAt)
	if errors.Is(err, ErrArchiveUnavailable) {
		return nil, "archive_unavailable", nil
	}
	if err != nil {
		return nil, "", err
	}
	if start == nil {
		return nil, "anchor_missing", nil
	}
	end, _, err := store.trackClose(ctx, instrument, task.Due, asOf)
	if errors.Is(err, ErrArchiveUnavailable) {
		return nil, "archive_unavailable", nil
	}
	if err != nil {
		return nil, "", err
	}
	if end == nil {
		return nil, "endpoint_missing", nil
	}
	return new(big.Rat).Sub(new(big.Rat).Quo(end, start), big.NewRat(1, 1)), "", nil
}

func (store *Store) trackClose(ctx context.Context, id, cutoff, asOf int64) (*big.Rat, string, error) {
	rows, err := store.BarsAsOf(ctx, id, 60000, cutoff-60000, cutoff, asOf)
	if err != nil {
		return nil, "", err
	}
	value := trackClosingBar(rows, cutoff)
	if value == nil {
		return nil, "", nil
	}
	return value, rows[len(rows)-1].Close, nil
}

func trackClosingBar(rows []market.Bar, cutoff int64) *big.Rat {
	if len(rows) == 0 {
		return nil
	}
	last := rows[len(rows)-1]
	if !last.Closed || last.OpenAt != cutoff-time.Minute.Milliseconds() {
		return nil
	}
	value, ok := new(big.Rat).SetString(last.Close)
	if !ok || value.Sign() <= 0 {
		return nil
	}
	return value
}

func trackRatio(value, start *big.Rat) string {
	return new(big.Rat).Sub(new(big.Rat).Quo(value, start), big.NewRat(1, 1)).FloatString(12)
}

func (store *Store) StrategyTracks(ctx context.Context, id int64) ([]TrackResult, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT t.horizon_ms,t.due_at,r.measured_at,COALESCE(r.status,'pending'),COALESCE(r.start_price,''),COALESCE(r.end_price,''),
		COALESCE(r.return_ratio,''),COALESCE(r.mfe,''),COALESCE(r.mae,''),COALESCE(r.covered_bars,0),COALESCE(r.expected_bars,t.horizon_ms/60000),COALESCE(r.benchmark_return,''),COALESCE(r.excess_return,''),
		COALESCE(r.path_version,0),r.mfe_bar_open_at,r.mae_bar_open_at,r.reversal_at,COALESCE(r.reversal_direction,''),
		COALESCE(r.return_issue,''),COALESCE(r.path_issue,''),COALESCE(r.benchmark_issue,''),x.retry_at,r.sector_benchmark,r.settled_at,r.delisted_at
		FROM strategy_track t LEFT JOIN strategy_track_result r ON (r.signal_id,r.horizon_ms)=(t.signal_id,t.horizon_ms)
		LEFT JOIN strategy_track_retry x ON (x.signal_id,x.horizon_ms)=(t.signal_id,t.horizon_ms) WHERE t.signal_id=? ORDER BY t.horizon_ms`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TrackResult, 0)
	for rows.Next() {
		var track TrackResult
		var sector sql.NullString
		if err := rows.Scan(&track.Horizon, &track.Due, &track.MeasuredAt, &track.Status, &track.StartPrice, &track.EndPrice, &track.Return, &track.MFE, &track.MAE, &track.Covered, &track.Expected, &track.Benchmark, &track.Excess, &track.PathVersion, &track.MFEBar, &track.MAEBar, &track.ReversalAt, &track.ReversalDirection, &track.ReturnIssue, &track.PathIssue, &track.BenchmarkIssue, &track.RetryAt, &sector, &track.SettledAt, &track.DelistedAt); err != nil {
			return nil, err
		}
		if sector.Valid {
			if err := json.Unmarshal([]byte(sector.String), &track.SectorBenchmark); err != nil {
				return nil, err
			}
		}
		result = append(result, track)
	}
	return result, rows.Err()
}
