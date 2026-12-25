package storage

import (
	"context"
	"database/sql"
	"talon/internal/market"
	"time"
)

type RadarStats struct{ BidDrop, FundingAbs, OIChange *float64 }

type SpotScoreSample struct {
	Hour               int64    `json:"hour"`
	SampledAt          int64    `json:"sampled_at"`
	Opportunity        *float64 `json:"opportunity"`
	Risk               *float64 `json:"risk"`
	PreviewOpportunity *float64 `json:"preview_opportunity"`
	PreviewRisk        *float64 `json:"preview_risk"`
}

func (store *Store) SpotScoresAtHour(ctx context.Context, hour int64) (map[int64]*SpotScoreSample, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT instrument_id,sampled_at,opportunity,risk,preview_opportunity,preview_risk
		FROM spot_radar_history WHERE hour_at=?`, hour)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[int64]*SpotScoreSample)
	for rows.Next() {
		var id int64
		item := &SpotScoreSample{Hour: hour}
		if err := rows.Scan(&id, &item.SampledAt, &item.Opportunity, &item.Risk, &item.PreviewOpportunity, &item.PreviewRisk); err != nil {
			return nil, err
		}
		result[id] = item
	}
	return result, rows.Err()
}

func (store *Store) SaveSpotScores(ctx context.Context, stamp int64, scores map[int64]*market.SpotRadar) error {
	hour := stamp - stamp%market.RadarHour
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		for id, score := range scores {
			if score.Opportunity.Value == nil && score.Risk.Value == nil && score.PreviewOpportunity.Value == nil && score.PreviewRisk.Value == nil {
				continue
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO spot_radar_history VALUES(?,?,?,?,?,?,?)
				ON CONFLICT(instrument_id,hour_at) DO UPDATE SET sampled_at=excluded.sampled_at,
				opportunity=excluded.opportunity, risk=excluded.risk, preview_opportunity=excluded.preview_opportunity,
				preview_risk=excluded.preview_risk WHERE excluded.sampled_at>spot_radar_history.sampled_at`,
				id, hour, stamp, score.Opportunity.Value, score.Risk.Value, score.PreviewOpportunity.Value, score.PreviewRisk.Value)
			if err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM spot_radar_history WHERE hour_at<=?", hour-market.RadarHistoryHours*market.RadarHour)
		return err
	})
}

func (store *Store) SpotScoreHistory(ctx context.Context, id, now int64) ([]SpotScoreSample, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT hour_at,sampled_at,opportunity,risk,preview_opportunity,preview_risk
		FROM spot_radar_history WHERE instrument_id=? AND hour_at>? AND sampled_at<=? ORDER BY hour_at`, id, now-market.RadarHistoryHours*market.RadarHour, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []SpotScoreSample{}
	for rows.Next() {
		var item SpotScoreSample
		if err := rows.Scan(&item.Hour, &item.SampledAt, &item.Opportunity, &item.Risk, &item.PreviewOpportunity, &item.PreviewRisk); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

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
			if _, err := tx.ExecContext(ctx, `INSERT INTO radar_stat(asset_id,metric,hour_at,available_at,value) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, asset, item.key, hour, stamp, *item.value); err != nil {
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
