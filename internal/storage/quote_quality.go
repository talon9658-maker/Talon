package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"talon/internal/market"
)

type QuoteQualityIncident struct {
	ID         string      `json:"id"`
	Market     market.Kind `json:"market"`
	Component  string      `json:"component"`
	State      string      `json:"state"`
	HTTPStatus int         `json:"http_status,omitempty"`
	StartedAt  int64       `json:"started_at"`
	EndedAt    *int64      `json:"ended_at"`
	EndState   string      `json:"end_state,omitempty"`
}

func (store *Store) RecordQuoteQuality(ctx context.Context, kind market.Kind, component, state string, status int, stamp int64) error {
	if (kind != market.Spot && kind != market.Perpetual) || (component != "catalog" && component != "stream") || stamp <= 0 || (status != 0 && (status < 400 || status > 599)) {
		return errors.New("invalid quote quality observation")
	}
	switch state {
	case "healthy", "offline", "restricted", "rate_limited", "stale":
	default:
		return errors.New("invalid quote quality state")
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var id, started int64
		var ended sql.NullInt64
		var prior string
		var priorHTTP int
		err := tx.QueryRowContext(ctx, `SELECT id,state,http_status,started_at,ended_at FROM quote_quality_incident WHERE market=? AND component=? ORDER BY id DESC LIMIT 1`, kind, component).Scan(&id, &prior, &priorHTTP, &started, &ended)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if stamp < started || ended.Valid && stamp < ended.Int64 {
			return nil
		}
		if id != 0 && !ended.Valid {
			if prior == state && priorHTTP == status {
				return nil
			}
			closure := "changed"
			if state == "healthy" {
				closure = "recovered"
			}
			if _, err := tx.ExecContext(ctx, `UPDATE quote_quality_incident SET ended_at=?,end_state=? WHERE id=?`, stamp, closure, id); err != nil {
				return err
			}
		}
		if state == "healthy" {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO quote_quality_incident(market,component,state,http_status,started_at) VALUES(?,?,?,?,?)`, kind, component, state, status, stamp); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM quote_quality_incident WHERE id IN (SELECT id FROM quote_quality_incident
			WHERE ended_at IS NOT NULL ORDER BY id DESC LIMIT 64 OFFSET 3000)`)
		return err
	})
}

func (store *Store) PruneQuoteQuality(ctx context.Context, now time.Time) error {
	_, err := store.db.ExecContext(ctx, `DELETE FROM quote_quality_incident WHERE ended_at<?`, now.Add(-30*24*time.Hour).UnixMilli())
	return err
}

func (store *Store) QuoteQualityIncidents(ctx context.Context) ([]QuoteQualityIncident, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT id,market,component,state,http_status,started_at,ended_at,end_state
		FROM quote_quality_incident ORDER BY ended_at IS NOT NULL,id DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]QuoteQualityIncident, 0)
	for rows.Next() {
		var incident QuoteQualityIncident
		if err := rows.Scan(&incident.ID, &incident.Market, &incident.Component, &incident.State, &incident.HTTPStatus, &incident.StartedAt, &incident.EndedAt, &incident.EndState); err != nil {
			return nil, err
		}
		result = append(result, incident)
	}
	return result, rows.Err()
}
