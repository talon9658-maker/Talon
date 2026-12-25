package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"talon/internal/market"
)

type QuoteQualityIncident struct {
	ID         string      `json:"id"`
	Market     market.Kind `json:"market"`
	Component  string      `json:"component"`
	Symbol     string      `json:"symbol,omitempty"`
	State      string      `json:"state"`
	HTTPStatus int         `json:"http_status,omitempty"`
	StartedAt  int64       `json:"started_at"`
	EndedAt    *int64      `json:"ended_at"`
	EndState   string      `json:"end_state,omitempty"`
}

type MarketQualitySource struct {
	Market    market.Kind
	Component string
	Symbol    string
}

func (store *Store) RecordQuoteQuality(ctx context.Context, kind market.Kind, component, state string, status int, stamp int64) error {
	return store.RecordMarketQuality(ctx, MarketQualitySource{Market: kind, Component: component}, state, status, stamp)
}

func (store *Store) RecordMarketQuality(ctx context.Context, source MarketQualitySource, state string, status int, stamp int64) error {
	kind, component, symbol := source.Market, source.Component, source.Symbol
	if (kind != market.Spot && kind != market.Perpetual) || stamp <= 0 || status != 0 && (status < 400 || status > 599) {
		return errors.New("invalid market quality observation")
	}
	validSymbol := symbol != "" && len(symbol) <= 64 && !strings.ContainsAny(symbol, " \r\n\t\x00")
	if !((component == "catalog" || component == "stream") && symbol == "" || component == "trades" && (symbol == "" || validSymbol) || component == "depth" && validSymbol) {
		return errors.New("invalid market quality source")
	}
	switch state {
	case "healthy", "offline", "restricted", "rate_limited", "stale", "gap", "processing":
	default:
		return errors.New("invalid market quality state")
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var id, started int64
		var ended sql.NullInt64
		var prior string
		var priorHTTP int
		err := tx.QueryRowContext(ctx, `SELECT id,state,http_status,started_at,ended_at FROM quote_quality_incident WHERE market=? AND component=? AND symbol=? ORDER BY id DESC LIMIT 1`, kind, component, symbol).Scan(&id, &prior, &priorHTTP, &started, &ended)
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO quote_quality_incident(market,component,symbol,state,http_status,started_at) VALUES(?,?,?,?,?,?)`, kind, component, symbol, state, status, stamp); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM quote_quality_incident WHERE id IN (SELECT id FROM quote_quality_incident
			WHERE ended_at IS NOT NULL ORDER BY id DESC LIMIT 64 OFFSET 3000)`)
		return err
	})
}

func (store *Store) CloseUnsubscribedMarketQuality(ctx context.Context, kind market.Kind, component string, symbols []string, now time.Time) error {
	if (kind != market.Spot && kind != market.Perpetual) || (component != "depth" && component != "trades") || len(symbols) > 20 || now.UnixMilli() <= 0 {
		return errors.New("invalid market quality subscription scope")
	}
	active, err := json.Marshal(symbols)
	if err != nil {
		return err
	}
	_, err = store.db.ExecContext(ctx, `UPDATE quote_quality_incident SET ended_at=CASE WHEN started_at>?1 THEN started_at ELSE ?1 END,end_state='unsubscribed'
		WHERE market=?2 AND component=?3 AND ended_at IS NULL AND (
			(symbol='' AND ?4=0) OR (symbol<>'' AND NOT EXISTS(SELECT 1 FROM json_each(?5) WHERE value=symbol)))`, now.UnixMilli(), kind, component, len(symbols), string(active))
	return err
}

func (store *Store) PruneQuoteQuality(ctx context.Context, now time.Time) error {
	_, err := store.db.ExecContext(ctx, `DELETE FROM quote_quality_incident WHERE ended_at<? OR id IN (
		SELECT id FROM quote_quality_incident WHERE ended_at IS NOT NULL ORDER BY id DESC LIMIT 9223372036854775807 OFFSET 3000)`, now.Add(-30*24*time.Hour).UnixMilli())
	return err
}

func (store *Store) QuoteQualityIncidents(ctx context.Context) ([]QuoteQualityIncident, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT id,market,component,symbol,state,http_status,started_at,ended_at,end_state
		FROM quote_quality_incident ORDER BY ended_at IS NOT NULL,id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]QuoteQualityIncident, 0)
	for rows.Next() {
		var incident QuoteQualityIncident
		if err := rows.Scan(&incident.ID, &incident.Market, &incident.Component, &incident.Symbol, &incident.State, &incident.HTTPStatus, &incident.StartedAt, &incident.EndedAt, &incident.EndState); err != nil {
			return nil, err
		}
		result = append(result, incident)
	}
	return result, rows.Err()
}
