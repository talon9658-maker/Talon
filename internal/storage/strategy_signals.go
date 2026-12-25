package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"talon/internal/market"
	"talon/internal/strategy"
	"time"
)

func (store *Store) RecordStrategyEvaluation(ctx context.Context, rule StrategyRule, instrumentID string, cutoff, calculatedAt, step int64, evidence strategy.Evidence, final *strategy.Evidence) error {
	return store.RecordStrategyEvaluationWithEscalation(ctx, rule, instrumentID, cutoff, calculatedAt, step, evidence, final, nil)
}

func (store *Store) RecordStrategyEvaluationWithEscalation(ctx context.Context, rule StrategyRule, instrumentID string, cutoff, calculatedAt, step int64, evidence strategy.Evidence, final, escalation *strategy.Evidence) error {
	ruleID, err := strconv.ParseInt(rule.ID, 10, 64)
	if err != nil {
		return err
	}
	instrument, err := strconv.ParseInt(instrumentID, 10, 64)
	if err != nil {
		return err
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var currentRevision, currentVersion int
		var mutedUntil int64
		var state string
		if err := tx.QueryRowContext(ctx, `SELECT revision,version,state,muted_until FROM strategy_rule WHERE id=?`, ruleID).Scan(&currentRevision, &currentVersion, &state, &mutedUntil); err != nil {
			return err
		}
		if currentRevision != rule.Revision || currentVersion != rule.Version || state != rule.State || (state != "observation" && state != "enabled") || cutoff < rule.ChangedAt {
			return nil
		}
		var last, cooldown int64
		var open sql.NullInt64
		var streak int
		err := tx.QueryRowContext(ctx, `SELECT cutoff_at,streak,open_signal,cooldown_until FROM strategy_progress WHERE rule_id=? AND version=? AND instrument_id=? AND activation=?`, ruleID, rule.Version, instrument, currentRevision).Scan(&last, &streak, &open, &cooldown)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if evidence.Truth != strategy.True && last == 0 {
			return nil
		}
		if cutoff <= last {
			return nil
		}
		continuous := last > 0 && cutoff-last == step && streak > 0
		if cutoff-last != step || evidence.Truth != strategy.True {
			streak = 0
		}
		if evidence.Truth == strategy.False && open.Valid {
			body, err := json.Marshal(evidence)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE strategy_signal SET recovered_at=?,recovered_cutoff_at=?,recovery_evidence=? WHERE id=? AND recovered_at IS NULL`, calculatedAt, cutoff, string(body), open.Int64); err != nil {
				return err
			}
			open = sql.NullInt64{}
		}
		if evidence.Truth == strategy.True {
			streak = min(streak+1, rule.Tree.ConfirmWindows)
		}
		confirmed := streak == rule.Tree.ConfirmWindows && (final == nil || final.Truth == strategy.True)
		strong := rule.Tree.Escalation != nil && escalation != nil && escalation.Truth == strategy.True
		if confirmed && open.Valid && continuous && strong {
			inserted, err := recordStrategyEscalation(ctx, tx, open.Int64, cutoff, calculatedAt, evidence, final, *escalation)
			if err != nil {
				return err
			}
			if inserted && state == "enabled" {
				if err := store.queueStrategyNotification(ctx, tx, open.Int64, 1, calculatedAt, mutedUntil); err != nil {
					return err
				}
			}
		}
		if confirmed && !open.Valid && cutoff >= cooldown {
			mode := "observation"
			if state == "enabled" {
				mode = "strict"
			}
			frozen := evidence
			if final != nil {
				frozen = strategy.Evidence{Node: "确认窗口及末窗口门槛", Truth: strategy.True, Children: []strategy.Evidence{evidence, *final}}
			}
			body, err := json.Marshal(frozen)
			if err != nil {
				return err
			}
			var signal int64
			if err := tx.QueryRowContext(ctx, `INSERT INTO strategy_signal(rule_id,version,instrument_id,cutoff_at,evaluated_at,mode,evidence)
				VALUES(?,?,?,?,?,?,?) RETURNING id`, ruleID, rule.Version, instrument, cutoff, calculatedAt, mode, string(body)).Scan(&signal); err != nil {
				return err
			}
			open = sql.NullInt64{Int64: signal, Valid: true}
			severity := 2
			if strong {
				if _, err := recordStrategyEscalation(ctx, tx, signal, cutoff, calculatedAt, evidence, final, *escalation); err != nil {
					return err
				}
				severity = 1
			}
			if err := freezeSectorTrack(ctx, tx, signal, instrument, calculatedAt); err != nil {
				return err
			}
			cooldown = cutoff + int64(30*time.Minute/time.Millisecond)
			for _, horizon := range []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 4 * time.Hour, 24 * time.Hour, 3 * 24 * time.Hour, 7 * 24 * time.Hour} {
				if _, err := tx.ExecContext(ctx, `INSERT INTO strategy_track(signal_id,horizon_ms,due_at) VALUES(?,?,?)`, signal, horizon.Milliseconds(), cutoff+horizon.Milliseconds()); err != nil {
					return err
				}
			}
			if mode == "strict" {
				if err := store.queueStrategyNotification(ctx, tx, signal, severity, calculatedAt, mutedUntil); err != nil {
					return err
				}
				if err := promoteOnStrategy(ctx, tx, instrument, calculatedAt); err != nil {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO strategy_progress VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(rule_id,version,instrument_id,activation)
			DO UPDATE SET cutoff_at=excluded.cutoff_at,streak=excluded.streak,open_signal=excluded.open_signal,cooldown_until=excluded.cooldown_until`, ruleID, rule.Version, instrument, currentRevision, cutoff, streak, open, cooldown)
		return err
	})
}

func recordStrategyEscalation(ctx context.Context, tx *sql.Tx, signal, cutoff, calculatedAt int64, root strategy.Evidence, final *strategy.Evidence, escalation strategy.Evidence) (bool, error) {
	frozen := strategy.Evidence{Node: "严重度升级", Truth: strategy.True, Children: []strategy.Evidence{root}}
	if final != nil {
		frozen.Children = append(frozen.Children, *final)
	}
	frozen.Children = append(frozen.Children, escalation)
	body, err := json.Marshal(frozen)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO strategy_signal_escalation(signal_id,cutoff_at,evaluated_at,evidence) VALUES(?,?,?,?) ON CONFLICT(signal_id) DO NOTHING`, signal, cutoff, calculatedAt, string(body))
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (store *Store) queueStrategyNotification(ctx context.Context, tx *sql.Tx, signal int64, severity int, now, mutedUntil int64) error {
	expires := now + (30 * time.Minute).Milliseconds()
	if severity == 1 {
		if _, err := tx.ExecContext(ctx, "UPDATE strategy_outbox SET suppressed_at=? WHERE signal_id=? AND severity=2 AND delivered_at IS NULL AND suppressed_at IS NULL", now, signal); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE strategy_external SET status='muted',last_status='superseded_by_p1' WHERE signal_id=? AND severity=2 AND status='pending'", signal); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE strategy_external SET retry_suppressed=1,last_status='superseded_by_p1' WHERE signal_id=? AND severity=2 AND status='sending' AND retry_suppressed=0", signal); err != nil {
			return err
		}
	}
	var suppressed any
	reason := ""
	if mutedUntil > now {
		suppressed = now
		reason = "strategy_muted"
	}
	var alertMuted bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM strategy_alert WHERE signal_id=? AND muted_until>?)`, signal, now).Scan(&alertMuted); err != nil {
		return err
	}
	if alertMuted {
		suppressed = now
		reason = "alert_muted"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO strategy_outbox(signal_id,channel,created_at,expires_at,suppressed_at,severity) VALUES(?,'station',?,?,?,?)`, signal, now, expires, suppressed, severity); err != nil {
		return err
	}
	return store.queueExternal(ctx, tx, signal, severity, now, expires, reason)
}

func promoteOnStrategy(ctx context.Context, tx *sql.Tx, id, now int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO monitor_demand SELECT i.asset_id,'strategy',3,?1,?2 FROM instrument i WHERE i.id=?3
		AND NOT EXISTS(SELECT 1 FROM monitor_demand d WHERE d.asset_id=i.asset_id AND (d.source='manual' OR d.level>=3 AND (d.expires_at=0 OR d.expires_at>?1)))
		AND NOT EXISTS(SELECT 1 FROM news_monitor_request n WHERE n.asset_id=i.asset_id AND n.requested_at<=?1 AND n.expires_at>?1)
		ON CONFLICT(asset_id,source) DO UPDATE SET requested_at=excluded.requested_at,expires_at=excluded.expires_at
		WHERE monitor_demand.expires_at<=excluded.requested_at`, now, now+int64(2*time.Hour/time.Millisecond), id)
	return err
}

func (store *Store) DeliverStrategyAlerts(ctx context.Context, now int64) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE strategy_outbox SET suppressed_at=? WHERE delivered_at IS NULL AND suppressed_at IS NULL AND EXISTS(
			SELECT 1 FROM strategy_signal s JOIN strategy_rule r ON r.id=s.rule_id WHERE s.id=strategy_outbox.signal_id AND r.muted_until>=strategy_outbox.created_at AND r.muted_until>?)`, now, now)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO strategy_alert(signal_id,created_at,severity)
			SELECT pending.signal_id,?1,MAX(pending.severity) FROM (
				SELECT id,signal_id,severity FROM strategy_outbox
				WHERE delivered_at IS NULL AND suppressed_at IS NULL AND expires_at>=?1 ORDER BY id LIMIT 200
			) pending GROUP BY pending.signal_id
			ON CONFLICT(signal_id) DO UPDATE SET severity=excluded.severity,upgraded_at=?1,revision=strategy_alert.revision+1
			WHERE excluded.severity<strategy_alert.severity`, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO strategy_alert_action_history(alert_id,action,revision,occurred_at)
			SELECT id,'escalate',revision,upgraded_at FROM strategy_alert a WHERE upgraded_at=? AND severity=1
			AND NOT EXISTS(SELECT 1 FROM strategy_alert_action_history h WHERE h.alert_id=a.id AND h.action='escalate' AND h.revision=a.revision)`, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE strategy_outbox SET delivered_at=?1 WHERE id IN (
			SELECT id FROM strategy_outbox WHERE delivered_at IS NULL AND suppressed_at IS NULL AND expires_at>=?1 ORDER BY id LIMIT 200)`, now)
		return err
	})
}

type StrategySignal struct {
	ID               string              `json:"id"`
	RuleID           string              `json:"rule_id"`
	Name             string              `json:"name"`
	Symbol           string              `json:"symbol"`
	InstrumentID     string              `json:"instrument_id"`
	AssetID          string              `json:"asset_id"`
	Market           market.Kind         `json:"market"`
	Version          int                 `json:"version"`
	Digest           string              `json:"sha256"`
	Mode             string              `json:"mode"`
	CutoffAt         int64               `json:"cutoff_at"`
	EvaluatedAt      int64               `json:"evaluated_at"`
	RecoveredAt      *int64              `json:"recovered_at"`
	RecoveredCutoff  *int64              `json:"recovered_cutoff_at"`
	RecoveryEvidence *strategy.Evidence  `json:"recovery_evidence"`
	AlertID          *string             `json:"alert_id"`
	AcknowledgedAt   *int64              `json:"acknowledged_at"`
	Delivery         string              `json:"delivery"`
	Evidence         strategy.Evidence   `json:"evidence"`
	Severity         string              `json:"severity"`
	SeverityDelivery string              `json:"severity_delivery"`
	Escalation       *StrategyEscalation `json:"escalation,omitempty"`
}

type StrategyEscalation struct {
	CutoffAt    int64             `json:"cutoff_at"`
	EvaluatedAt int64             `json:"evaluated_at"`
	Evidence    strategy.Evidence `json:"evidence"`
}

type StrategySignalFilter struct {
	RuleID  int64
	Version int64
	Mode    string
	Before  int64
}

func (store *Store) StrategySignals(ctx context.Context, now int64) ([]StrategySignal, error) {
	return store.StrategySignalPage(ctx, now, StrategySignalFilter{}, 100)
}

func (store *Store) StrategySignalPage(ctx context.Context, now int64, filter StrategySignalFilter, limit int) ([]StrategySignal, error) {
	return store.queryStrategySignals(ctx, now, filter, limit, 0, false)
}

func (store *Store) StrategySignal(ctx context.Context, id, now int64) (StrategySignal, error) {
	return store.strategySignalAt(ctx, id, now, false)
}

func (store *Store) StrategySignalAsOf(ctx context.Context, id, asOf int64) (StrategySignal, error) {
	return store.strategySignalAt(ctx, id, asOf, true)
}

func (store *Store) strategySignalAt(ctx context.Context, id, now int64, historical bool) (StrategySignal, error) {
	rows, err := store.queryStrategySignals(ctx, now, StrategySignalFilter{}, 1, id, historical)
	if err != nil {
		return StrategySignal{}, err
	}
	if len(rows) == 0 {
		return StrategySignal{}, ErrNotFound
	}
	return rows[0], nil
}

func (store *Store) queryStrategySignals(ctx context.Context, now int64, filter StrategySignalFilter, limit int, id int64, historical bool) ([]StrategySignal, error) {
	query := `SELECT s.id,r.id,r.name,i.symbol,i.id,i.asset_id,i.kind,s.version,v.sha256,s.mode,s.cutoff_at,s.evaluated_at,s.recovered_at,s.recovered_cutoff_at,s.recovery_evidence,a.id,a.created_at,a.acknowledged_at,
		CASE WHEN a.id IS NOT NULL AND (?2=0 OR a.created_at<=?1) THEN 'delivered' WHEN o.suppressed_at IS NOT NULL AND (?2=0 OR o.suppressed_at<=?1) THEN 'muted'
		WHEN o.expires_at<?1 THEN 'expired' WHEN o.id IS NOT NULL THEN 'pending' ELSE 'observation' END,s.evidence,
		CASE WHEN e.signal_id IS NOT NULL THEN 'P1' ELSE 'P2' END,
		CASE WHEN o.delivered_at IS NOT NULL AND (?2=0 OR o.delivered_at<=?1) THEN 'delivered'
		WHEN o.suppressed_at IS NOT NULL AND (?2=0 OR o.suppressed_at<=?1) THEN 'muted'
		WHEN o.expires_at<?1 THEN 'expired' WHEN o.id IS NOT NULL THEN 'pending' ELSE 'observation' END,e.cutoff_at,e.evaluated_at,e.evidence
		FROM strategy_signal s JOIN strategy_rule r ON r.id=s.rule_id JOIN instrument i ON i.id=s.instrument_id
		JOIN strategy_version v ON (v.rule_id,v.version)=(s.rule_id,s.version)
		LEFT JOIN strategy_signal_escalation e ON e.signal_id=s.id AND (?2=0 OR e.evaluated_at<=?1)
		LEFT JOIN strategy_alert a ON a.signal_id=s.id
		LEFT JOIN strategy_outbox o ON o.signal_id=s.id AND o.severity=CASE WHEN e.signal_id IS NOT NULL THEN 1 ELSE 2 END WHERE 1=1`
	args := []any{now, historical}
	if historical {
		query += ` AND s.evaluated_at<=?1`
	}
	if id != 0 {
		query += ` AND s.id=?`
		args = append(args, id)
	}
	if filter.RuleID != 0 {
		query += ` AND s.rule_id=? AND s.version=? AND s.mode=?`
		args = append(args, filter.RuleID, filter.Version, filter.Mode)
	}
	if filter.Before != 0 {
		query += ` AND s.id<?`
		args = append(args, filter.Before)
	}
	query += ` ORDER BY s.id DESC LIMIT ?`
	rows, err := store.db.QueryContext(ctx, query, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StrategySignal, 0)
	for rows.Next() {
		var signal StrategySignal
		var raw string
		var recovery sql.NullString
		var alertCreated sql.NullInt64
		var escalationCutoff, escalationAt sql.NullInt64
		var escalationEvidence sql.NullString
		if err := rows.Scan(&signal.ID, &signal.RuleID, &signal.Name, &signal.Symbol, &signal.InstrumentID, &signal.AssetID, &signal.Market, &signal.Version, &signal.Digest, &signal.Mode, &signal.CutoffAt, &signal.EvaluatedAt, &signal.RecoveredAt, &signal.RecoveredCutoff, &recovery, &signal.AlertID, &alertCreated, &signal.AcknowledgedAt, &signal.Delivery, &raw, &signal.Severity, &signal.SeverityDelivery, &escalationCutoff, &escalationAt, &escalationEvidence); err != nil {
			return nil, err
		}
		if historical {
			if signal.RecoveredAt != nil && *signal.RecoveredAt > now {
				signal.RecoveredAt, signal.RecoveredCutoff = nil, nil
				recovery.Valid = false
			}
			if alertCreated.Valid && alertCreated.Int64 > now {
				signal.AlertID, signal.AcknowledgedAt = nil, nil
			} else if signal.AcknowledgedAt != nil && *signal.AcknowledgedAt > now {
				signal.AcknowledgedAt = nil
			}
		}
		if err := json.Unmarshal([]byte(raw), &signal.Evidence); err != nil {
			return nil, err
		}
		if recovery.Valid {
			if err := json.Unmarshal([]byte(recovery.String), &signal.RecoveryEvidence); err != nil {
				return nil, err
			}
		}
		if escalationEvidence.Valid {
			signal.Escalation = &StrategyEscalation{CutoffAt: escalationCutoff.Int64, EvaluatedAt: escalationAt.Int64}
			if err := json.Unmarshal([]byte(escalationEvidence.String), &signal.Escalation.Evidence); err != nil {
				return nil, err
			}
		}
		result = append(result, signal)
	}
	return result, rows.Err()
}

func (store *Store) AcknowledgeStrategyAlert(ctx context.Context, id, at int64) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var acknowledged sql.NullInt64
		var revision int
		if err := tx.QueryRowContext(ctx, `SELECT acknowledged_at,revision FROM strategy_alert WHERE id=?`, id).Scan(&acknowledged, &revision); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if acknowledged.Valid {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE strategy_alert SET acknowledged_at=?,revision=revision+1 WHERE id=?`, at, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO strategy_alert_action_history(alert_id,action,revision,occurred_at) VALUES(?,'ack',?,?)`, id, revision+1, at)
		return err
	})
}
