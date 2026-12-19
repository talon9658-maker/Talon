package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"talon/internal/market"
	"time"
)

type AnomalyAnalysis struct {
	Event         AnomalyEvent      `json:"event"`
	TradeCoverage int               `json:"trade_coverage"`
	TradeNet      string            `json:"trade_net,omitempty"`
	LargeNet      string            `json:"large_net,omitempty"`
	OIQuantity    string            `json:"oi_quantity,omitempty"`
	FundingRate   string            `json:"funding_rate,omitempty"`
	DepthStatus   string            `json:"depth_status"`
	Depth         *market.DepthView `json:"depth,omitempty"`
}

func freezeAnomalyAnalysis(ctx context.Context, tx *sql.Tx, instrument, event, asOf int64, depth *market.DepthCache) error {
	end := time.UnixMilli(asOf).Truncate(time.Minute).UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT payload FROM trade_minute WHERE instrument_id=? AND open_at>=? AND open_at<? AND available_at<=? ORDER BY open_at`, instrument, end-300000, end, asOf)
	if err != nil {
		return err
	}
	samples := make([]market.TradeMinute, 0, 5)
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			rows.Close()
			return err
		}
		var sample market.TradeMinute
		if err := json.Unmarshal([]byte(payload), &sample); err != nil {
			rows.Close()
			return err
		}
		samples = append(samples, sample)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	window := market.SummarizeTrades(samples, end-300000, end)
	var quantity, funding string
	err = tx.QueryRowContext(ctx, `SELECT open_interest,funding_rate FROM derivative_sample WHERE instrument_id=? AND available_at<=?
		AND observed_at>=? AND funding_observed_at>=? ORDER BY observed_at DESC LIMIT 1`, instrument, asOf, asOf-180000, asOf-180000).Scan(&quantity, &funding)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	status, payload := "UNAVAILABLE", ""
	if depth != nil {
		view := depth.Get(instrument, asOf)
		status = view.Status
		if view.Status == "OK" && view.AvailableAt <= asOf {
			body, err := json.Marshal(view)
			if err != nil {
				return err
			}
			payload = string(body)
		} else if view.Status == "OK" {
			status = "UNAVAILABLE"
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO anomaly_analysis(event_id,checked_at,trade_coverage,trade_net,large_net,oi_quantity,funding_rate,depth_status,depth_json) VALUES(?,?,?,?,?,?,?,?,?)`, event, asOf, window.Complete, window.Net, window.LargeNet, quantity, funding, status, payload)
	return err
}

func (store *Store) AnomalyAnalysis(ctx context.Context, id int64) (AnomalyAnalysis, error) {
	var row AnomalyAnalysis
	var payload string
	event := &row.Event
	err := store.db.QueryRowContext(ctx, `SELECT a.trade_coverage,a.trade_net,a.large_net,a.oi_quantity,a.funding_rate,a.depth_status,a.depth_json,
		e.id,i.id,i.asset_id,i.kind,i.symbol,e.kind,e.phase,e.observed_at,e.available_at,e.value,e.baseline,e.threshold,e.rule_version
		FROM anomaly_analysis a JOIN anomaly_event e ON e.id=a.event_id JOIN instrument i ON i.id=e.instrument_id WHERE a.event_id=?`, id).
		Scan(&row.TradeCoverage, &row.TradeNet, &row.LargeNet, &row.OIQuantity, &row.FundingRate, &row.DepthStatus, &payload,
			&event.ID, &event.InstrumentID, &event.AssetID, &event.Market, &event.Symbol, &event.Kind, &event.Phase, &event.ObservedAt, &event.AvailableAt, &event.Value, &event.Baseline, &event.Threshold, &event.RuleVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return row, ErrNotFound
	}
	if err != nil {
		return row, err
	}
	if payload != "" {
		if err := json.Unmarshal([]byte(payload), &row.Depth); err != nil {
			return row, err
		}
	}
	return row, nil
}
