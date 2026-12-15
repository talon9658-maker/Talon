package storage

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"time"
)

type TrackTask struct{ Signal, Instrument, From, Due, Horizon, SignalAvailableAt int64 }

type TrackResult struct {
	Horizon           int64  `json:"horizon_ms"`
	Due               int64  `json:"due_at"`
	MeasuredAt        *int64 `json:"measured_at"`
	Status            string `json:"status"`
	StartPrice        string `json:"start_price"`
	EndPrice          string `json:"end_price"`
	Return            string `json:"return_ratio"`
	Benchmark         string `json:"benchmark_return"`
	Excess            string `json:"excess_return"`
	MFE               string `json:"mfe"`
	MAE               string `json:"mae"`
	Covered           int    `json:"covered_bars"`
	Expected          int    `json:"expected_bars"`
	PathVersion       int    `json:"path_version"`
	MFEBar            *int64 `json:"mfe_bar_open_at"`
	MAEBar            *int64 `json:"mae_bar_open_at"`
	ReversalAt        *int64 `json:"reversal_at"`
	ReversalDirection string `json:"reversal_direction"`
}

func (store *Store) DueTracks(ctx context.Context, now int64, limit int) ([]TrackTask, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT t.signal_id,s.instrument_id,s.cutoff_at,t.due_at,t.horizon_ms,s.evaluated_at
		FROM strategy_track t JOIN strategy_signal s ON s.id=t.signal_id LEFT JOIN strategy_track_result r ON (r.signal_id,r.horizon_ms)=(t.signal_id,t.horizon_ms)
		WHERE t.due_at<=? AND r.signal_id IS NULL ORDER BY t.due_at,t.signal_id LIMIT ?`, now, limit)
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

func (store *Store) FinishTrack(ctx context.Context, task TrackTask, asOf int64) error {
	const minute = int64(time.Minute / time.Millisecond)
	if asOf < task.Due || task.Due <= task.From || task.From%minute != 0 || task.Due%minute != 0 {
		return nil
	}
	extremaFrom := max(task.From, (task.SignalAvailableAt+minute-1)/minute*minute)
	if extremaFrom >= task.Due {
		extremaFrom = task.Due
	}
	rows, err := store.BarsAsOf(ctx, task.Instrument, minute, min(extremaFrom, task.Due-minute), task.Due, asOf)
	if err != nil {
		return err
	}
	status, start, end, returns, mfe, mae := "missing", "", "", "", "", ""
	startValue, start, err := store.trackClose(ctx, task.Instrument, task.From, task.SignalAvailableAt)
	if err != nil {
		return err
	}
	var high, low, endValue *big.Rat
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
		if bar.OpenAt == task.Due-minute {
			endValue, end = closeValue, bar.Close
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
		if covered == expected && high != nil && low != nil {
			status = "covered"
			if high.Cmp(startValue) <= 0 {
				high, highBar = startValue, nil
			}
			if low.Cmp(startValue) >= 0 {
				low, lowBar = startValue, nil
			}
			mfe, mae = trackRatio(high, startValue), trackRatio(low, startValue)
		}
	}
	if status != "covered" {
		highBar, lowBar, reversalAt, reversalDirection = nil, nil, nil, ""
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
	_, err = store.db.ExecContext(ctx, `INSERT INTO strategy_track_result(signal_id,horizon_ms,measured_at,status,start_price,end_price,return_ratio,mfe,mae,covered_bars,expected_bars,benchmark_return,excess_return,path_version,mfe_bar_open_at,mae_bar_open_at,reversal_at,reversal_direction)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,1,?,?,?,?) ON CONFLICT DO NOTHING`, task.Signal, task.Horizon, asOf, status, start, end, returns, mfe, mae, covered, expected, benchmark, excess, highBar, lowBar, reversalAt, reversalDirection)
	return err
}

func (store *Store) benchmarkReturn(ctx context.Context, task TrackTask, asOf int64) (*big.Rat, error) {
	var instrument int64
	err := store.db.QueryRowContext(ctx, `SELECT btc.id FROM instrument base JOIN instrument btc ON btc.venue_id=base.venue_id AND btc.kind=base.kind AND btc.symbol='BTCUSDT' WHERE base.id=?`, task.Instrument).Scan(&instrument)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	start, _, err := store.trackClose(ctx, instrument, task.From, task.SignalAvailableAt)
	if err != nil || start == nil {
		return nil, err
	}
	end, _, err := store.trackClose(ctx, instrument, task.Due, asOf)
	if err != nil || end == nil {
		return nil, err
	}
	return new(big.Rat).Sub(new(big.Rat).Quo(end, start), big.NewRat(1, 1)), nil
}

func (store *Store) trackClose(ctx context.Context, id, cutoff, asOf int64) (*big.Rat, string, error) {
	rows, err := store.BarsAsOf(ctx, id, 60000, cutoff-60000, cutoff, asOf)
	if err != nil {
		return nil, "", err
	}
	if len(rows) != 1 || !rows[0].Closed {
		return nil, "", nil
	}
	value, ok := new(big.Rat).SetString(rows[0].Close)
	if !ok || value.Sign() <= 0 {
		return nil, "", nil
	}
	return value, rows[0].Close, nil
}

func trackRatio(value, start *big.Rat) string {
	return new(big.Rat).Sub(new(big.Rat).Quo(value, start), big.NewRat(1, 1)).FloatString(12)
}

func (store *Store) StrategyTracks(ctx context.Context, id int64) ([]TrackResult, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT t.horizon_ms,t.due_at,r.measured_at,COALESCE(r.status,'pending'),COALESCE(r.start_price,''),COALESCE(r.end_price,''),
		COALESCE(r.return_ratio,''),COALESCE(r.mfe,''),COALESCE(r.mae,''),COALESCE(r.covered_bars,0),COALESCE(r.expected_bars,t.horizon_ms/60000),COALESCE(r.benchmark_return,''),COALESCE(r.excess_return,''),
		COALESCE(r.path_version,0),r.mfe_bar_open_at,r.mae_bar_open_at,r.reversal_at,COALESCE(r.reversal_direction,'')
		FROM strategy_track t LEFT JOIN strategy_track_result r ON (r.signal_id,r.horizon_ms)=(t.signal_id,t.horizon_ms) WHERE t.signal_id=? ORDER BY t.horizon_ms`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]TrackResult, 0)
	for rows.Next() {
		var track TrackResult
		if err := rows.Scan(&track.Horizon, &track.Due, &track.MeasuredAt, &track.Status, &track.StartPrice, &track.EndPrice, &track.Return, &track.MFE, &track.MAE, &track.Covered, &track.Expected, &track.Benchmark, &track.Excess, &track.PathVersion, &track.MFEBar, &track.MAEBar, &track.ReversalAt, &track.ReversalDirection); err != nil {
			return nil, err
		}
		result = append(result, track)
	}
	return result, rows.Err()
}
