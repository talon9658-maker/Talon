package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"talon/internal/notify"
	"time"
)

type ExternalTarget struct{ Channel, Profile string }

func (store *Store) ConfigureExternalTargets(targets []ExternalTarget) {
	store.externalTargets = slices.Clone(targets)
}

func (store *Store) queueExternal(ctx context.Context, tx *sql.Tx, signal int64, severity int, now, expires int64, reason string) error {
	status := "pending"
	if reason != "" {
		status = "muted"
	}
	for _, target := range store.externalTargets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO strategy_external(signal_id,channel,profile,status,next_at,expires_at,last_status,severity)
			VALUES(?1,?2,?3,
			CASE WHEN EXISTS(SELECT 1 FROM notification_channel_state WHERE channel=?2 AND enabled=0) THEN 'muted' ELSE ?4 END,?5,?6,
			CASE WHEN EXISTS(SELECT 1 FROM notification_channel_state WHERE channel=?2 AND enabled=0) THEN 'channel_disabled' ELSE ?8 END,?7)`,
			signal, target.Channel, target.Profile, status, now, expires, severity, reason); err != nil {
			return err
		}
	}
	return nil
}

type ExternalDelivery struct {
	ID        int64
	SignalID  int64
	Profile   string
	Attempts  int
	ExpiresAt int64
	Message   notify.Message
}

func (store *Store) RecoverExternal(ctx context.Context) error {
	_, err := store.db.ExecContext(ctx, `UPDATE strategy_external SET status='uncertain',last_status='interrupted_send' WHERE status='sending'`)
	return err
}

func (store *Store) ClaimExternal(ctx context.Context, now int64, configured []ExternalTarget) (ExternalDelivery, error) {
	var job ExternalDelivery
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE strategy_external SET status='expired',last_status='notification_expired' WHERE status='pending' AND expires_at<=?`, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE strategy_external AS d SET status='muted',last_status='strategy_muted' WHERE status='pending' AND EXISTS(
			SELECT 1 FROM strategy_signal s JOIN strategy_rule r ON r.id=s.rule_id WHERE s.id=d.signal_id AND r.muted_until>?)`, now); err != nil {
			return err
		}
		var channel string
		err := tx.QueryRowContext(ctx, `SELECT d.id,d.channel,d.profile,d.attempts,d.expires_at,s.id,r.name,i.symbol,COALESCE(e.cutoff_at,s.cutoff_at),s.version,'P'||d.severity
			FROM strategy_external d JOIN strategy_signal s ON s.id=d.signal_id JOIN strategy_rule r ON r.id=s.rule_id JOIN instrument i ON i.id=s.instrument_id
			LEFT JOIN strategy_signal_escalation e ON e.signal_id=s.id AND d.severity=1
			WHERE d.status='pending' AND d.next_at<=? ORDER BY d.next_at,d.id LIMIT 1`, now).
			Scan(&job.ID, &channel, &job.Profile, &job.Attempts, &job.ExpiresAt, &job.SignalID, &job.Message.Title, &job.Message.Symbol, &job.Message.CutoffAt, &job.Message.Version, &job.Message.Severity)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !slices.Contains(configured, ExternalTarget{channel, job.Profile}) {
			_, err := tx.ExecContext(ctx, `UPDATE strategy_external SET status='unconfigured',last_status='endpoint_changed' WHERE id=?`, job.ID)
			job = ExternalDelivery{}
			return err
		}
		job.Attempts++
		job.Message.ID = "talon-strategy-" + strconv.FormatInt(job.ID, 10)
		_, err = tx.ExecContext(ctx, `UPDATE strategy_external SET status='sending',attempts=? WHERE id=?`, job.Attempts, job.ID)
		return err
	})
	return job, err
}

func (store *Store) FinishExternal(ctx context.Context, job ExternalDelivery, result notify.Result, now time.Time) error {
	status, reason := result.Status, result.Reason
	next := now.UnixMilli()
	if status == "retry" {
		status = "pending"
		next = max(now.Add(time.Duration(job.Attempts)*30*time.Second).UnixMilli(), result.RetryAt.UnixMilli())
		if job.Attempts >= 4 {
			status, reason = "failed", "retry_limit"
		} else if next >= job.ExpiresAt {
			status, reason = "expired", "retry_after_expiry"
		}
	}
	_, err := store.db.ExecContext(ctx, `UPDATE strategy_external SET (status,next_at,last_status)=(
		SELECT CASE WHEN muted_reason<>'' THEN 'muted' ELSE ?1 END,?2,CASE WHEN muted_reason<>'' THEN muted_reason ELSE ?3 END
		FROM (SELECT CASE WHEN ?1<>'pending' THEN ''
			WHEN strategy_external.retry_suppressed=1 THEN CASE WHEN last_status IN ('alert_muted','strategy_muted','superseded_by_p1') THEN last_status ELSE 'channel_disabled' END
			WHEN EXISTS(SELECT 1 FROM notification_channel_state c WHERE c.channel=strategy_external.channel AND c.enabled=0) THEN 'channel_disabled'
			WHEN EXISTS(SELECT 1 FROM strategy_signal s JOIN strategy_rule r ON r.id=s.rule_id WHERE s.id=strategy_external.signal_id AND r.muted_until>?4) THEN 'strategy_muted'
			WHEN EXISTS(SELECT 1 FROM strategy_alert a WHERE a.signal_id=strategy_external.signal_id AND a.muted_until>?4) THEN 'alert_muted' ELSE '' END AS muted_reason)
		) WHERE id=?5 AND status='sending'`, status, next, reason, now.UnixMilli(), job.ID)
	return err
}

type ExternalStatus struct {
	Severity string `json:"severity"`
	Channel  string `json:"channel"`
	Status   string `json:"status"`
	Attempts int    `json:"attempts"`
	Reason   string `json:"reason"`
}

func (store *Store) ExternalStatuses(ctx context.Context, signal int64) ([]ExternalStatus, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT channel,status,attempts,last_status,'P'||severity FROM strategy_external WHERE signal_id=? ORDER BY channel,id`, signal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ExternalStatus, 0)
	for rows.Next() {
		var status ExternalStatus
		if err := rows.Scan(&status.Channel, &status.Status, &status.Attempts, &status.Reason, &status.Severity); err != nil {
			return nil, err
		}
		result = append(result, status)
	}
	return result, rows.Err()
}
