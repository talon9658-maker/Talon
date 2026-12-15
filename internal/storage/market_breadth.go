package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"time"

	"talon/internal/market"
)

const breadthWindow = (5 * time.Minute) / time.Millisecond
const breadthMinimumAssets = 20
const breadthCoveragePercent = 80
const breadthDirectionPercent = 30

type MarketBreadthExample struct {
	AssetID string      `json:"asset_id"`
	Symbol  string      `json:"symbol"`
	Market  market.Kind `json:"market"`
	Change  float64     `json:"change"`
}

type MarketBreadthSample struct {
	Version     int                    `json:"version"`
	ObservedAt  int64                  `json:"observed_at"`
	AvailableAt int64                  `json:"available_at"`
	WindowAt    int64                  `json:"window_at"`
	Status      string                 `json:"status"`
	Direction   string                 `json:"direction,omitempty"`
	Universe    int                    `json:"universe"`
	Eligible    int                    `json:"eligible"`
	Up          int                    `json:"up"`
	Down        int                    `json:"down"`
	Examples    []MarketBreadthExample `json:"examples,omitempty"`
	Sectors     []SectorBreadth        `json:"sectors,omitempty"`
}

type breadthHit struct {
	id      int64
	example MarketBreadthExample
}

type breadthTrigger struct {
	up, down int64
}

func (store *Store) RecordPriceScan(ctx context.Context, now time.Time, sourcesReady bool, spot, perpetual map[string][]market.AnomalyCandidate) error {
	stamp := now.UnixMilli()
	observed := stamp / 60000 * 60000
	sample := MarketBreadthSample{Version: 1, ObservedAt: observed, AvailableAt: stamp, WindowAt: observed / int64(breadthWindow) * int64(breadthWindow), Status: "sources_unavailable"}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		var previous int64
		if err := tx.QueryRowContext(ctx, `SELECT observed_at FROM market_breadth_latest WHERE singleton=1`).Scan(&previous); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if previous >= observed {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT i.id,i.asset_id,i.kind,i.symbol,a.ticker FROM instrument i JOIN venue v ON v.id=i.venue_id JOIN asset a ON a.id=i.asset_id
			WHERE v.code='binance' AND i.status='TRADING' ORDER BY i.asset_id,i.kind='SPOT' DESC,i.id`)
		if err != nil {
			return err
		}
		var lastAsset int64
		var rising, falling []breadthHit
		preferred := make(map[int64]sectorAsset)
		batch := map[int64][]market.AnomalyCandidate{}
		for rows.Next() {
			var id int64
			var assetID int64
			var ticker string
			var entry MarketBreadthExample
			if err := rows.Scan(&id, &assetID, &entry.Market, &entry.Symbol, &ticker); err != nil {
				return errors.Join(err, rows.Close())
			}
			series := spot
			if entry.Market == market.Perpetual {
				series = perpetual
			}
			candidates := series[entry.Symbol]
			if len(candidates) > 0 {
				batch[id] = candidates
			}
			if assetID == lastAsset {
				continue
			}
			lastAsset = assetID
			entry.AssetID = strconv.FormatInt(assetID, 10)
			sample.Universe++
			preferred[assetID] = sectorAsset{sample: breadthHit{id, entry}, ticker: ticker}
			if len(candidates) == 0 {
				continue
			}
			point := candidates[0]
			if point.ObservedAt != observed || point.AvailableAt > stamp || point.Kind != "scan_price_up" || math.IsNaN(point.Value) || math.IsInf(point.Value, 0) {
				continue
			}
			sample.Eligible++
			entry.Change = point.Value
			preferred[assetID] = sectorAsset{sample: breadthHit{id, entry}, ticker: ticker, eligible: true}
			if entry.Change >= .05 {
				rising = append(rising, breadthHit{id, entry})
			} else if entry.Change <= -.05 {
				falling = append(falling, breadthHit{id, entry})
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for id, candidates := range batch {
			for _, candidate := range candidates {
				if err := applyAnomaly(ctx, tx, id, candidate, store.depth); err != nil {
					return err
				}
			}
		}
		if sample.Universe == 0 {
			return nil
		}
		var recentlyTriggered map[int64]breadthTrigger
		if len(rising)+len(falling) > 0 {
			recentlyTriggered, err = recentMarketTriggers(ctx, tx, observed, stamp)
			if err != nil {
				return err
			}
		}
		confirmed := func(list []breadthHit, direction string) []MarketBreadthExample {
			var result []MarketBreadthExample
			for _, candidate := range list {
				trigger := recentlyTriggered[candidate.id]
				if direction == "up" && trigger.up > 0 || direction == "down" && trigger.down > 0 {
					result = append(result, candidate.example)
				}
			}
			return result
		}
		up, down := confirmed(rising, "up"), confirmed(falling, "down")
		sample.Up, sample.Down = len(up), len(down)
		if sourcesReady {
			sample.Status = "coverage_insufficient"
			if sample.Eligible >= breadthMinimumAssets && sample.Eligible*100 >= sample.Universe*breadthCoveragePercent {
				sample.Status = "ready"
			}
		}
		sample.Sectors, err = recordSectorBreadth(ctx, tx, sample, preferred, recentlyTriggered, sourcesReady)
		if err != nil {
			return err
		}
		body, err := json.Marshal(sample)
		if err != nil {
			return err
		}
		updated, err := tx.ExecContext(ctx, `INSERT INTO market_breadth_latest VALUES(1,?,?) ON CONFLICT(singleton) DO UPDATE SET observed_at=excluded.observed_at,sample=excluded.sample
			WHERE excluded.observed_at>market_breadth_latest.observed_at`, observed, string(body))
		if err != nil {
			return err
		}
		count, err := updated.RowsAffected()
		if err != nil || count == 0 {
			return err
		}
		if sample.Status == "ready" {
			for _, side := range []struct {
				direction string
				entries   []MarketBreadthExample
			}{{"up", up}, {"down", down}} {
				if len(side.entries)*100 < sample.Eligible*breadthDirectionPercent {
					continue
				}
				report := sample
				report.Sectors = nil
				report.Direction = side.direction
				slices.SortFunc(side.entries, func(left, right MarketBreadthExample) int {
					if order := cmp.Compare(math.Abs(right.Change), math.Abs(left.Change)); order != 0 {
						return order
					}
					return cmp.Compare(left.Symbol, right.Symbol)
				})
				report.Examples = side.entries[:min(len(side.entries), 8)]
				encoded, err := json.Marshal(report)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO market_breadth_report VALUES(?,?,?) ON CONFLICT DO NOTHING`, sample.WindowAt, report.Direction, string(encoded)); err != nil {
					return err
				}
			}
		}
		if observed%int64(breadthWindow) == 0 {
			_, err = tx.ExecContext(ctx, `DELETE FROM market_breadth_report WHERE window_at<?`, sample.WindowAt-(30*24*time.Hour).Milliseconds())
		}
		return err
	})
}

func recentMarketTriggers(ctx context.Context, tx *sql.Tx, observed, stamp int64) (map[int64]breadthTrigger, error) {
	rows, err := tx.QueryContext(ctx, `SELECT instrument_id,kind,observed_at FROM anomaly_event WHERE phase='triggered'
		AND kind IN ('scan_price_up','scan_price_down') AND observed_at>? AND observed_at<=? AND available_at<=?`, observed-int64(breadthWindow), observed, stamp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]breadthTrigger{}
	for rows.Next() {
		var id, at int64
		var kind string
		if err := rows.Scan(&id, &kind, &at); err != nil {
			return nil, err
		}
		trigger := result[id]
		if kind == "scan_price_up" {
			trigger.up = max(trigger.up, at)
		} else {
			trigger.down = max(trigger.down, at)
		}
		result[id] = trigger
	}
	return result, rows.Err()
}

func (store *Store) MarketBreadth(ctx context.Context) (*MarketBreadthSample, []MarketBreadthSample, error) {
	reports := make([]MarketBreadthSample, 0)
	var sample *MarketBreadthSample
	var body string
	if err := store.db.QueryRowContext(ctx, `SELECT sample FROM market_breadth_latest WHERE singleton=1`).Scan(&body); err == nil {
		if err := json.Unmarshal([]byte(body), &sample); err != nil {
			return nil, nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	rows, err := store.db.QueryContext(ctx, `SELECT sample FROM market_breadth_report ORDER BY window_at DESC,direction LIMIT 30`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var report MarketBreadthSample
		if err := rows.Scan(&body); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(body), &report); err != nil {
			return nil, nil, err
		}
		reports = append(reports, report)
	}
	return sample, reports, rows.Err()
}
