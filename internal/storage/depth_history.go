package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"talon/internal/market"
)

type DepthHourSample struct {
	ObservedAt int64
	BidDrop    float64
}

// ImportDepthHours fills missing hours and preserves the availability time of both sources.
func (store *Store) ImportDepthHours(ctx context.Context, instrument int64, source string, available time.Time, samples []DepthHourSample) (added, covered int, err error) {
	to := available.Truncate(time.Hour).UnixMilli()
	from := to - market.RadarHistoryHours*market.RadarHour
	err = transact(ctx, store.db, func(tx *sql.Tx) error {
		var asset int64
		err := tx.QueryRowContext(ctx, `SELECT i.asset_id FROM instrument i JOIN venue v ON v.id=i.venue_id
			WHERE i.id=? AND i.kind='SPOT' AND v.code='binance'`, instrument).Scan(&asset)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		for _, sample := range samples {
			if sample.ObservedAt < from || sample.ObservedAt >= to {
				continue
			}
			hour := sample.ObservedAt - sample.ObservedAt%market.RadarHour
			result, err := tx.ExecContext(ctx, `INSERT INTO radar_stat(asset_id,metric,hour_at,available_at,value,observed_at,data_source)
				VALUES(?,'bid_drop',?,?,?,?,?) ON CONFLICT DO NOTHING`, asset, hour, available.UnixMilli(), sample.BidDrop, sample.ObservedAt, source)
			if err != nil {
				return err
			}
			count, err := result.RowsAffected()
			if err != nil {
				return err
			}
			added += int(count)
		}
		return tx.QueryRowContext(ctx, `SELECT count(*) FROM radar_stat WHERE asset_id=? AND metric='bid_drop'
			AND hour_at>=? AND hour_at<? AND available_at<=?`, asset, from, to, available.UnixMilli()).Scan(&covered)
	})
	return added, covered, err
}
