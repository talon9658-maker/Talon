package storage

import (
	"context"
	"database/sql"
	"errors"
)

type NotificationChannelState struct {
	Channel   string `json:"channel"`
	Enabled   bool   `json:"enabled"`
	Revision  int64  `json:"revision"`
	UpdatedAt int64  `json:"updated_at"`
}

func notificationChannelState(ctx context.Context, query sourceQueryer, channel string) (NotificationChannelState, error) {
	state := NotificationChannelState{Channel: channel, Enabled: true}
	err := query.QueryRowContext(ctx, `SELECT enabled,revision,updated_at FROM notification_channel_state WHERE channel=?`, channel).
		Scan(&state.Enabled, &state.Revision, &state.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return state, err
}

func (store *Store) NotificationChannelStates(ctx context.Context) (map[string]NotificationChannelState, error) {
	states := make(map[string]NotificationChannelState, 2)
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		for _, channel := range []string{"feishu", "webhook"} {
			state, err := notificationChannelState(ctx, tx, channel)
			if err != nil {
				return err
			}
			states[channel] = state
		}
		return nil
	})
	return states, err
}

func (store *Store) SetNotificationChannel(ctx context.Context, channel string, enabled bool, revision, now int64) (NotificationChannelState, error) {
	var state NotificationChannelState
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		var err error
		state, err = notificationChannelState(ctx, tx, channel)
		if err != nil {
			return err
		}
		if state.Revision != revision {
			return ErrConflict
		}
		if state.Enabled == enabled {
			return nil
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO notification_channel_state(channel,enabled,revision,updated_at) VALUES(?,?,1,?)
			ON CONFLICT(channel) DO UPDATE SET enabled=excluded.enabled,revision=notification_channel_state.revision+1,updated_at=excluded.updated_at`, channel, enabled, now)
		if err != nil {
			return err
		}
		if !enabled {
			if _, err := tx.ExecContext(ctx, `UPDATE strategy_external SET status='muted',last_status='channel_disabled'
				WHERE channel=? AND status='pending'`, channel); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE strategy_external SET retry_suppressed=1,last_status='channel_disabled' WHERE channel=? AND status='sending' AND retry_suppressed=0`, channel); err != nil {
				return err
			}
		}
		state = NotificationChannelState{Channel: channel, Enabled: enabled, Revision: revision + 1, UpdatedAt: now}
		return nil
	})
	return state, err
}
