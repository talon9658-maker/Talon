package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"talon/internal/market"
	"time"
)

func (store *Store) MonitorPool(ctx context.Context, now int64) ([]market.MonitorAllocation, error) {
	return monitorPool(ctx, store.db, now)
}

func monitorPool(ctx context.Context, query monitorQueryer, now int64) ([]market.MonitorAllocation, error) {
	rows, err := query.QueryContext(ctx, `SELECT m.asset_id,a.ticker,m.source,m.level,m.requested_at,m.expires_at FROM monitor_demand m JOIN asset a ON a.id=m.asset_id
		WHERE m.requested_at<=?1 AND (m.expires_at=0 OR m.expires_at>?1) AND EXISTS (SELECT 1 FROM instrument i WHERE i.asset_id=a.id AND i.status='TRADING')
		UNION ALL SELECT w.asset_id,a.ticker,'watch',CASE WHEN EXISTS (
			SELECT 1 FROM monitor_demand m WHERE m.asset_id=w.asset_id AND m.source='manual'
			AND m.requested_at<=?1 AND (m.expires_at=0 OR m.expires_at>?1)
		) THEN 2 ELSE 3 END,w.updated_at,0 FROM watch w JOIN asset a ON a.id=w.asset_id
		WHERE w.watched=1 AND w.updated_at<=?1 AND EXISTS (SELECT 1 FROM instrument i WHERE i.asset_id=a.id AND i.status='TRADING')
		UNION ALL SELECT n.asset_id,a.ticker,'news',3,n.requested_at,n.expires_at FROM news_monitor_request n JOIN asset a ON a.id=n.asset_id
		WHERE n.expires_at>?1 AND n.requested_at<=?1
		AND NOT EXISTS(SELECT 1 FROM monitor_demand m WHERE m.asset_id=n.asset_id AND m.source='manual')
		AND EXISTS(SELECT 1 FROM instrument i WHERE i.asset_id=a.id AND i.status='TRADING')`, now)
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

type MonitorMarketPlan struct {
	State               string `json:"state"`
	InstrumentID        string `json:"instrument_id,omitempty"`
	Symbol              string `json:"symbol,omitempty"`
	OpenInterestQuality string `json:"open_interest_quality,omitempty"`
	FundingQuality      string `json:"funding_quality,omitempty"`
	SampleAvailableAt   int64  `json:"sample_available_at,omitempty"`
}

type MonitorAssetPlan struct {
	market.MonitorAllocation
	Markets map[market.Kind]MonitorMarketPlan `json:"markets"`
}

func (store *Store) MonitorPoolPlan(ctx context.Context, now int64) ([]market.MonitorAllocation, map[string]int, error) {
	counts := make(map[string]int, 2)
	var pool []market.MonitorAllocation
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		var err error
		pool, err = monitorPool(ctx, tx, now)
		if err != nil {
			return err
		}
		for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
			available, err := monitorInstruments(ctx, tx, kind)
			if err != nil {
				return err
			}
			key := "spot"
			if kind == market.Perpetual {
				key = "perpetual"
			}
			counts[key] = len(selectMonitorTargets(pool, available, market.DefaultCollectorLimit, 2))
		}
		return nil
	})
	return pool, counts, err
}

func (store *Store) MonitorAssetPlan(ctx context.Context, id, now int64) (MonitorAssetPlan, error) {
	assetID := strconv.FormatInt(id, 10)
	result := MonitorAssetPlan{Markets: make(map[market.Kind]MonitorMarketPlan, 2)}
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		result.MonitorAllocation = market.MonitorAllocation{AssetID: assetID, Requested: 1, Assigned: 1, Sources: []string{}}
		err := tx.QueryRowContext(ctx, `SELECT ticker FROM asset WHERE id=?`, id).Scan(&result.Ticker)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		pool, err := monitorPool(ctx, tx, now)
		if err != nil {
			return err
		}
		for _, row := range pool {
			if row.AssetID == assetID {
				result.MonitorAllocation = row
				break
			}
		}
		for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
			available, err := monitorInstruments(ctx, tx, kind)
			if err != nil {
				return err
			}
			target, ok := available[assetID]
			if !ok {
				result.Markets[kind] = MonitorMarketPlan{State: "no_trading_instrument"}
				continue
			}
			plan := MonitorMarketPlan{InstrumentID: strconv.FormatInt(target.ID, 10), Symbol: target.Symbol, State: "level1"}
			if result.Assigned >= 2 {
				plan.State = "collector_capacity"
				targets := selectMonitorTargets(pool, available, market.DefaultCollectorLimit, 2)
				if slices.ContainsFunc(targets, func(item BarTarget) bool { return item.ID == target.ID }) {
					plan.State = "selected"
				}
			} else if result.Requested > 1 {
				plan.State = "pool_capacity"
			}
			if kind == market.Perpetual {
				var sample market.DerivativeSample
				err := tx.QueryRowContext(ctx, `SELECT observed_at,funding_observed_at,available_at FROM derivative_sample
					WHERE instrument_id=? AND available_at<=? ORDER BY observed_at DESC LIMIT 1`, target.ID, now).
					Scan(&sample.ObservedAt, &sample.FundingObservedAt, &sample.AvailableAt)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				plan.OpenInterestQuality, plan.FundingQuality = market.DerivativeQualities(sample, now)
				plan.SampleAvailableAt = sample.AvailableAt
			}
			result.Markets[kind] = plan
		}
		return nil
	})
	return result, err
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
			WHERE monitor_demand.level<>excluded.level`, id, level, now)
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
