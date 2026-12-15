package storage

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"talon/internal/market"
)

func anomalyAlertSeverity(candidate market.AnomalyCandidate) int {
	if candidate.Threshold > 0 && math.Abs(candidate.Value) >= 2*candidate.Threshold {
		return 1
	}
	return 2
}

func recordAnomalyAlert(ctx context.Context, tx *sql.Tx, trigger int64, candidate market.AnomalyCandidate, severity int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO anomaly_station_alert(episode_id,trigger_event_id,severity,observed_at,available_at,value,baseline,threshold)
		SELECT m.episode_id,m.event_id,?2,?3,?4,?5,?6,?7 FROM anomaly_episode_member m WHERE m.event_id=?1
		AND NOT EXISTS(SELECT 1 FROM anomaly_station_alert a WHERE a.episode_id=m.episode_id AND a.severity<=?2)
		ON CONFLICT(episode_id,severity) DO NOTHING`, trigger, severity, candidate.ObservedAt, candidate.AvailableAt, candidate.Value, candidate.Baseline, candidate.Threshold)
	return err
}

func upgradeAnomalyAlert(ctx context.Context, tx *sql.Tx, instrument int64, candidate market.AnomalyCandidate) error {
	var trigger int64
	var triggerValue float64
	err := tx.QueryRowContext(ctx, `SELECT id,value FROM anomaly_event WHERE instrument_id=? AND kind=? AND phase='triggered' AND observed_at<?
		ORDER BY observed_at DESC LIMIT 1`, instrument, candidate.Kind, candidate.ObservedAt).Scan(&trigger, &triggerValue)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if (triggerValue < 0) != (candidate.Value < 0) {
		return nil
	}
	var eligible bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM anomaly_episode_member m
		JOIN anomaly_station_alert a ON a.episode_id=m.episode_id AND a.severity=2 WHERE m.event_id=?)`, trigger).Scan(&eligible)
	if err != nil || !eligible {
		return err
	}
	return recordAnomalyAlert(ctx, tx, trigger, candidate, 1)
}

type AnomalyStationAlert struct {
	ID             string      `json:"id"`
	EpisodeID      string      `json:"episode_id"`
	TriggerEventID string      `json:"trigger_event_id"`
	AssetID        string      `json:"asset_id"`
	InstrumentID   string      `json:"instrument_id"`
	Market         market.Kind `json:"market"`
	Symbol         string      `json:"symbol"`
	Kind           string      `json:"kind"`
	Direction      string      `json:"direction"`
	Severity       string      `json:"severity"`
	Condition      string      `json:"condition_state"`
	ObservedAt     int64       `json:"observed_at"`
	AvailableAt    int64       `json:"available_at"`
	AcknowledgedAt *int64      `json:"acknowledged_at"`
	Value          float64     `json:"value"`
	Baseline       float64     `json:"baseline"`
	Threshold      float64     `json:"threshold"`
}

func (store *Store) AnomalyAlertPage(ctx context.Context, before int64, limit int) ([]AnomalyStationAlert, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT a.id,a.episode_id,a.trigger_event_id,p.asset_id,i.id,i.kind,i.symbol,e.kind,p.direction,'P'||a.severity,
		CASE WHEN NOT EXISTS(SELECT 1 FROM anomaly_episode_member m JOIN anomaly_event trigger ON trigger.id=m.event_id
			WHERE m.episode_id=p.id AND trigger.phase='triggered' AND NOT EXISTS(SELECT 1 FROM anomaly_event r
			WHERE r.instrument_id=trigger.instrument_id AND r.kind=trigger.kind AND r.phase='recovered' AND r.observed_at>trigger.observed_at))
		THEN 'recovered' ELSE 'active' END,a.observed_at,a.available_at,a.acknowledged_at,a.value,a.baseline,a.threshold
		FROM anomaly_station_alert a JOIN anomaly_episode p ON p.id=a.episode_id JOIN anomaly_event e ON e.id=a.trigger_event_id
		JOIN instrument i ON i.id=e.instrument_id WHERE (?1=0 OR a.id<?1) ORDER BY a.id DESC LIMIT ?2`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]AnomalyStationAlert, 0)
	for rows.Next() {
		var alert AnomalyStationAlert
		if err := rows.Scan(&alert.ID, &alert.EpisodeID, &alert.TriggerEventID, &alert.AssetID, &alert.InstrumentID, &alert.Market, &alert.Symbol,
			&alert.Kind, &alert.Direction, &alert.Severity, &alert.Condition, &alert.ObservedAt, &alert.AvailableAt, &alert.AcknowledgedAt, &alert.Value, &alert.Baseline, &alert.Threshold); err != nil {
			return nil, err
		}
		result = append(result, alert)
	}
	return result, rows.Err()
}

func (store *Store) AcknowledgeAnomalyAlert(ctx context.Context, id, now int64) (int64, error) {
	var acknowledged int64
	err := store.db.QueryRowContext(ctx, `UPDATE anomaly_station_alert SET acknowledged_at=COALESCE(acknowledged_at,?)
		WHERE id=? RETURNING acknowledged_at`, now, id).Scan(&acknowledged)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return acknowledged, err
}
