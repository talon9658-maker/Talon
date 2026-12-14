package storage

import (
	"context"
	"database/sql"
	"errors"
	"talon/internal/market"
	"time"
)

func attachEpisode(ctx context.Context, tx *sql.Tx, instrument, eventID int64, phase string, candidate market.AnomalyCandidate) error {
	var episode int64
	if phase == "recovered" {
		err := tx.QueryRowContext(ctx, `SELECT em.episode_id FROM anomaly_event e JOIN anomaly_episode_member em ON em.event_id=e.id
			WHERE e.instrument_id=? AND e.kind=? AND e.phase='triggered' AND e.observed_at<? ORDER BY e.id DESC LIMIT 1`, instrument, candidate.Kind, candidate.ObservedAt).Scan(&episode)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	} else {
		direction := "neutral"
		if candidate.Kind != "volume_spike" {
			if candidate.Value > 0 {
				direction = "up"
			} else if candidate.Value < 0 {
				direction = "down"
			}
		}
		var asset int64
		if err := tx.QueryRowContext(ctx, `SELECT asset_id FROM instrument WHERE id=?`, instrument).Scan(&asset); err != nil {
			return err
		}
		stamp := candidate.AvailableAt
		err := tx.QueryRowContext(ctx, `SELECT id FROM anomaly_episode WHERE asset_id=? AND direction=? AND start_at<=? AND end_at>?
			ORDER BY start_at DESC,id DESC LIMIT 1`, asset, direction, stamp, stamp).Scan(&episode)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRowContext(ctx, `INSERT INTO anomaly_episode(asset_id,direction,start_at,end_at) VALUES(?,?,?,?) RETURNING id`, asset, direction, stamp, stamp+int64(5*time.Minute/time.Millisecond)).Scan(&episode)
		}
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO anomaly_episode_member VALUES(?,?)`, eventID, episode)
	return err
}

type Episode struct {
	ID        string         `json:"id"`
	AssetID   string         `json:"asset_id"`
	Ticker    string         `json:"ticker"`
	Direction string         `json:"direction"`
	StartAt   int64          `json:"start_at"`
	EndAt     int64          `json:"end_at"`
	Members   []AnomalyEvent `json:"members"`
}

func (store *Store) Episodes(ctx context.Context, limit int) ([]Episode, error) {
	rows, err := store.db.QueryContext(ctx, `WITH newest AS (SELECT * FROM anomaly_episode ORDER BY start_at DESC,id DESC LIMIT ?)
		SELECT p.id,p.asset_id,a.ticker,p.direction,p.start_at,p.end_at,e.id,i.id,i.kind,i.symbol,e.kind,e.phase,e.observed_at,e.available_at,e.value,e.baseline,e.threshold,e.rule_version
		FROM newest p JOIN anomaly_episode_member em ON em.episode_id=p.id JOIN anomaly_event e ON e.id=em.event_id
		JOIN instrument i ON i.id=e.instrument_id JOIN asset a ON a.id=p.asset_id ORDER BY p.start_at DESC,p.id DESC,e.observed_at,e.id`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Episode, 0)
	for rows.Next() {
		var episode Episode
		var event AnomalyEvent
		if err := rows.Scan(&episode.ID, &episode.AssetID, &episode.Ticker, &episode.Direction, &episode.StartAt, &episode.EndAt,
			&event.ID, &event.InstrumentID, &event.Market, &event.Symbol, &event.Kind, &event.Phase, &event.ObservedAt, &event.AvailableAt, &event.Value, &event.Baseline, &event.Threshold, &event.RuleVersion); err != nil {
			return nil, err
		}
		event.AssetID = episode.AssetID
		if len(result) == 0 || result[len(result)-1].ID != episode.ID {
			result = append(result, episode)
		}
		last := &result[len(result)-1]
		last.Members = append(last.Members, event)
	}
	return result, rows.Err()
}
