package storage

import (
	"context"
	"database/sql"
	"talon/internal/market"
)

func (store *Store) SaveOIHistory(ctx context.Context, id int64, points []market.OIPoint, retainFrom int64) error {
	if len(points) == 0 {
		return nil
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		statement, err := tx.PrepareContext(ctx, `INSERT INTO open_interest_history(instrument_id,observed_at,available_at,quantity)
		SELECT ?,?,?,? WHERE NOT EXISTS(
		  SELECT 1 FROM (SELECT quantity,available_at FROM open_interest_history WHERE instrument_id=? AND observed_at=? ORDER BY available_at DESC LIMIT 1)
		  WHERE quantity=? OR available_at>=?
		) ON CONFLICT DO NOTHING`)
		if err != nil {
			return err
		}
		defer statement.Close()
		for _, point := range points {
			if _, err := statement.ExecContext(ctx, id, point.ObservedAt, point.AvailableAt, point.Quantity, id, point.ObservedAt, point.Quantity, point.AvailableAt); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM open_interest_history WHERE instrument_id=? AND observed_at<?`, id, retainFrom)
		return err
	})
}

func (store *Store) OIHistory(ctx context.Context, id, from, to, asOf int64) ([]market.OIPoint, error) {
	return store.oiHistory(ctx, id, from, to, asOf, market.OIStep)
}

func (store *Store) HourlyOIHistory(ctx context.Context, id, from, to, asOf int64) ([]market.OIPoint, error) {
	return store.oiHistory(ctx, id, from, to, asOf, market.RadarHour)
}

func (store *Store) oiHistory(ctx context.Context, id, from, to, asOf, step int64) ([]market.OIPoint, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT p.observed_at,p.available_at,p.quantity FROM open_interest_history p
		WHERE p.instrument_id=? AND p.observed_at BETWEEN ? AND ? AND p.observed_at%?=0 AND p.available_at=(SELECT MAX(v.available_at)
		  FROM open_interest_history v WHERE v.instrument_id=p.instrument_id AND v.observed_at=p.observed_at AND v.available_at<=?) ORDER BY p.observed_at`, id, from, to, step, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]market.OIPoint, 0)
	for rows.Next() {
		var point market.OIPoint
		if err := rows.Scan(&point.ObservedAt, &point.AvailableAt, &point.Quantity); err != nil {
			return nil, err
		}
		result = append(result, point)
	}
	return result, rows.Err()
}
