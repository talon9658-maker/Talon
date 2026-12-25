package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"talon/internal/market"
	"time"
)

func (store *Store) SaveTradeMinute(ctx context.Context, id int64, row market.TradeMinute) error {
	return store.SaveTradeProgress(ctx, id, row, nil)
}

type storedMinute struct {
	market.TradeMinute
	Resume *market.TradeCheckpoint `json:"resume,omitempty"`
}

func (store *Store) SaveTradeProgress(ctx context.Context, id int64, row market.TradeMinute, hour *market.TradeAmountHour) error {
	payload, err := json.Marshal(storedMinute{row, row.Checkpoint})
	if err != nil {
		return err
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO trade_minute VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, id, row.OpenAt, row.AvailableAt, row.Status, string(payload))
		if err != nil {
			return err
		}
		if hour != nil {
			if err := hour.Validate(); err != nil {
				return err
			}
			const step = int64(time.Hour / time.Millisecond)
			if row.OpenAt != hour.OpenAt+step-60000 || row.Status != "OK" || row.AvailableAt < hour.OpenAt+step {
				return errors.New("trade amount checkpoint missing closing minute")
			}
			histogram, err := json.Marshal(hour)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO trade_amount_hour VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, id, hour.OpenAt, row.AvailableAt, market.TradeAmountHistogramVersion, string(histogram)); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM trade_minute WHERE instrument_id=? AND open_at<?`, id, row.OpenAt-int64(3*24*time.Hour/time.Millisecond))
		return err
	})
}

func (store *Store) ResumeTrades(ctx context.Context, id int64, tick string, observed, received int64) (*market.TradeAccumulator, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT payload FROM trade_minute WHERE instrument_id=? AND open_at >=
 (SELECT max(open_at)/3600000*3600000 FROM trade_minute WHERE instrument_id=?) ORDER BY open_at`, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var minutes []market.TradeMinute
	for rows.Next() {
		var data string
		var row storedMinute
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &row); err != nil {
			return nil, err
		}
		row.Checkpoint = row.Resume
		minutes = append(minutes, row.TradeMinute)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(minutes) > 0 {
		last := minutes[len(minutes)-1]
		if last.Checkpoint != nil && observed-last.OpenAt <= 24*3600000 {
			observed = last.OpenAt + 60000
		}
	}
	history, err := store.TradeAmountHistory(ctx, id, observed, received)
	if err != nil {
		return nil, err
	}
	a := market.NewTradeAccumulator(tick)
	a.RestoreAmountHours(history)
	a.ResumeMinutes(minutes)
	return a, nil
}

func (store *Store) LatestTradeID(ctx context.Context, id int64) (int64, error) {
	var payload string
	err := store.db.QueryRowContext(ctx, `SELECT payload FROM trade_minute WHERE instrument_id=? ORDER BY open_at DESC LIMIT 1`, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var minute market.TradeMinute
	if err := json.Unmarshal([]byte(payload), &minute); err != nil {
		return 0, err
	}
	return minute.LastID, nil
}

type RadarHour struct {
	OpenAt   int64
	LargeNet *float64
	Width    *float64
	POC      *float64
	BinWidth string
}

func (store *Store) SaveTradeHour(ctx context.Context, id, from, to, asOf int64) error {
	rows, err := store.TradeMinutes(ctx, id, from, to, asOf)
	if err != nil {
		return err
	}
	summary := market.SummarizeTrades(rows, from, to)
	if summary.Status != "OK" {
		return nil
	}
	var net *float64
	if summary.LargeNet != "" {
		if value, err := strconv.ParseFloat(summary.LargeNet, 64); err == nil {
			net = &value
		}
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO trade_hour(instrument_id,open_at,available_at,large_net,width,poc,bin_width) VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, id, from, asOf, net, summary.W70, summary.POC, summary.BinWidth); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM trade_hour WHERE instrument_id=? AND open_at<?`, id, from-int64(32*24*time.Hour/time.Millisecond))
		return err
	})
}

func (store *Store) RadarHours(ctx context.Context, id, from, to, asOf int64) ([]RadarHour, error) {
	return readRadarHours(ctx, store.db, id, from, to, asOf)
}

func readRadarHours(ctx context.Context, source interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, id any, from, to, asOf int64) ([]RadarHour, error) {
	rows, err := source.QueryContext(ctx, `WITH live AS (
		SELECT open_at,large_net,width,poc,bin_width FROM trade_hour WHERE instrument_id=?1 AND open_at>=?2 AND open_at<?3 AND available_at<=?4
	), replay AS (
		SELECT open_at,CASE WHEN large_available_at<=?4 THEN large_net END AS large_net,
			CASE WHEN profile_available_at<=?4 THEN width END AS width,
			CASE WHEN profile_available_at<=?4 THEN poc END AS poc,
			CASE WHEN profile_available_at<=?4 THEN bin_width ELSE '' END AS bin_width
		FROM trade_replay_hour WHERE instrument_id=?1 AND open_at>=?2 AND open_at<?3 AND (large_available_at<=?4 OR profile_available_at<=?4)
	), hours AS (SELECT open_at FROM live UNION SELECT open_at FROM replay)
	SELECT h.open_at,coalesce(l.large_net,r.large_net),coalesce(l.width,r.width),
		CASE WHEN l.width IS NOT NULL OR r.width IS NULL THEN l.poc ELSE r.poc END,
		CASE WHEN l.width IS NOT NULL OR r.width IS NULL THEN coalesce(l.bin_width,'') ELSE r.bin_width END
	FROM hours h LEFT JOIN live l USING(open_at) LEFT JOIN replay r USING(open_at) ORDER BY h.open_at`, id, from, to, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RadarHour, 0)
	for rows.Next() {
		var row RadarHour
		if err := rows.Scan(&row.OpenAt, &row.LargeNet, &row.Width, &row.POC, &row.BinWidth); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (store *Store) TradeMinutes(ctx context.Context, id, from, to, asOf int64) ([]market.TradeMinute, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT payload FROM trade_minute WHERE instrument_id=? AND open_at>=? AND open_at<? AND available_at<=? ORDER BY open_at`, id, from, to, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]market.TradeMinute, 0)
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var row market.TradeMinute
		if err := json.Unmarshal([]byte(payload), &row); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (store *Store) TradeSession(ctx context.Context, id, from, to, asOf int64) (string, bool, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT open_at,status,json_extract(payload,'$.net') FROM trade_minute
		WHERE instrument_id=? AND open_at>=? AND open_at<? AND available_at<=? ORDER BY open_at`, id, from, to, asOf)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	var minutes []market.TradeMinute
	for rows.Next() {
		var row market.TradeMinute
		if err := rows.Scan(&row.OpenAt, &row.Status, &row.Net); err != nil {
			return "", false, err
		}
		minutes = append(minutes, row)
	}
	if err := rows.Err(); err != nil {
		return "", false, err
	}
	net, ok := market.SessionCVD(minutes, from, to)
	return net, ok, nil
}
