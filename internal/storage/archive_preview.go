package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"time"
)

type ArchivePreview struct {
	AsOf         int64                `json:"as_of"`
	SpaceLimited bool                 `json:"space_limited"`
	Tiers        []ArchiveTierPreview `json:"tiers"`
}

type ArchiveTierPreview struct {
	SourceInterval int64                   `json:"source_interval_ms"`
	TargetInterval int64                   `json:"target_interval_ms"`
	StandardDays   int64                   `json:"standard_days"`
	FocusedDays    int64                   `json:"focused_days"`
	Sample         *ArchiveFragmentPreview `json:"sample"`
}

type ArchiveFragmentPreview struct {
	State         string         `json:"state"`
	From          int64          `json:"from_at"`
	To            int64          `json:"to_at"`
	SourceBytes   int64          `json:"source_bytes"`
	Rows          int            `json:"rows"`
	CandidateRows int            `json:"candidate_rows"`
	RetainedRows  int            `json:"retained_rows"`
	NewCoarseRows int            `json:"new_coarse_rows"`
	KeepReasons   map[string]int `json:"keep_reasons"`
}

var ErrPreviewBusy = errors.New("archive preview busy")

func (store *Store) PreviewArchive(ctx context.Context, now time.Time) (ArchivePreview, error) {
	if !store.previewMu.TryLock() {
		return ArchivePreview{}, ErrPreviewBusy
	}
	defer store.previewMu.Unlock()
	if !store.archiveMu.TryRLock() {
		return ArchivePreview{}, ErrPreviewBusy
	}
	defer store.archiveMu.RUnlock()
	result := ArchivePreview{AsOf: now.UnixMilli(), Tiers: make([]ArchiveTierPreview, 0, len(archiveRetention))}
	space, err := store.StorageUse(ctx)
	if err != nil {
		return result, err
	}
	result.SpaceLimited = !archiveScratchAllowed(space, compactionScratch)
	root, err := os.OpenRoot(store.dataDir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	for _, tier := range archiveRetention {
		entry := ArchiveTierPreview{SourceInterval: tier.input, TargetInterval: tier.output, StandardDays: tier.standardDays, FocusedDays: tier.focusDays}
		id, span, source, err := store.findArchiveCandidate(ctx, tier, result.AsOf, 0)
		if errors.Is(err, sql.ErrNoRows) {
			result.Tiers = append(result.Tiers, entry)
			continue
		}
		if err != nil {
			return result, err
		}
		sample := &ArchiveFragmentPreview{State: "unreadable", From: span.from, To: span.to, SourceBytes: source.size, Rows: source.count}
		entry.Sample = sample
		rows, err := readCompactionSource(root, source)
		if err == nil {
			plan, err := store.planArchiveCompaction(ctx, id, rows, span, tier, result.AsOf)
			if err != nil {
				return result, err
			}
			sample.State = "evaluated"
			sample.CandidateRows = len(rows) - len(plan.retained)
			sample.RetainedRows = len(plan.retained)
			sample.NewCoarseRows = len(plan.added)
			sample.KeepReasons = plan.keepReasons
		}
		result.Tiers = append(result.Tiers, entry)
	}
	return result, ctx.Err()
}
