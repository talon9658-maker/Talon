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

const sectorMinimumAssets = 3
const sectorVolumeLimit = 512
const sectorMinute = int64(60000)

type SectorBreadth struct {
	Version       int                    `json:"version"`
	Tag           string                 `json:"tag"`
	Status        string                 `json:"status"`
	Universe      int                    `json:"universe"`
	Eligible      int                    `json:"eligible"`
	Up            int                    `json:"up"`
	Down          int                    `json:"down"`
	MedianReturn  *float64               `json:"median_return"`
	BTCSpread     *float64               `json:"btc_spread"`
	VolumeChange  *float64               `json:"volume_change"`
	VolumeMembers int                    `json:"volume_members"`
	VolumeEnd     int64                  `json:"volume_end"`
	ObservedAt    int64                  `json:"observed_at"`
	Direction     string                 `json:"direction,omitempty"`
	Examples      []MarketBreadthExample `json:"examples,omitempty"`
}

type sectorAsset struct {
	sample   breadthHit
	ticker   string
	eligible bool
}

type sectorGroup struct {
	result  SectorBreadth
	members []sectorMember
}

type sectorMember struct {
	breadthHit
	since int64
}

func recordSectorBreadth(ctx context.Context, tx *sql.Tx, total MarketBreadthSample, assets map[int64]sectorAsset, triggered map[int64]breadthTrigger, sourcesReady bool) ([]SectorBreadth, error) {
	rows, err := tx.QueryContext(ctx, `SELECT asset_id,sector_code,valid_from_at FROM sector_member
		WHERE valid_from_at<=?1 AND (valid_to_at IS NULL OR valid_to_at>?1)`, total.ObservedAt)
	if err != nil {
		return nil, err
	}
	groups := map[string]*sectorGroup{}
	for rows.Next() {
		var id, since int64
		var tag string
		if err := rows.Scan(&id, &tag, &since); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		asset, exists := assets[id]
		if !exists {
			continue
		}
		group := groups[tag]
		if group == nil {
			group = &sectorGroup{result: SectorBreadth{Version: 1, Tag: tag, Status: "sources_unavailable", ObservedAt: total.ObservedAt, VolumeEnd: total.ObservedAt - sectorMinute}}
			groups[tag] = group
		}
		group.result.Universe++
		if asset.eligible {
			group.members = append(group.members, sectorMember{asset.sample, since})
			group.result.Eligible++
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	var btc *float64
	for _, asset := range assets {
		if asset.eligible && asset.ticker == "BTC" && asset.sample.example.Market == market.Spot && asset.sample.example.Symbol == "BTCUSDT" {
			btc = &asset.sample.example.Change
			break
		}
	}
	volumeIDs := map[int64]bool{}
	for _, group := range groups {
		if sourcesReady {
			group.result.Status = "coverage_insufficient"
			if group.result.Eligible >= sectorMinimumAssets && group.result.Eligible*100 >= group.result.Universe*breadthCoveragePercent {
				group.result.Status = "ready"
				for _, member := range group.members {
					volumeIDs[member.id] = true
				}
			}
		}
	}
	volumes, err := readSectorVolumes(ctx, tx, volumeIDs, total.ObservedAt-sectorMinute, total.AvailableAt)
	if err != nil {
		return nil, err
	}
	reports := make([]SectorBreadth, 0, len(groups))
	for _, group := range groups {
		result := group.result
		if result.Status == "ready" {
			var up, down []MarketBreadthExample
			var currentVolume, priorVolume float64
			changes := make([]float64, 0, len(group.members))
			for _, member := range group.members {
				example := member.example
				changes = append(changes, example.Change)
				if example.Change >= .05 && triggered[member.id].up >= member.since {
					up = append(up, example)
				} else if example.Change <= -.05 && triggered[member.id].down >= member.since {
					down = append(down, example)
				}
				if value, exists := volumes[member.id]; exists {
					result.VolumeMembers++
					currentVolume += value.current
					priorVolume += value.previous
				}
			}
			slices.Sort(changes)
			middle := len(changes) / 2
			median := changes[middle]
			if len(changes)%2 == 0 {
				median = changes[middle-1]/2 + median/2
			}
			result.MedianReturn, result.Up, result.Down = &median, len(up), len(down)
			if btc != nil {
				spread := median - *btc
				if !math.IsInf(spread, 0) {
					result.BTCSpread = &spread
				}
			}
			if result.VolumeMembers >= sectorMinimumAssets && result.VolumeMembers*100 >= result.Universe*breadthCoveragePercent && priorVolume > 0 {
				value := currentVolume/priorVolume - 1
				if !math.IsInf(value, 0) && !math.IsNaN(value) {
					result.VolumeChange = &value
				}
			}
			if err := freezeSectorReports(ctx, tx, total.WindowAt, result, up, down); err != nil {
				return nil, err
			}
		}
		reports = append(reports, result)
	}
	slices.SortFunc(reports, func(left, right SectorBreadth) int {
		if (left.Status == "ready") != (right.Status == "ready") {
			if left.Status == "ready" {
				return -1
			}
			return 1
		}
		if count := cmp.Compare(max(right.Up, right.Down)*left.Eligible, max(left.Up, left.Down)*right.Eligible); count != 0 {
			return count
		}
		if left.MedianReturn != nil && right.MedianReturn != nil {
			if change := cmp.Compare(math.Abs(*right.MedianReturn), math.Abs(*left.MedianReturn)); change != 0 {
				return change
			}
		}
		return cmp.Compare(left.Tag, right.Tag)
	})
	if total.ObservedAt%int64(breadthWindow) == 0 {
		_, err = tx.ExecContext(ctx, `DELETE FROM sector_breadth_report WHERE window_at<? OR (window_at,sector_code,direction) IN (
			SELECT window_at,sector_code,direction FROM sector_breadth_report ORDER BY window_at DESC,sector_code DESC,direction DESC LIMIT 9223372036854775807 OFFSET 3000)`, total.WindowAt-(30*24*time.Hour).Milliseconds())
	}
	return reports, err
}

func freezeSectorReports(ctx context.Context, tx *sql.Tx, window int64, result SectorBreadth, up, down []MarketBreadthExample) error {
	for _, side := range []struct {
		direction string
		members   []MarketBreadthExample
	}{{"up", up}, {"down", down}} {
		if len(side.members) < 2 || len(side.members)*100 < result.Eligible*breadthDirectionPercent {
			continue
		}
		slices.SortFunc(side.members, func(left, right MarketBreadthExample) int {
			if change := cmp.Compare(math.Abs(right.Change), math.Abs(left.Change)); change != 0 {
				return change
			}
			return cmp.Compare(left.Symbol, right.Symbol)
		})
		result.Direction, result.Examples = side.direction, side.members[:min(8, len(side.members))]
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sector_breadth_report VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, window, result.Tag, result.Direction, string(encoded)); err != nil {
			return err
		}
	}
	return nil
}

type sectorVolume struct {
	current, previous float64
	count             int
}

func readSectorVolumes(ctx context.Context, tx *sql.Tx, ids map[int64]bool, end, asOf int64) (map[int64]sectorVolume, error) {
	if len(ids) == 0 || len(ids) > sectorVolumeLimit {
		return nil, nil
	}
	list := make([]int64, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	keys, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `WITH points AS (SELECT b.instrument_id,b.open_at,max(b.available_at) AS visible
		FROM json_each(?1) i JOIN bar_revision b ON b.instrument_id=CAST(i.value AS BIGINT) WHERE b.interval_ms=60000
		AND b.open_at>=?2 AND b.open_at<?3 AND b.available_at<=?4 GROUP BY b.instrument_id,b.open_at)
		SELECT p.instrument_id,p.open_at,b.quote_volume FROM points p JOIN bar_revision b
		ON b.instrument_id=p.instrument_id AND b.interval_ms=60000 AND b.open_at=p.open_at AND b.available_at=p.visible ORDER BY p.instrument_id,p.open_at`, string(keys), end-10*sectorMinute, end, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make(map[int64]sectorVolume, len(ids))
	for rows.Next() {
		var id, open int64
		var raw string
		if err := rows.Scan(&id, &open, &raw); err != nil {
			return nil, err
		}
		volume, err := strconv.ParseFloat(raw, 64)
		if err != nil || volume < 0 || math.IsNaN(volume) || math.IsInf(volume, 0) {
			continue
		}
		one := values[id]
		one.count++
		if open >= end-5*sectorMinute {
			one.current += volume
		} else {
			one.previous += volume
		}
		values[id] = one
	}
	for id, value := range values {
		if value.count != 10 || math.IsInf(value.current, 0) || math.IsInf(value.previous, 0) {
			delete(values, id)
		}
	}
	return values, rows.Err()
}

func (store *Store) SectorBreadthReports(ctx context.Context) ([]SectorBreadth, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT sample FROM sector_breadth_report ORDER BY window_at DESC,sector_code,direction LIMIT 30`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]SectorBreadth, 0)
	for rows.Next() {
		var content string
		var report SectorBreadth
		if err := rows.Scan(&content); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(content), &report); err != nil {
			return nil, err
		}
		result = append(result, report)
	}
	return result, rows.Err()
}
