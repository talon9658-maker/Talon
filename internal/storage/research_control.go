package storage

import (
	"context"
	"errors"
	"time"
)

type ResearchStatus struct {
	Paused    bool  `json:"paused"`
	Revision  int64 `json:"revision"`
	UpdatedAt int64 `json:"updated_at"`
}

func (store *Store) ResearchStatus() ResearchStatus {
	store.researchMu.Lock()
	defer store.researchMu.Unlock()
	return store.research
}

func (store *Store) SetResearchPaused(ctx context.Context, paused bool, revision int64, now time.Time) (ResearchStatus, error) {
	store.researchMu.Lock()
	defer store.researchMu.Unlock()
	if err := ctx.Err(); err != nil {
		return store.research, err
	}
	if revision != store.research.Revision {
		return store.research, ErrConflict
	}
	if paused == store.research.Paused {
		return store.research, nil
	}
	stamp := max(store.research.UpdatedAt, now.UnixMilli())
	result, err := store.db.ExecContext(ctx, `UPDATE research_control SET paused=?,revision=revision+1,updated_at=? WHERE singleton=1 AND revision=?`, paused, stamp, revision)
	if err != nil {
		return store.research, err
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		return store.research, errors.Join(ErrConflict, err)
	}
	store.research = ResearchStatus{Paused: paused, Revision: revision + 1, UpdatedAt: stamp}
	if paused && store.researchCancel != nil {
		store.researchCancel()
		store.researchGate, store.researchCancel = nil, nil
	}
	return store.research, nil
}

func (store *Store) BeginOptionalResearch(parent context.Context) (context.Context, context.CancelFunc, bool) {
	store.researchMu.Lock()
	defer store.researchMu.Unlock()
	if store.research.Paused || parent.Err() != nil {
		return nil, nil, false
	}
	if store.researchGate == nil {
		store.researchGate, store.researchCancel = context.WithCancel(context.Background())
	}
	operation, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(store.researchGate, cancel)
	return operation, func() { stop(); cancel() }, true
}
