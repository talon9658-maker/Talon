package storage

import (
	"context"
	"database/sql"
	"errors"
	"talon/internal/market"
	"time"
)

func (store *Store) MonitorPool(ctx context.Context, now int64) ([]market.MonitorAllocation, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT m.asset_id,a.ticker,m.source,m.level,m.requested_at,m.expires_at FROM monitor_demand m JOIN asset a ON a.id=m.asset_id
		WHERE (m.expires_at=0 OR m.expires_at>?) AND EXISTS (SELECT 1 FROM instrument i WHERE i.asset_id=a.id AND i.status='TRADING')
		UNION ALL SELECT w.asset_id,a.ticker,'watch',2,w.updated_at,0 FROM watch w JOIN asset a ON a.id=w.asset_id
		WHERE w.watched=1 AND EXISTS (SELECT 1 FROM instrument i WHERE i.asset_id=a.id AND i.status='TRADING')
		UNION ALL SELECT n.asset_id,a.ticker,'news',3,n.requested_at,n.expires_at FROM news_monitor_request n JOIN asset a ON a.id=n.asset_id
		WHERE n.expires_at>? AND n.requested_at<=?
		AND NOT EXISTS(SELECT 1 FROM monitor_demand m WHERE m.asset_id=n.asset_id AND m.source='manual')
		AND EXISTS(SELECT 1 FROM instrument i WHERE i.asset_id=a.id AND i.status='TRADING')`, now, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var demands []market.MonitorDemand
	for rows.Next() {
		var demand market.MonitorDemand
		if err := rows.Scan(&demand.AssetID, &demand.Ticker, &demand.Source, &demand.Level, &demand.RequestedAt, &demand.ExpiresAt); err != nil {
			return nil, err
		}
		demands = append(demands, demand)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return market.AllocateMonitors(demands), nil
}

func (store *Store) SetMonitorLock(ctx context.Context, id int64, level int, now int64) error {
	if id <= 0 || level < 1 || level > 4 {
		return errors.New("invalid monitor lock")
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var found int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM asset WHERE id=?`, id).Scan(&found)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if level == 1 {
			_, err = tx.ExecContext(ctx, `DELETE FROM monitor_demand WHERE asset_id=? AND source='manual'`, id)
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO monitor_demand VALUES(?,'manual',?,?,0) ON CONFLICT(asset_id,source) DO UPDATE SET level=excluded.level
			WHERE level<>excluded.level`, id, level, now)
		return err
	})
}

func promoteOnAnomaly(ctx context.Context, tx *sql.Tx, instrumentID, observed int64) error {
	expires := observed + int64(2*time.Hour/time.Millisecond)
	_, err := tx.ExecContext(ctx, `INSERT INTO monitor_demand SELECT asset_id,'anomaly',2,?,? FROM instrument WHERE id=?
		ON CONFLICT(asset_id,source) DO UPDATE SET requested_at=excluded.requested_at,expires_at=excluded.expires_at
		WHERE monitor_demand.expires_at<=excluded.requested_at`, observed, expires, instrumentID)
	return err
}
