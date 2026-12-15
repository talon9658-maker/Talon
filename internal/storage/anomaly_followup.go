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

const (
	followupMinute = int64(time.Minute / time.Millisecond)
	followupDay    = 24 * 60 * followupMinute
)

type AnomalyFollowup struct {
	Status        string            `json:"status"`
	From          int64             `json:"from,omitempty"`
	To            int64             `json:"to,omitempty"`
	AsOf          int64             `json:"as_of,omitempty"`
	CapturedAt    int64             `json:"captured_at,omitempty"`
	BarCoverage   int               `json:"bar_coverage"`
	FirstOpen     string            `json:"first_open,omitempty"`
	LastClose     string            `json:"last_close,omitempty"`
	Return        string            `json:"return_ratio,omitempty"`
	TradeCoverage int               `json:"trade_coverage"`
	TradeNet      string            `json:"trade_net,omitempty"`
	LargeNet      string            `json:"large_net,omitempty"`
	ProfileStatus string            `json:"profile_status,omitempty"`
	POC           *float64          `json:"poc,omitempty"`
	W70           *float64          `json:"w70,omitempty"`
	OIAt          int64             `json:"oi_at,omitempty"`
	OIQuantity    string            `json:"oi_quantity,omitempty"`
	FundingAt     int64             `json:"funding_at,omitempty"`
	FundingRate   string            `json:"funding_rate,omitempty"`
	DepthStatus   string            `json:"depth_status,omitempty"`
	Depth         *market.DepthView `json:"depth,omitempty"`
}

func scheduleAnomalyFollowup(ctx context.Context, tx *sql.Tx, event, availableAt int64) error {
	seal := ((availableAt+followupMinute-1)/followupMinute + 6) * followupMinute
	_, err := tx.ExecContext(ctx, `INSERT INTO anomaly_followup(event_id,seal_at)
		SELECT ?,? WHERE (SELECT count(*) FROM anomaly_followup WHERE sample IS NULL)<128
		AND NOT EXISTS(SELECT event_id FROM anomaly_followup LIMIT 1 OFFSET 8191)`, event, seal)
	return err
}

func followupWindow(seal int64) AnomalyFollowup {
	return AnomalyFollowup{From: seal - 6*followupMinute, To: seal - followupMinute, AsOf: seal}
}

func (store *Store) AnomalyFollowup(ctx context.Context, event, asOf int64) (AnomalyFollowup, error) {
	var seal sql.NullInt64
	var sample sql.NullString
	err := store.db.QueryRowContext(ctx, `SELECT f.seal_at,f.sample FROM anomaly_event e LEFT JOIN anomaly_followup f ON f.event_id=e.id
		WHERE e.id=? AND e.phase='triggered'`, event).Scan(&seal, &sample)
	if errors.Is(err, sql.ErrNoRows) {
		return AnomalyFollowup{}, ErrNotFound
	}
	if err != nil {
		return AnomalyFollowup{}, err
	}
	if !seal.Valid {
		return AnomalyFollowup{Status: "not_recorded"}, nil
	}
	result := followupWindow(seal.Int64)
	if sample.Valid {
		err := json.Unmarshal([]byte(sample.String), &result)
		return result, err
	}
	result.Status = "pending"
	if asOf >= result.AsOf+followupDay {
		result.Status = "not_recorded"
	} else if asOf >= result.AsOf {
		result.Status = "awaiting_capture"
	}
	return result, nil
}

func (store *Store) CaptureAnomalyFollowups(ctx context.Context, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	operation, cancel, start := store.BeginOptionalResearch(ctx)
	if !start {
		return nil
	}
	defer cancel()
	return store.captureAnomalyFollowups(operation, now)
}

func (store *Store) captureAnomalyFollowups(ctx context.Context, now time.Time) error {
	stamp := now.UnixMilli()
	type task struct{ event, instrument, seal int64 }
	rows, err := store.db.QueryContext(ctx, `SELECT f.event_id,e.instrument_id,f.seal_at FROM anomaly_followup f
		JOIN anomaly_event e ON e.id=f.event_id WHERE f.sample IS NULL AND f.seal_at<=? AND f.seal_at>? ORDER BY f.seal_at,f.event_id LIMIT 12`, stamp, stamp-followupDay)
	if err != nil {
		return err
	}
	var tasks []task
	for rows.Next() {
		var row task
		if err := rows.Scan(&row.event, &row.instrument, &row.seal); err != nil {
			return errors.Join(err, rows.Close())
		}
		tasks = append(tasks, row)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(tasks) == 0 {
		return nil
	}
	allowed, err := store.OptionalHistoryAllowed(ctx)
	if err != nil || !allowed {
		return err
	}
	var failures error
	for _, row := range tasks {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		if err := store.sealAnomalyFollowup(ctx, row.event, row.instrument, row.seal, stamp); err != nil {
			failures = errors.Join(failures, err)
		}
	}
	return failures
}

func (store *Store) PruneAnomalyFollowups(ctx context.Context, now time.Time) error {
	stamp := now.UnixMilli()
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM anomaly_followup WHERE event_id IN (
			SELECT event_id FROM anomaly_followup WHERE sample IS NULL AND seal_at<=? ORDER BY seal_at LIMIT 128)`, stamp-followupDay); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM anomaly_followup WHERE event_id IN (
			SELECT event_id FROM anomaly_followup WHERE seal_at<=? ORDER BY seal_at LIMIT 2048)`, stamp-30*followupDay); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM anomaly_followup WHERE event_id IN (
			SELECT event_id FROM anomaly_followup WHERE sample IS NOT NULL ORDER BY seal_at DESC,event_id DESC LIMIT 1024 OFFSET 8000)`)
		return err
	})
}

func (store *Store) sealAnomalyFollowup(ctx context.Context, event, instrument, seal, stamp int64) error {
	result := followupWindow(seal)
	result.Status, result.CapturedAt = "sealed", stamp
	if store.depth != nil && stamp-seal <= 15000 {
		view := store.depth.Get(instrument, stamp)
		if view.Status == "OK" && view.ObservedAt >= result.To && view.ObservedAt <= view.AvailableAt && view.AvailableAt <= stamp {
			result.DepthStatus, result.Depth = "OK", &view
		}
	}
	if result.Depth == nil {
		result.DepthStatus = "UNAVAILABLE"
	}
	bars, err := store.BarsAsOf(ctx, instrument, followupMinute, result.From, result.To, seal)
	if err != nil {
		return err
	}
	for _, bar := range bars {
		if !bar.Closed || bar.AvailableAt > seal || bar.Validate(followupMinute) != nil {
			continue
		}
		result.BarCoverage++
		if bar.OpenAt == result.From {
			result.FirstOpen = bar.Open
		}
		if bar.OpenAt == result.To-followupMinute {
			result.LastClose = bar.Close
		}
	}
	if result.BarCoverage == 5 && result.FirstOpen != "" && result.LastClose != "" {
		first, _ := new(big.Rat).SetString(result.FirstOpen)
		last, _ := new(big.Rat).SetString(result.LastClose)
		result.Return = trackRatio(last, first)
	}
	trades, err := store.TradeMinutes(ctx, instrument, result.From, result.To, seal)
	if err != nil {
		return err
	}
	window := market.SummarizeTrades(trades, result.From, result.To)
	result.TradeCoverage, result.TradeNet, result.LargeNet = window.Complete, window.Net, window.LargeNet
	result.ProfileStatus, result.POC, result.W70 = window.ProfileStatus, window.POC, window.W70
	var observed, fundingAt int64
	var quantity, funding string
	err = store.db.QueryRowContext(ctx, `SELECT observed_at,open_interest,funding_observed_at,funding_rate FROM derivative_sample
		WHERE instrument_id=? AND observed_at>=? AND observed_at<=? AND available_at<=? ORDER BY observed_at DESC LIMIT 1`, instrument, result.To-3*followupMinute, result.To, seal).Scan(&observed, &quantity, &fundingAt, &funding)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if quantity != "" {
		result.OIAt, result.OIQuantity = observed, quantity
	}
	if funding != "" && fundingAt >= result.To-3*followupMinute && fundingAt <= result.To {
		result.FundingAt, result.FundingRate = fundingAt, funding
	}
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = store.db.ExecContext(ctx, `UPDATE anomaly_followup SET sample=? WHERE event_id=? AND sample IS NULL`, string(body), event)
	return err
}
