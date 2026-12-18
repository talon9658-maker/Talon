package storage

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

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
	Severity       string      `json:"severity"`
	UpgradedAt     *int64      `json:"upgraded_at"`
}

type StrategyAlertAction struct {
	Action   string
	Until    int64
	Revision int
}

type StrategyAlertActionRecord struct {
	ID         string `json:"id"`
	Action     string `json:"action"`
	Revision   int    `json:"revision"`
	OccurredAt *int64 `json:"occurred_at"`
	Until      *int64 `json:"until"`
}

const strategyAlertSelect = `SELECT a.id,s.id,r.id,r.name,s.version,i.id,i.symbol,i.kind,s.cutoff_at,a.created_at,
	CASE WHEN s.recovered_at IS NULL THEN 'active' ELSE 'recovered' END,s.recovered_at,
	a.acknowledged_at,a.ignored_at,a.resolved_at,a.muted_until,a.revision,'P'||a.severity,a.upgraded_at
	FROM strategy_alert a JOIN strategy_signal s ON s.id=a.signal_id
	JOIN strategy_rule r ON r.id=s.rule_id JOIN instrument i ON i.id=s.instrument_id`

func scanStrategyAlert(row rowScanner) (StrategyAlert, error) {
	var alert StrategyAlert
	err := row.Scan(&alert.ID, &alert.SignalID, &alert.RuleID, &alert.Name, &alert.Version, &alert.InstrumentID, &alert.Symbol, &alert.Market,
		&alert.CutoffAt, &alert.CreatedAt, &alert.ConditionState, &alert.RecoveredAt, &alert.AcknowledgedAt, &alert.IgnoredAt, &alert.ResolvedAt, &alert.MutedUntil, &alert.Revision, &alert.Severity, &alert.UpgradedAt)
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

func (store *Store) StrategyAlert(ctx context.Context, id int64) (StrategyAlert, error) {
	return scanStrategyAlert(store.db.QueryRowContext(ctx, strategyAlertSelect+` WHERE a.id=?`, id))
}

func (store *Store) StrategyAlertActions(ctx context.Context, id, before int64, limit int) ([]StrategyAlertActionRecord, error) {
	if _, err := store.StrategyAlert(ctx, id); err != nil {
		return nil, err
	}
	rows, err := store.db.QueryContext(ctx, `SELECT id,action,revision,occurred_at,until FROM strategy_alert_action_history WHERE alert_id=? AND (?=0 OR id<?) ORDER BY id DESC LIMIT ?`, id, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StrategyAlertActionRecord, 0)
	for rows.Next() {
		var record StrategyAlertActionRecord
		var recordID int64
		if err := rows.Scan(&recordID, &record.Action, &record.Revision, &record.OccurredAt, &record.Until); err != nil {
			return nil, err
		}
		record.ID = strconv.FormatInt(recordID, 10)
		result = append(result, record)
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
			if _, err := tx.ExecContext(ctx, `UPDATE strategy_outbox SET suppressed_at=? WHERE signal_id=? AND delivered_at IS NULL AND suppressed_at IS NULL AND expires_at>=?`, now, alert.SignalID, now); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE strategy_external SET status='muted',last_status='alert_muted'
				WHERE signal_id=? AND status='pending' AND expires_at>?`, alert.SignalID, now); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE strategy_external SET retry_suppressed=1,last_status='alert_muted' WHERE signal_id=? AND status='sending' AND retry_suppressed=0`, alert.SignalID); err != nil {
				return err
			}
		default:
			return errors.New("unknown strategy alert action")
		}
		_, err = tx.ExecContext(ctx, `UPDATE strategy_alert SET acknowledged_at=?,ignored_at=?,resolved_at=?,muted_until=?,revision=revision+1 WHERE id=?`,
			alert.AcknowledgedAt, alert.IgnoredAt, alert.ResolvedAt, alert.MutedUntil, id)
		alert.Revision++
		if err == nil {
			var until any
			if change.Action == "mute" {
				until = change.Until
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO strategy_alert_action_history(alert_id,action,revision,occurred_at,until) VALUES(?,?,?,?,?)`, id, change.Action, alert.Revision, now, until)
		}
		return err
	})
	return alert, err
}
