package storage

import (
	"context"

	"talon/internal/market"
)

func (store *Store) MarketIngestionSettings(ctx context.Context) (map[market.Kind]bool, error) {
	settings := map[market.Kind]bool{market.Spot: true, market.Perpetual: true}
	rows, err := store.db.QueryContext(ctx, "SELECT kind,enabled FROM market_ingestion_setting")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind market.Kind
		var enabled bool
		if err := rows.Scan(&kind, &enabled); err != nil {
			return nil, err
		}
		settings[kind] = enabled
	}
	return settings, rows.Err()
}

func (store *Store) SetMarketIngestion(ctx context.Context, kind market.Kind, enabled bool) error {
	_, err := store.db.ExecContext(ctx, `INSERT INTO market_ingestion_setting VALUES(?,?)
		ON CONFLICT(kind) DO UPDATE SET enabled=excluded.enabled`, kind, enabled)
	return err
}
