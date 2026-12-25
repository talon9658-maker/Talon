package storage

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"talon/internal/market"
)

func (store *Store) SamplingProgress(ctx context.Context, id, asOf int64, spot *market.SpotRadar) error {
	const step = int64(time.Hour / time.Millisecond)
	end := asOf - asOf%step
	history, err := store.TradeAmountHistory(ctx, id, end, asOf)
	if err != nil {
		return err
	}
	spot.BaselineHours, spot.BaselineTrades, spot.BaselineGapHour = 0, 0, 0
	spot.BaselineWindowHours = len(history)
	for i := len(history) - 1; i >= 0; i-- {
		end -= step
		if history[i].OpenAt != end {
			spot.BaselineGapHour = end
			break
		}
		spot.BaselineHours++
		spot.BaselineTrades += history[i].Count
	}
	if spot.BaselineHours < 24 && spot.BaselineGapHour == 0 {
		spot.BaselineGapHour = asOf - asOf%step - int64(spot.BaselineHours+1)*step
	}
	spot.SampledAt = asOf
	return store.db.QueryRowContext(ctx, `SELECT coalesce(max(open_at),0),coalesce(max(CASE WHEN status='GAP' THEN open_at END),0),
  coalesce(sum(CASE WHEN instr(payload,'"recovered":')>0 THEN CAST(json_extract(payload,'$.recovered') AS BIGINT) END),0)
  FROM trade_minute WHERE instrument_id=? AND open_at>=? AND available_at<=?`, id, asOf-72*step, asOf).Scan(&spot.LastMinute, &spot.LastGap, &spot.RecoveredTrades)
}

func (store *Store) PruneTradeAmountHistory(ctx context.Context, now time.Time) error {
	cutoff := now.Truncate(time.Hour).Add(-27 * time.Hour).UnixMilli()
	_, err := store.db.ExecContext(ctx, `DELETE FROM trade_amount_hour WHERE (instrument_id,open_at,formula_version) IN (
		SELECT instrument_id,open_at,formula_version FROM trade_amount_hour WHERE open_at<? ORDER BY open_at LIMIT 2048)`, cutoff)
	return err
}

func (store *Store) TradeAmountHistory(ctx context.Context, id, observed, asOf int64) ([]market.TradeAmountHour, error) {
	end := time.UnixMilli(observed).Truncate(time.Hour).UnixMilli()
	rows, err := store.db.QueryContext(ctx, `SELECT open_at,histogram FROM trade_amount_hour WHERE instrument_id=?
		AND open_at>=? AND open_at<? AND available_at<=? AND formula_version=? ORDER BY open_at`, id, end-(24*time.Hour).Milliseconds(), end, asOf, market.TradeAmountHistogramVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]market.TradeAmountHour, 0, 24)
	for rows.Next() {
		var open int64
		var payload string
		if err := rows.Scan(&open, &payload); err != nil {
			return nil, err
		}
		var item market.TradeAmountHour
		if err := json.Unmarshal([]byte(payload), &item); err != nil {
			return nil, err
		}
		if item.OpenAt != open {
			return nil, errors.New("trade amount histogram timestamp mismatch")
		}
		if err := item.Validate(); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
