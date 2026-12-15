package storage

import (
	"context"
	"database/sql"
	"errors"

	"talon/internal/market"
)

type StrategyAlert struct {
	ID             string      `json:"id"`
	SignalID       string      `json:"signal_id"`
	RuleID         string      `json:"rule_id"`
	Name           string      `json:"name"`
	Version        int         `json:"version"`
	InstrumentID   string      `json:"instrument_id"`
	Symbol         string      `json:"symbol"`
	Market         market.Kind `json:"market"`
	CutoffAt       int64       `json:"cutoff_at"`
	CreatedAt      int64       `json:"created_at"`
	ConditionState string      `json:"condition_state"`
	RecoveredAt    *int64      `json:"recovered_at"`
	AcknowledgedAt *int64      `json:"acknowledged_at"`
	IgnoredAt      *int64      `json:"ignored_at"`
	ResolvedAt     *int64      `json:"resolved_at"`
	MutedUntil     *int64      `json:"muted_until"`
	Revision       int         `json:"revision"`
}

type StrategyAlertAction struct {
	Action   string
	Until    int64
	Revision int
}

const strategyAlertSelect = `SELECT a.id,s.id,r.id,r.name,s.version,i.id,i.symbol,i.kind,s.cutoff_at,a.created_at,
	CASE WHEN s.recovered_at IS NULL THEN 'active' ELSE 'recovered' END,s.recovered_at,
	a.acknowledged_at,a.ignored_at,a.resolved_at,a.muted_until,a.revision
	FROM strategy_alert a JOIN strategy_signal s ON s.id=a.signal_id
	JOIN strategy_rule r ON r.id=s.rule_id JOIN instrument i ON i.id=s.instrument_id`

func scanStrategyAlert(row rowScanner) (StrategyAlert, error) {
	var alert StrategyAlert
	err := row.Scan(&alert.ID, &alert.SignalID, &alert.RuleID, &alert.Name, &alert.Version, &alert.InstrumentID, &alert.Symbol, &alert.Market,
		&alert.CutoffAt, &alert.CreatedAt, &alert.ConditionState, &alert.RecoveredAt, &alert.AcknowledgedAt, &alert.IgnoredAt, &alert.ResolvedAt, &alert.MutedUntil, &alert.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return alert, ErrNotFound
	}
	return alert, err
}

func (store *Store) StrategyAlertPage(ctx context.Context, before int64, limit int) ([]StrategyAlert, error) {
	rows, err := store.db.QueryContext(ctx, strategyAlertSelect+` WHERE (?1=0 OR a.id<?1) ORDER BY a.id DESC LIMIT ?2`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StrategyAlert, 0)
	for rows.Next() {
		alert, err := scanStrategyAlert(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, alert)
	}
	return result, rows.Err()
}

func (store *Store) ApplyStrategyAlertAction(ctx context.Context, id int64, change StrategyAlertAction, now int64) (StrategyAlert, error) {
	var alert StrategyAlert
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		var err error
		alert, err = scanStrategyAlert(tx.QueryRowContext(ctx, strategyAlertSelect+` WHERE a.id=?`, id))
		if err != nil {
			return err
		}
		if alert.Revision != change.Revision {
			return ErrConflict
		}
		switch change.Action {
		case "ack":
			if alert.AcknowledgedAt != nil {
				return nil
			}
			alert.AcknowledgedAt = &now
		case "ignore":
			if alert.IgnoredAt != nil {
				return nil
			}
			alert.IgnoredAt = &now
		case "resolve":
			if alert.ResolvedAt != nil {
				return nil
			}
			alert.ResolvedAt = &now
		case "mute":
			if alert.MutedUntil != nil && *alert.MutedUntil == change.Until {
				return nil
			}
			alert.MutedUntil = &change.Until
			if _, err := tx.ExecContext(ctx, `UPDATE strategy_external SET status='muted',last_status='alert_muted'
				WHERE signal_id=? AND status='pending' AND expires_at>?`, alert.SignalID, now); err != nil {
				return err
			}
		default:
			return errors.New("unknown strategy alert action")
		}
		_, err = tx.ExecContext(ctx, `UPDATE strategy_alert SET acknowledged_at=?,ignored_at=?,resolved_at=?,muted_until=?,revision=revision+1 WHERE id=?`,
			alert.AcknowledgedAt, alert.IgnoredAt, alert.ResolvedAt, alert.MutedUntil, id)
		alert.Revision++
		return err
	})
	return alert, err
}
