package storage

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"time"
)

type TrackTask struct{ Signal, Instrument, From, Due, Horizon int64 }

type TrackResult struct {
	Horizon    int64  `json:"horizon_ms"`
	Due        int64  `json:"due_at"`
	MeasuredAt *int64 `json:"measured_at"`
	Status     string `json:"status"`
	StartPrice string `json:"start_price"`
	EndPrice   string `json:"end_price"`
	Return     string `json:"return_ratio"`
	Benchmark  string `json:"benchmark_return"`
	Excess     string `json:"excess_return"`
	MFE        string `json:"mfe"`
	MAE        string `json:"mae"`
	Covered    int    `json:"covered_bars"`
	Expected   int    `json:"expected_bars"`
}

func (store *Store) DueTracks(ctx context.Context, now int64, limit int) ([]TrackTask, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT t.signal_id,s.instrument_id,s.cutoff_at,t.due_at,t.horizon_ms
		FROM strategy_track t JOIN strategy_signal s ON s.id=t.signal_id LEFT JOIN strategy_track_result r ON (r.signal_id,r.horizon_ms)=(t.signal_id,t.horizon_ms)
		WHERE t.due_at<=? AND r.signal_id IS NULL ORDER BY t.due_at,t.signal_id LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TrackTask, 0)
	for rows.Next() {
		var task TrackTask
		if err := rows.Scan(&task.Signal, &task.Instrument, &task.From, &task.Due, &task.Horizon); err != nil {
			return nil, err
		}
		result = append(result, task)
	}
	return result, rows.Err()
}

func (store *Store) FinishTrack(ctx context.Context, task TrackTask, asOf int64) error {
	const minute = int64(time.Minute / time.Millisecond)
	if asOf < task.Due || task.Due <= task.From || task.From%minute != 0 || task.Due%minute != 0 {
		return nil
	}
	rows, err := store.BarsAsOf(ctx, task.Instrument, minute, task.From-minute, task.Due, asOf)
	if err != nil {
		return err
	}
	status, start, end, returns, mfe, mae := "missing", "", "", "", "", ""
	var high, low, startValue, endValue *big.Rat
	covered, expected := 0, int((task.Due-task.From)/minute)
	for _, bar := range rows {
		if !bar.Closed {
			continue
		}
		if bar.OpenAt == task.From-minute {
			if value, ok := new(big.Rat).SetString(bar.Close); ok && value.Sign() > 0 {
				startValue, start = value, bar.Close
			}
			continue
		}
		upper, uok := new(big.Rat).SetString(bar.High)
		lower, lok := new(big.Rat).SetString(bar.Low)
		if !uok || !lok || upper.Sign() <= 0 || lower.Sign() <= 0 {
			continue
		}
		covered++
		if high == nil || upper.Cmp(high) > 0 {
			high = upper
		}
		if low == nil || lower.Cmp(low) < 0 {
			low = lower
		}
		if bar.OpenAt == task.Due-minute {
			if value, ok := new(big.Rat).SetString(bar.Close); ok && value.Sign() > 0 {
				endValue, end = value, bar.Close
			}
		}
	}
	if startValue != nil && endValue != nil {
		status = "partial"
		returns = trackRatio(endValue, startValue)
		if covered == expected && high != nil && low != nil {
			status = "covered"
			if high.Cmp(startValue) < 0 {
				high = startValue
			}
			if low.Cmp(startValue) > 0 {
				low = startValue
			}
			mfe, mae = trackRatio(high, startValue), trackRatio(low, startValue)
		}
	}
	benchmark, excess := "", ""
	if startValue != nil && endValue != nil {
		btc, err := store.benchmarkReturn(ctx, task, asOf)
		if err != nil {
			return err
		}
		if btc != nil {
			benchmark = btc.FloatString(12)
			value := new(big.Rat).Sub(new(big.Rat).Quo(endValue, startValue), big.NewRat(1, 1))
			excess = value.Sub(value, btc).FloatString(12)
		}
	}
	_, err = store.db.ExecContext(ctx, `INSERT INTO strategy_track_result(signal_id,horizon_ms,measured_at,status,start_price,end_price,return_ratio,mfe,mae,covered_bars,expected_bars,benchmark_return,excess_return) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, task.Signal, task.Horizon, asOf, status, start, end, returns, mfe, mae, covered, expected, benchmark, excess)
	return err
}

func (store *Store) benchmarkReturn(ctx context.Context, task TrackTask, asOf int64) (*big.Rat, error) {
	const minute = int64(60000)
	var instrument int64
	err := store.db.QueryRowContext(ctx, `SELECT btc.id FROM instrument base JOIN instrument btc ON btc.venue_id=base.venue_id AND btc.kind=base.kind AND btc.symbol='BTCUSDT' WHERE base.id=?`, task.Instrument).Scan(&instrument)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	closeAt := func(cutoff int64) (*big.Rat, error) {
		rows, err := store.BarsAsOf(ctx, instrument, minute, cutoff-minute, cutoff, asOf)
		if err != nil {
			return nil, err
		}
		if len(rows) != 1 || !rows[0].Closed {
			return nil, nil
		}
		value, ok := new(big.Rat).SetString(rows[0].Close)
		if !ok || value.Sign() <= 0 {
			return nil, nil
		}
		return value, nil
	}
	start, err := closeAt(task.From)
	if err != nil || start == nil {
		return nil, err
	}
	end, err := closeAt(task.Due)
	if err != nil || end == nil {
		return nil, err
	}
	return new(big.Rat).Sub(new(big.Rat).Quo(end, start), big.NewRat(1, 1)), nil
}

func trackRatio(value, start *big.Rat) string {
	return new(big.Rat).Sub(new(big.Rat).Quo(value, start), big.NewRat(1, 1)).FloatString(12)
}

func (store *Store) StrategyTracks(ctx context.Context, id int64) ([]TrackResult, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT t.horizon_ms,t.due_at,r.measured_at,COALESCE(r.status,'pending'),COALESCE(r.start_price,''),COALESCE(r.end_price,''),
		COALESCE(r.return_ratio,''),COALESCE(r.mfe,''),COALESCE(r.mae,''),COALESCE(r.covered_bars,0),COALESCE(r.expected_bars,t.horizon_ms/60000),COALESCE(r.benchmark_return,''),COALESCE(r.excess_return,'')
		FROM strategy_track t LEFT JOIN strategy_track_result r ON (r.signal_id,r.horizon_ms)=(t.signal_id,t.horizon_ms) WHERE t.signal_id=? ORDER BY t.horizon_ms`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TrackResult, 0)
	for rows.Next() {
		var track TrackResult
		if err := rows.Scan(&track.Horizon, &track.Due, &track.MeasuredAt, &track.Status, &track.StartPrice, &track.EndPrice, &track.Return, &track.MFE, &track.MAE, &track.Covered, &track.Expected, &track.Benchmark, &track.Excess); err != nil {
			return nil, err
		}
		result = append(result, track)
	}
	return result, rows.Err()
}
