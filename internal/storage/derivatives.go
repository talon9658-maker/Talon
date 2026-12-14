package storage

import (
	"context"
	"database/sql"

	"talon/internal/market"
)

func (store *Store) SaveDerivative(ctx context.Context, id int64, sample market.DerivativeSample, retainFrom int64) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO derivative_sample VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, id, sample.ObservedAt, sample.AvailableAt, sample.OpenInterest, sample.FundingRate, sample.FundingObservedAt, sample.NextFundingAt); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM derivative_sample WHERE instrument_id=? AND observed_at<?`, id, retainFrom)
		return err
	})
}

func (store *Store) Derivatives(ctx context.Context, id, asOf int64, limit int) ([]market.DerivativeSample, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT observed_at,available_at,open_interest,funding_rate,funding_observed_at,next_funding_at
		FROM derivative_sample WHERE instrument_id=? AND available_at<=? ORDER BY observed_at DESC LIMIT ?`, id, asOf, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]market.DerivativeSample, 0)
	for rows.Next() {
		var sample market.DerivativeSample
		if err := rows.Scan(&sample.ObservedAt, &sample.AvailableAt, &sample.OpenInterest, &sample.FundingRate, &sample.FundingObservedAt, &sample.NextFundingAt); err != nil {
			return nil, err
		}
		result = append(result, sample)
	}
	return result, rows.Err()
}
