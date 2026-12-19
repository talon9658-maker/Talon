package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"talon/internal/market"
)

func (store *Store) ApplyAnomalies(ctx context.Context, id int64, candidates []market.AnomalyCandidate) error {
	if len(candidates) == 0 {
		return nil
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		for _, candidate := range candidates {
			if err := applyAnomaly(ctx, tx, id, candidate, store.depth); err != nil {
				return err
			}
		}
		return nil
	})
}

func (store *Store) ApplyMarketAnomalies(ctx context.Context, batch map[int64][]market.AnomalyCandidate) error {
	if len(batch) == 0 {
		return nil
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		for id, candidates := range batch {
			for _, candidate := range candidates {
				if err := applyAnomaly(ctx, tx, id, candidate, store.depth); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func applyAnomaly(ctx context.Context, tx *sql.Tx, id int64, candidate market.AnomalyCandidate, depth *market.DepthCache) error {
	var last, cooldown int64
	var streak int
	var open bool
	err := tx.QueryRowContext(ctx, `SELECT last_at,streak,open_event,cooldown_until FROM anomaly_state WHERE instrument_id=? AND kind=?`, id, candidate.Kind).Scan(&last, &streak, &open, &cooldown)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !candidate.Active && !open && streak == 0 {
		return nil
	}
	if candidate.ObservedAt <= last {
		return nil
	}
	phase := ""
	if candidate.Recovered && open {
		open = false
		phase = "recovered"
	}
	continuity := int64(2 * time.Minute / time.Millisecond)
	if candidate.Kind == "price_up" || candidate.Kind == "price_down" || candidate.Kind == "volume_spike" || candidate.Kind == "scan_price_up" || candidate.Kind == "scan_price_down" {
		continuity = int64(time.Minute / time.Millisecond)
	}
	if !candidate.Active || candidate.ObservedAt-last > continuity {
		streak = 0
	}
	if candidate.Active {
		streak = min(2, streak+1)
	}
	if streak == 2 && !open && candidate.ObservedAt >= cooldown {
		phase = "triggered"
		open = true
		cooldown = candidate.ObservedAt + int64(30*time.Minute/time.Millisecond)
	}
	if phase == "" && open && candidate.Active && candidate.ObservedAt-last <= continuity && anomalyAlertSeverity(candidate) == 1 {
		if err := upgradeAnomalyAlert(ctx, tx, id, candidate); err != nil {
			return err
		}
	}
	if phase != "" {
		var eventID int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO anomaly_event(instrument_id,kind,phase,observed_at,available_at,value,baseline,threshold)
			VALUES(?,?,?,?,?,?,?,?) RETURNING id`, id, candidate.Kind, phase, candidate.ObservedAt, candidate.AvailableAt, candidate.Value, candidate.Baseline, candidate.Threshold).Scan(&eventID); err != nil {
			return err
		}
		if err := attachEpisode(ctx, tx, id, eventID, phase, candidate); err != nil {
			return err
		}
		if phase == "triggered" {
			if err := recordAnomalyAlert(ctx, tx, eventID, candidate, anomalyAlertSeverity(candidate)); err != nil {
				return err
			}
			if err := freezeAnomalyAnalysis(ctx, tx, id, eventID, candidate.AvailableAt, depth); err != nil {
				return err
			}
			if err := scheduleAnomalyFollowup(ctx, tx, eventID, candidate.AvailableAt); err != nil {
				return err
			}
			if err := promoteOnAnomaly(ctx, tx, id, candidate.AvailableAt); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO anomaly_state VALUES(?,?,?,?,?,?) ON CONFLICT(instrument_id,kind) DO UPDATE SET
		last_at=excluded.last_at,streak=excluded.streak,open_event=excluded.open_event,cooldown_until=excluded.cooldown_until`, id, candidate.Kind, candidate.ObservedAt, streak, open, cooldown)
	return err
}

type AnomalyEvent struct {
	ID           string      `json:"id"`
	InstrumentID string      `json:"instrument_id"`
	AssetID      string      `json:"asset_id"`
	Market       market.Kind `json:"market"`
	Symbol       string      `json:"symbol"`
	Kind         string      `json:"kind"`
	Phase        string      `json:"phase"`
	ObservedAt   int64       `json:"observed_at"`
	AvailableAt  int64       `json:"available_at"`
	Value        float64     `json:"value"`
	Baseline     float64     `json:"baseline"`
	Threshold    float64     `json:"threshold"`
	RuleVersion  int         `json:"rule_version"`
}

func (store *Store) Anomalies(ctx context.Context, limit int) ([]AnomalyEvent, error) {
	return store.InstrumentAnomalies(ctx, 0, limit)
}

func (store *Store) InstrumentAnomalies(ctx context.Context, instrument int64, limit int) ([]AnomalyEvent, error) {
	query := `SELECT e.id,i.id,i.asset_id,i.kind,i.symbol,e.kind,e.phase,e.observed_at,e.available_at,e.value,e.baseline,e.threshold,e.rule_version
		FROM anomaly_event e JOIN instrument i ON e.instrument_id=i.id`
	var args []any
	if instrument > 0 {
		query += " WHERE e.instrument_id=?"
		args = append(args, instrument)
	}
	rows, err := store.db.QueryContext(ctx, query+" ORDER BY e.id DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]AnomalyEvent, 0)
	for rows.Next() {
		var event AnomalyEvent
		if err := rows.Scan(&event.ID, &event.InstrumentID, &event.AssetID, &event.Market, &event.Symbol, &event.Kind, &event.Phase, &event.ObservedAt, &event.AvailableAt, &event.Value, &event.Baseline, &event.Threshold, &event.RuleVersion); err != nil {
			return nil, err
		}
		result = append(result, event)
	}
	return result, rows.Err()
}
