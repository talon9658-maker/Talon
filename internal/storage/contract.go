package storage

import (
	"context"
	"database/sql"
	"errors"
	"talon/internal/market"
	"time"
)

func (store *Store) SaveRatios(ctx context.Context, id int64, samples []market.PositionRatio) error {
	if len(samples) == 0 {
		return nil
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		for _, sample := range samples {
			if _, err := tx.ExecContext(ctx, `INSERT INTO position_ratio VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, id, sample.Kind, sample.ObservedAt, sample.AvailableAt, sample.Value); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM position_ratio WHERE instrument_id=? AND observed_at<?`, id, time.Now().Add(-7*24*time.Hour).UnixMilli())
		return err
	})
}

func (store *Store) Ratios(ctx context.Context, id, asOf int64) ([]market.PositionRatio, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT r.kind,r.value,r.observed_at,r.available_at FROM position_ratio r WHERE r.instrument_id=? AND r.available_at<=?
		AND r.observed_at=(SELECT MAX(s.observed_at) FROM position_ratio s WHERE s.instrument_id=r.instrument_id AND s.kind=r.kind AND s.available_at<=?) ORDER BY r.kind`, id, asOf, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]market.PositionRatio, 0)
	for rows.Next() {
		var row market.PositionRatio
		if err := rows.Scan(&row.Kind, &row.Value, &row.ObservedAt, &row.AvailableAt); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

type ContractPair struct {
	AssetID    int64
	Spot       int64
	Perpetual  int64
	Multiplier string
}

func (store *Store) ContractPair(ctx context.Context, id int64) (ContractPair, error) {
	var pair ContractPair
	var wantedAsset, venue int64
	err := store.db.QueryRowContext(ctx, `SELECT asset_id,venue_id FROM instrument WHERE id=?`, id).Scan(&wantedAsset, &venue)
	if errors.Is(err, sql.ErrNoRows) {
		return pair, ErrNotFound
	}
	if err != nil {
		return pair, err
	}
	pair.AssetID = wantedAsset
	rows, err := store.db.QueryContext(ctx, `SELECT i.id,i.kind,r.multiplier FROM instrument i JOIN instrument_rule r ON r.instrument_id=i.id
		AND r.version=(SELECT MAX(n.version) FROM instrument_rule n WHERE n.instrument_id=i.id) WHERE i.asset_id=? AND i.venue_id=? AND i.status='TRADING' ORDER BY i.id`, wantedAsset, venue)
	if err != nil {
		return pair, err
	}
	defer rows.Close()
	var spots, perpetuals int
	for rows.Next() {
		var key int64
		var kind market.Kind
		var multiplier string
		if err := rows.Scan(&key, &kind, &multiplier); err != nil {
			return pair, err
		}
		switch kind {
		case market.Spot:
			spots++
			pair.Spot = key
		case market.Perpetual:
			perpetuals++
			pair.Perpetual, pair.Multiplier = key, multiplier
		}
	}
	if spots != 1 {
		pair.Spot = 0
	}
	if perpetuals != 1 {
		pair.Perpetual = 0
		pair.Multiplier = ""
	}
	return pair, rows.Err()
}
