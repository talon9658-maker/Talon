package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const sectorTrackPeerLimit = 64
const sectorTrackPartitionLimit = 24

type sectorTrackGroup struct {
	Tag      string  `json:"tag"`
	Universe int     `json:"universe"`
	Peers    []int64 `json:"peers,omitempty"`
}

type sectorTrackSnapshot struct {
	Status string             `json:"status"`
	Groups []sectorTrackGroup `json:"groups,omitempty"`
}

type SectorTrackBenchmark struct {
	Version int                 `json:"version"`
	Status  string              `json:"status"`
	Groups  []SectorTrackResult `json:"groups"`
}

type SectorTrackResult struct {
	Tag           string `json:"tag"`
	Status        string `json:"status"`
	Universe      int    `json:"universe"`
	Eligible      int    `json:"eligible"`
	ArchiveMisses int    `json:"archive_misses"`
	Median        string `json:"median_return,omitempty"`
	Excess        string `json:"excess_return,omitempty"`
}

func freezeSectorTrack(ctx context.Context, tx *sql.Tx, signal, instrument, asOf int64) error {
	var asset, venue, watermark int64
	var kind string
	if err := tx.QueryRowContext(ctx, `SELECT i.asset_id,i.venue_id,i.kind,coalesce(w.refreshed_at,0)
		FROM instrument i LEFT JOIN catalog_watermark w ON (w.venue_id,w.kind)=(i.venue_id,i.kind) WHERE i.id=?`, instrument).
		Scan(&asset, &venue, &kind, &watermark); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT label.sector_code,peer.id FROM sector_member label LEFT JOIN sector_member member
		ON member.sector_code=label.sector_code AND member.asset_id<>label.asset_id AND member.valid_from_at<=?2
		AND (member.valid_to_at IS NULL OR member.valid_to_at>?2)
		LEFT JOIN instrument peer ON peer.asset_id=member.asset_id AND peer.venue_id=?3 AND peer.kind=?4 AND peer.status='TRADING'
		AND peer.first_seen_at<=?2 AND peer.last_seen_at<=?2 AND peer.id=(SELECT min(i.id) FROM instrument i
		WHERE i.asset_id=member.asset_id AND i.venue_id=?3 AND i.kind=?4 AND i.status='TRADING' AND i.first_seen_at<=?2 AND i.last_seen_at<=?2)
		WHERE label.asset_id=?1 AND label.valid_from_at<=?2 AND (label.valid_to_at IS NULL OR label.valid_to_at>?2)
		ORDER BY label.sector_code,peer.id`, asset, asOf, venue, kind)
	if err != nil {
		return err
	}
	snapshot := sectorTrackSnapshot{Status: "no_tags"}
	for rows.Next() {
		var tag string
		var peer sql.NullInt64
		if err := rows.Scan(&tag, &peer); err != nil {
			return errors.Join(err, rows.Close())
		}
		if len(snapshot.Groups) == 0 || snapshot.Groups[len(snapshot.Groups)-1].Tag != tag {
			snapshot.Groups = append(snapshot.Groups, sectorTrackGroup{Tag: tag})
		}
		group := &snapshot.Groups[len(snapshot.Groups)-1]
		if peer.Valid {
			group.Universe++
			if group.Universe <= sectorTrackPeerLimit {
				group.Peers = append(group.Peers, peer.Int64)
			} else {
				group.Peers = nil
			}
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(snapshot.Groups) == 0 {
		return nil
	}
	if watermark <= 0 || watermark > asOf || asOf-watermark > (15*time.Minute).Milliseconds() {
		snapshot.Status, snapshot.Groups = "catalog_unavailable", nil
	} else {
		snapshot.Status = "ready"
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO strategy_sector_snapshot VALUES(?,?)`, signal, string(encoded))
	return err
}

func (store *Store) evaluateSectorTrack(ctx context.Context, task TrackTask, asOf int64, target *big.Rat) (*SectorTrackBenchmark, error) {
	var encoded string
	err := store.db.QueryRowContext(ctx, `SELECT members FROM strategy_sector_snapshot WHERE signal_id=?`, task.Signal).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snapshot sectorTrackSnapshot
	if err := json.Unmarshal([]byte(encoded), &snapshot); err != nil {
		return nil, err
	}
	result := &SectorTrackBenchmark{Version: 1, Status: snapshot.Status, Groups: make([]SectorTrackResult, 0, len(snapshot.Groups))}
	if snapshot.Status != "ready" {
		return result, nil
	}
	peerIDs := make([]int64, 0, sectorTrackPeerLimit)
	groups := make([]sectorTrackGroup, 0, len(snapshot.Groups))
	for _, group := range snapshot.Groups {
		row := SectorTrackResult{Tag: group.Tag, Universe: group.Universe, Status: "coverage_insufficient"}
		switch {
		case group.Universe > sectorTrackPeerLimit:
			row.Status = "sample_limit"
		case group.Universe < sectorMinimumAssets:
		case target == nil:
			row.Status = "target_return_missing"
		default:
			candidate := slices.Clone(peerIDs)
			for _, id := range group.Peers {
				if !slices.Contains(candidate, id) {
					candidate = append(candidate, id)
				}
			}
			if len(candidate) > sectorTrackPeerLimit {
				row.Status = "sample_limit"
			} else {
				peerIDs = candidate
				groups = append(groups, group)
			}
		}
		result.Groups = append(result.Groups, row)
	}
	if len(peerIDs) == 0 {
		return result, nil
	}
	values, err := store.sectorPeerReturns(ctx, task, asOf, peerIDs)
	if err != nil {
		return nil, err
	}
	for index := range result.Groups {
		row := &result.Groups[index]
		for _, group := range groups {
			if row.Tag != group.Tag {
				continue
			}
			returns := make([]*big.Rat, 0, len(group.Peers))
			for _, id := range group.Peers {
				observation := values[id]
				if observation.unreadable {
					row.ArchiveMisses++
				}
				if observation.value != nil {
					returns = append(returns, observation.value)
				}
			}
			row.Eligible = len(returns)
			if row.Eligible < sectorMinimumAssets || row.Eligible*100 < row.Universe*breadthCoveragePercent {
				continue
			}
			slices.SortFunc(returns, func(left, right *big.Rat) int { return left.Cmp(right) })
			middle := row.Eligible / 2
			median := new(big.Rat).Set(returns[middle])
			if row.Eligible%2 == 0 {
				median.Add(median, returns[middle-1]).Quo(median, big.NewRat(2, 1))
			}
			row.Status, row.Median, row.Excess = "ready", median.FloatString(12), new(big.Rat).Sub(target, median).FloatString(12)
		}
	}
	return result, nil
}

type sectorPeerReturn struct {
	value      *big.Rat
	unreadable bool
}

func (store *Store) sectorPeerReturns(ctx context.Context, task TrackTask, asOf int64, ids []int64) (map[int64]sectorPeerReturn, error) {
	store.archiveMu.RLock()
	defer store.archiveMu.RUnlock()
	const minute = int64(time.Minute / time.Millisecond)
	anchors := [2]sectorAnchor{{task.From - minute, task.SignalAvailableAt}, {task.Due - minute, asOf}}
	keys, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := store.db.QueryContext(ctx, `SELECT p.value,
		(SELECT json_array(b.close_value,b.available_at) FROM bar_revision b WHERE b.instrument_id=CAST(p.value AS BIGINT) AND b.interval_ms=60000 AND b.open_at=?2 AND b.available_at<=?3 ORDER BY b.available_at DESC LIMIT 1),
		(SELECT json_array(b.close_value,b.available_at) FROM bar_revision b WHERE b.instrument_id=CAST(p.value AS BIGINT) AND b.interval_ms=60000 AND b.open_at=?4 AND b.available_at<=?5 ORDER BY b.available_at DESC LIMIT 1)
		FROM json_each(?1) p`, string(keys), anchors[0].open, anchors[0].visible, anchors[1].open, anchors[1].visible)
	if err != nil {
		return nil, err
	}
	endpoints := make(map[int64]*sectorEndpoints, len(ids))
	for rows.Next() {
		var id int64
		var local [2]sql.NullString
		if err := rows.Scan(&id, &local[0], &local[1]); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		one := &sectorEndpoints{}
		for index, point := range local {
			if !point.Valid {
				continue
			}
			values := [2]any{&one.closes[index], &one.visible[index]}
			if err := json.Unmarshal([]byte(point.String), &values); err != nil {
				return nil, errors.Join(err, rows.Close())
			}
		}
		endpoints[id] = one
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	if err := store.loadSectorArchivedCloses(ctx, string(keys), anchors, endpoints); err != nil {
		return nil, err
	}
	values := make(map[int64]sectorPeerReturn, len(ids))
	for id, one := range endpoints {
		if one.unreadable {
			values[id] = sectorPeerReturn{unreadable: true}
			continue
		}
		start, startOK := new(big.Rat).SetString(one.closes[0])
		end, endOK := new(big.Rat).SetString(one.closes[1])
		if startOK && endOK && start.Sign() > 0 && end.Sign() > 0 {
			values[id] = sectorPeerReturn{value: new(big.Rat).Sub(new(big.Rat).Quo(end, start), big.NewRat(1, 1))}
		}
	}
	return values, nil
}

type sectorAnchor struct {
	open, visible int64
}

type sectorEndpoints struct {
	closes     [2]string
	visible    [2]int64
	unreadable bool
}

func (store *Store) loadSectorArchivedCloses(ctx context.Context, keys string, anchors [2]sectorAnchor, endpoints map[int64]*sectorEndpoints) error {
	rows, err := store.db.QueryContext(ctx, `SELECT p.path,p.sha256,p.rows,p.bytes,p.schema_version,i.instrument_id
		FROM bar_partition p JOIN bar_partition_instrument i ON i.partition_id=p.id
		WHERE i.instrument_id IN (SELECT CAST(value AS BIGINT) FROM json_each(?1)) AND p.interval_ms=60000
		AND (p.from_at<=?2 AND p.to_at>?2 OR p.from_at<=?3 AND p.to_at>?3)
		ORDER BY p.id,i.instrument_id LIMIT ?4`, keys, anchors[0].open, anchors[1].open, sectorTrackPeerLimit*sectorTrackPartitionLimit+1)
	if err != nil {
		return err
	}
	type fragment struct {
		file partition
		ids  []int64
	}
	var fragments []fragment
	for rows.Next() {
		var file partition
		var id int64
		if err := rows.Scan(&file.name, &file.digest, &file.count, &file.size, &file.version, &id); err != nil {
			return errors.Join(err, rows.Close())
		}
		if len(fragments) == 0 || fragments[len(fragments)-1].file.name != file.name {
			fragments = append(fragments, fragment{file: file})
			if len(fragments) > sectorTrackPartitionLimit {
				if err := rows.Close(); err != nil {
					return err
				}
				for _, one := range endpoints {
					one.unreadable = true
				}
				return nil
			}
		}
		last := &fragments[len(fragments)-1]
		last.ids = append(last.ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(fragments) == 0 {
		return err
	}
	root, err := os.OpenRoot(store.dataDir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, one := range fragments {
		if err := ctx.Err(); err != nil {
			return err
		}
		file, err := root.Open(filepath.FromSlash(one.file.name))
		var bars []archiveRow
		if err == nil {
			bars, err = readArchiveFile(file, one.file)
			err = errors.Join(err, file.Close())
		}
		if err != nil {
			for _, id := range one.ids {
				endpoints[id].unreadable = true
			}
			continue
		}
		for _, bar := range bars {
			target := endpoints[bar.InstrumentID]
			if target == nil || target.unreadable {
				continue
			}
			for index, anchor := range anchors {
				if bar.OpenAt == anchor.open && bar.AvailableAt <= anchor.visible && bar.AvailableAt > target.visible[index] {
					target.closes[index], target.visible[index] = bar.Close, bar.AvailableAt
				}
			}
		}
	}
	return nil
}
