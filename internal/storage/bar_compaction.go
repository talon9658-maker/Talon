package storage

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"talon/internal/market"
)

const (
	compactionMinute  int64 = 60000
	compactionBucket  int64 = 5 * compactionMinute
	compactionScratch int64 = 2*archiveFileLimit + 1<<20
)

type retentionTier struct {
	input, output           int64
	standardDays, focusDays int64
}

var archiveRetention = [...]retentionTier{
	{compactionMinute, compactionBucket, 30, 180},
	{compactionBucket, 15 * compactionMinute, 180, 365},
	{15 * compactionMinute, 60 * compactionMinute, 365, 730},
	{60 * compactionMinute, 240 * compactionMinute, 1095, 1095},
}

type ArchiveCompaction struct {
	SourceInterval int64
	TargetInterval int64
	RemovedRows    int
	SavedBytes     int64
}

type compactionSpan struct {
	from int64
	to   int64
}

type ArchiveCompactionStatus struct {
	SourceInterval int64 `json:"source_interval_ms"`
	TargetInterval int64 `json:"target_interval_ms"`
	RemovedRows    int   `json:"removed_rows"`
	SavedBytes     int64 `json:"saved_bytes"`
	From           int64 `json:"from_at"`
	To             int64 `json:"to_at"`
	CompletedAt    int64 `json:"completed_at"`
	PendingCleanup bool  `json:"pending_cleanup"`
}

func (store *Store) LatestArchiveCompaction(ctx context.Context, sourceInterval int64) (*ArchiveCompactionStatus, error) {
	var status ArchiveCompactionStatus
	query := `SELECT source_interval_ms,target_interval_ms,removed_rows,saved_bytes,from_at,to_at,completed_at,unlinked=0 FROM bar_compaction`
	var args []any
	if sourceInterval > 0 {
		query += ` WHERE source_interval_ms=?`
		args = append(args, sourceInterval)
	}
	err := store.db.QueryRowContext(ctx, query+` ORDER BY completed_at DESC,old_path DESC LIMIT 1`, args...).
		Scan(&status.SourceInterval, &status.TargetInterval, &status.RemovedRows, &status.SavedBytes, &status.From, &status.To, &status.CompletedAt, &status.PendingCleanup)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &status, nil
}

type archiveWriter struct {
	step int64
	rows []archiveRow
	file partition
}

type compactionQueries interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

var errCompactionProtectionChanged = errors.New("bar retention protection changed")

func (store *Store) CompactArchive(ctx context.Context, now time.Time) (ArchiveCompaction, error) {
	return store.compactArchive(ctx, now, func() error { return store.archiveScratchSpace(ctx, compactionScratch) })
}

func (store *Store) compactArchive(ctx context.Context, now time.Time, checkSpace func() error) (result ArchiveCompaction, err error) {
	store.archiveMu.Lock()
	defer store.archiveMu.Unlock()
	stamp := now.UnixMilli()
	root, err := os.OpenRoot(store.dataDir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	if _, _, err := store.recoverRetiredFragments(ctx, root); err != nil {
		return result, err
	}
	tierIndex, sourceID, span, source, err := store.pickArchiveCompaction(ctx, stamp)
	if err != nil || sourceID == 0 {
		return result, err
	}
	tier := archiveRetention[tierIndex]
	if err := checkSpace(); err != nil {
		return result, err
	}
	store.compactionNext = (tierIndex + 1) % len(archiveRetention)
	store.compactionAfter[tierIndex] = sourceID
	oldName := filepath.FromSlash(source.name)
	rows, err := readCompactionSource(root, source)
	if err != nil {
		return result, err
	}
	plan, err := store.planArchiveCompaction(ctx, sourceID, rows, span, tier, stamp)
	if err != nil || len(plan.affected) == 0 {
		return result, err
	}
	writers := []archiveWriter{{step: tier.input, rows: plan.retained}, {step: tier.output, rows: plan.added}}
	defer func() {
		for _, writer := range writers {
			if writer.file.name != "" {
				err = errors.Join(err, store.discardUnpublished(root, writer.file.name))
			}
		}
	}()
	saved := source.size
	for index := range writers {
		writer := &writers[index]
		if len(writer.rows) == 0 {
			continue
		}
		writer.file, err = stageArchive(ctx, root, writer.rows, writer.step)
		if err != nil {
			return result, err
		}
		saved -= writer.file.size
	}
	if saved <= 0 {
		return result, nil
	}
	removed := len(rows) - len(plan.retained)
	err = transact(ctx, store.db, func(tx *sql.Tx) error {
		for instrument, bounds := range plan.affected {
			protected, err := protectArchiveCompaction(ctx, tx, instrument, bounds, tier, stamp)
			if err != nil {
				return err
			}
			if protected != "" {
				return errCompactionProtectionChanged
			}
		}
		for _, writer := range writers {
			if len(writer.rows) > 0 {
				if err := insertPartition(ctx, tx, writer.step, writer.file, writer.rows); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM bar_partition_instrument WHERE partition_id=?`, sourceID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM bar_partition WHERE id=?`, sourceID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO bar_compaction(old_path,old_sha256,old_bytes,replacement_fine,replacement_coarse,from_at,to_at,removed_rows,preserved_rows,added_rows,saved_bytes,completed_at,source_interval_ms,target_interval_ms)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, source.name, source.digest, source.size, filepath.ToSlash(writers[0].file.name), filepath.ToSlash(writers[1].file.name),
			span.from, span.to, removed, len(plan.retained), len(plan.added), saved, stamp, tier.input, tier.output)
		return err
	})
	if errors.Is(err, errCompactionProtectionChanged) {
		return result, nil
	}
	if err != nil {
		store.compactionAfter[tierIndex] = sourceID - 1
		return result, err
	}
	for index := range writers {
		writers[index].file.name = ""
	}
	result = ArchiveCompaction{SourceInterval: tier.input, TargetInterval: tier.output, RemovedRows: removed}
	if err := root.Remove(oldName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	result.SavedBytes = saved
	_, err = store.db.ExecContext(ctx, `UPDATE bar_compaction SET unlinked=1 WHERE old_path=?`, source.name)
	return result, err
}

func readCompactionSource(root *os.Root, source partition) ([]archiveRow, error) {
	file, err := root.Open(filepath.FromSlash(source.name))
	if err != nil {
		return nil, err
	}
	rows, readErr := readArchiveFile(file, source)
	return rows, errors.Join(readErr, file.Close())
}

func (store *Store) pickArchiveCompaction(ctx context.Context, stamp int64) (int, int64, compactionSpan, partition, error) {
	for offset := range archiveRetention {
		index := (store.compactionNext + offset) % len(archiveRetention)
		tier := archiveRetention[index]
		sourceID, span, source, err := store.findArchiveCandidate(ctx, tier, stamp, store.compactionAfter[index])
		if errors.Is(err, sql.ErrNoRows) {
			store.compactionAfter[index] = 0
			continue
		}
		return index, sourceID, span, source, err
	}
	return 0, 0, compactionSpan{}, partition{}, nil
}

func (store *Store) findArchiveCandidate(ctx context.Context, tier retentionTier, stamp, after int64) (id int64, span compactionSpan, source partition, err error) {
	err = store.db.QueryRowContext(ctx, `SELECT id,from_at,to_at,path,sha256,rows,bytes,schema_version FROM bar_partition
		WHERE id>? AND interval_ms=? AND to_at<=? ORDER BY id LIMIT 1`, after, tier.input, stamp-tier.standardDays*dayMillis).
		Scan(&id, &span.from, &span.to, &source.name, &source.digest, &source.count, &source.size, &source.version)
	return id, span, source, err
}

func protectArchiveCompaction(ctx context.Context, db compactionQueries, instrument int64, span compactionSpan, tier retentionTier, now int64) (string, error) {
	var reason string
	err := db.QueryRowContext(ctx, `SELECT CASE
		WHEN EXISTS(SELECT 1 FROM monitor_demand m WHERE m.asset_id=i.asset_id AND m.source='manual') THEN 'manual_lock'
		WHEN (? > ? AND (EXISTS(SELECT 1 FROM watch w WHERE w.asset_id=i.asset_id AND w.watched=1)
			OR EXISTS(SELECT 1 FROM monitor_demand m WHERE m.asset_id=i.asset_id AND m.level>=3 AND (m.expires_at=0 OR m.expires_at>?))
			OR EXISTS(SELECT 1 FROM news_monitor_request n WHERE n.asset_id=i.asset_id AND n.expires_at>? AND n.requested_at<=?))) THEN 'focused_retention'
		WHEN EXISTS(SELECT 1 FROM strategy_signal s JOIN instrument base ON base.id=s.instrument_id
			WHERE (s.instrument_id=i.id OR (i.symbol='BTCUSDT' AND base.kind=i.kind AND base.venue_id=i.venue_id))
			AND s.cutoff_at>=? AND s.cutoff_at<? AND (s.cutoff_at>? OR EXISTS(SELECT 1 FROM strategy_track t WHERE t.signal_id=s.id AND t.due_at>?))) THEN 'signal_evidence'
		ELSE '' END FROM instrument i WHERE i.id=?`, span.to, now-tier.focusDays*dayMillis, now, now, now, span.from-7*dayMillis, span.to+30*dayMillis, span.from, span.from, instrument).Scan(&reason)
	return reason, err
}

type archiveCompactionPlan struct {
	retained, added []archiveRow
	affected        map[int64]compactionSpan
	keepReasons     map[string]int
}

func (plan *archiveCompactionPlan) keep(reason string, rows []archiveRow) {
	plan.retained = append(plan.retained, rows...)
	plan.keepReasons[reason] += len(rows)
}

func (store *Store) planArchiveCompaction(ctx context.Context, sourceID int64, rows []archiveRow, span compactionSpan, tier retentionTier, stamp int64) (archiveCompactionPlan, error) {
	plan := archiveCompactionPlan{affected: make(map[int64]compactionSpan), keepReasons: make(map[string]int)}
	for left := 0; left < len(rows); {
		right := left + 1
		instrument := rows[left].InstrumentID
		for right < len(rows) && rows[right].InstrumentID == instrument {
			right++
		}
		input := rows[left:right]
		bounds := compactionSpan{input[0].OpenAt, input[len(input)-1].OpenAt + tier.input}
		if bounds.from < span.from || bounds.to > span.to || bounds.from >= bounds.to {
			return plan, errors.New("bar fragment outside manifest bounds")
		}
		protected, err := protectArchiveCompaction(ctx, store.db, instrument, bounds, tier, stamp)
		if err != nil {
			return plan, err
		}
		if protected == "" {
			var overlap bool
			err = store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM bar_partition p JOIN bar_partition_instrument i ON i.partition_id=p.id
				WHERE i.instrument_id=?1 AND p.interval_ms=?2 AND p.id<>?3 AND p.from_at<?5 AND p.to_at>?4)
				OR EXISTS(SELECT 1 FROM bar_revision WHERE instrument_id=?1 AND interval_ms=?2 AND open_at>=?4 AND open_at<?5)
				OR EXISTS(SELECT 1 FROM bar_stage WHERE instrument_id=?1 AND interval_ms=?2 AND open_at>=?4 AND open_at<?5)`,
				instrument, tier.input, sourceID, bounds.from, bounds.to).Scan(&overlap)
			if err != nil {
				return plan, err
			}
			if overlap {
				protected = "overlapping_data"
			}
		}
		if protected != "" {
			plan.keep(protected, input)
			left = right
			continue
		}
		coarse, err := store.currentBars(ctx, instrument, tier.output, bounds.from-bounds.from%tier.output, bounds.to)
		if err != nil {
			return plan, err
		}
		known := make(map[int64]market.Bar, len(coarse))
		for _, bar := range coarse {
			known[bar.OpenAt] = bar
		}
		for first := 0; first < len(input); {
			start := input[first].OpenAt - input[first].OpenAt%tier.output
			stop := first + 1
			for stop < len(input) && input[stop].OpenAt < start+tier.output {
				stop++
			}
			group := input[first:stop]
			aggregate, valid := rollupArchiveGroup(group, tier, start, stamp)
			prior, exists := known[start]
			if !valid {
				plan.keep("incomplete_or_revised_bucket", group)
			} else if exists && !matchingAggregate(prior, aggregate, stamp) {
				plan.keep("coarse_bucket_conflict", group)
			} else {
				plan.affected[instrument] = bounds
				if !exists {
					plan.added = append(plan.added, aggregate)
				}
			}
			first = stop
		}
		left = right
	}
	return plan, nil
}

func rollupArchiveGroup(group []archiveRow, tier retentionTier, start, stamp int64) (archiveRow, bool) {
	var bars [5]market.Bar
	if len(group) == 0 || len(group) > len(bars) || len(group) != int(tier.output/tier.input) {
		return archiveRow{}, false
	}
	for index, row := range group {
		bars[index] = row.bar()
	}
	bucket, ok := market.RollupBars(bars[:len(group)], start, tier.input, tier.output, stamp)
	return archiveRow{InstrumentID: group[0].InstrumentID, OpenAt: bucket.OpenAt, AvailableAt: stamp,
		Open: bucket.Open, High: bucket.High, Low: bucket.Low, Close: bucket.Close, BaseVolume: bucket.BaseVolume, QuoteVolume: bucket.QuoteVolume}, ok
}

func matchingAggregate(prior market.Bar, aggregate archiveRow, stamp int64) bool {
	return prior.Closed && prior.AvailableAt <= stamp &&
		sameBarDecimal(prior.Open, aggregate.Open) && sameBarDecimal(prior.High, aggregate.High) &&
		sameBarDecimal(prior.Low, aggregate.Low) && sameBarDecimal(prior.Close, aggregate.Close) &&
		sameBarDecimal(prior.BaseVolume, aggregate.BaseVolume) && sameBarDecimal(prior.QuoteVolume, aggregate.QuoteVolume)
}

func sameBarDecimal(left, right string) bool {
	canonical := func(value string) string {
		whole, fraction, _ := strings.Cut(value, ".")
		return strings.TrimLeft(whole, "0") + "." + strings.TrimRight(fraction, "0")
	}
	return canonical(left) == canonical(right)
}
