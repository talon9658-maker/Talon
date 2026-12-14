package storage

import (
	"context"
	"database/sql"
	"time"
)

type RadarStats struct{ BidDrop, FundingAbs, OIChange *float64 }

func (store *Store) SaveRadarStats(ctx context.Context, id, stamp int64, stats RadarStats) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var asset int64
		if err := tx.QueryRowContext(ctx, `SELECT asset_id FROM instrument WHERE id=?`, id).Scan(&asset); err != nil {
			return err
		}
		hour := time.UnixMilli(stamp).Truncate(time.Hour).UnixMilli()
		for _, item := range []struct {
			key   string
			value *float64
		}{{"bid_drop", stats.BidDrop}, {"funding_abs", stats.FundingAbs}, {"oi_change", stats.OIChange}} {
			if item.value == nil {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO radar_stat VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, asset, item.key, hour, stamp, *item.value); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM radar_stat WHERE asset_id=? AND hour_at<?`, asset, hour-int64(32*24*time.Hour/time.Millisecond))
		return err
	})
}

func (store *Store) RadarStats(ctx context.Context, asset, asOf int64) (map[string][]float64, error) {
	hour := time.UnixMilli(asOf).Truncate(time.Hour).UnixMilli()
	rows, err := store.db.QueryContext(ctx, `SELECT metric,value FROM radar_stat WHERE asset_id=? AND hour_at>=? AND hour_at<? AND available_at<=? ORDER BY metric,hour_at DESC`, asset, hour-int64(30*24*time.Hour/time.Millisecond), hour, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string][]float64{}
	for rows.Next() {
		var key string
		var value float64
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		result[key] = append(result[key], value)
	}
	return result, rows.Err()
}
