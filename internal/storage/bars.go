package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"talon/internal/market"
)

func (store *Store) InstrumentTarget(ctx context.Context, id int64) (market.Kind, string, error) {
	var kind market.Kind
	var symbol string
	err := store.db.QueryRowContext(ctx, `SELECT i.kind,i.symbol FROM instrument i JOIN venue v ON i.venue_id=v.id WHERE i.id=? AND v.code='binance'`, id).Scan(&kind, &symbol)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return kind, symbol, err
}

func (store *Store) SaveBars(ctx context.Context, id, step int64, bars []market.Bar) error {
	return store.saveBars(ctx, id, step, bars, nil)
}

func (store *Store) SaveBarBackfillPage(ctx context.Context, job BarBackfillJob, id, step int64, bars []market.Bar) error {
	return store.saveBars(ctx, id, step, bars, &job)
}

func (store *Store) saveBars(ctx context.Context, id, step int64, bars []market.Bar, job *BarBackfillJob) error {
	store.archiveMu.RLock()
	defer store.archiveMu.RUnlock()
	for _, bar := range bars {
		if err := bar.Validate(step); err != nil {
			return err
		}
	}
	if len(bars) == 0 {
		return nil
	}
	left, right := bars[0].OpenAt, bars[0].OpenAt
	for _, bar := range bars {
		left = min(left, bar.OpenAt)
		right = max(right, bar.OpenAt)
	}
	var ranges bool
	if err := store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM bar_partition p JOIN bar_partition_instrument i ON p.id=i.partition_id
		WHERE i.instrument_id=? AND p.interval_ms=? AND p.from_at<? AND p.to_at>?)`, id, step, right+step, left).Scan(&ranges); err != nil {
		return err
	}
	if ranges {
		archived, err := store.archivedBars(ctx, id, step, left, right+step, 1<<63-1)
		if err != nil {
			return err
		}
		latest := make(map[int64]market.Bar)
		for _, bar := range archived {
			chooseBar(latest, bar)
		}
		rows, err := store.db.QueryContext(ctx, `SELECT open_at,open_value,high_value,low_value,close_value,base_volume,quote_volume,closed,available_at
			FROM bar_stage WHERE instrument_id=? AND interval_ms=? AND open_at>=? AND open_at<=? ORDER BY open_at`, id, step, left, right)
		current, err := scanBars(rows, err)
		if err != nil {
			return err
		}
		for _, bar := range current {
			chooseBar(latest, bar)
		}
		filtered := make([]market.Bar, 0, len(bars))
		for _, bar := range bars {
			prior, exists := latest[bar.OpenAt]
			if exists && prior.Closed {
				if !bar.Closed || bar.AvailableAt <= prior.AvailableAt {
					continue
				}
				prior.AvailableAt = bar.AvailableAt
				if prior == bar {
					continue
				}
			}
			filtered = append(filtered, bar)
			chooseBar(latest, bar)
		}
		bars = filtered
	}
	if len(bars) == 0 {
		return nil
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		if job != nil {
			var running bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM bar_backfill_job WHERE id=? AND state='running' AND next_at=?)`, job.ID, job.Next).Scan(&running); err != nil || !running {
				return err
			}
		}
		statement, err := tx.PrepareContext(ctx, `INSERT INTO bar_stage VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(instrument_id,interval_ms,open_at) DO UPDATE SET
			open_value=excluded.open_value,high_value=excluded.high_value,low_value=excluded.low_value,close_value=excluded.close_value,
			base_volume=excluded.base_volume,quote_volume=excluded.quote_volume,closed=excluded.closed,available_at=excluded.available_at
			WHERE (excluded.closed>bar_stage.closed AND excluded.available_at>=bar_stage.available_at
			OR excluded.closed=bar_stage.closed AND excluded.available_at>bar_stage.available_at) AND (
			excluded.closed>bar_stage.closed OR excluded.open_value<>bar_stage.open_value OR excluded.high_value<>bar_stage.high_value OR
			excluded.low_value<>bar_stage.low_value OR excluded.close_value<>bar_stage.close_value OR
			excluded.base_volume<>bar_stage.base_volume OR excluded.quote_volume<>bar_stage.quote_volume)`)
		if err != nil {
			return err
		}
		defer statement.Close()
		for _, bar := range bars {
			if _, err := statement.ExecContext(ctx, id, step, bar.OpenAt, bar.Open, bar.High, bar.Low, bar.Close, bar.BaseVolume, bar.QuoteVolume, bar.Closed, bar.AvailableAt); err != nil {
				return err
			}
		}
		return nil
	})
}

type BarTarget struct {
	ID     int64
	Symbol string
	Tick   string
}

func (store *Store) TrackingTargets(ctx context.Context, kind market.Kind, now int64, limit int) ([]BarTarget, error) {
	rows, err := store.db.QueryContext(ctx, `WITH pending AS (
		SELECT i.id,i.symbol,i.venue_id,MIN(s.cutoff_at) AS oldest
		FROM strategy_track t JOIN strategy_signal s ON s.id=t.signal_id JOIN instrument i ON i.id=s.instrument_id
		LEFT JOIN strategy_track_result result ON (result.signal_id,result.horizon_ms)=(t.signal_id,t.horizon_ms)
		JOIN venue v ON v.id=i.venue_id
		WHERE v.code='binance' AND i.kind=? AND i.status='TRADING' AND result.signal_id IS NULL
		AND s.evaluated_at<=? AND t.due_at>=? GROUP BY i.id ORDER BY oldest,i.id LIMIT ?
	), targets AS (
		SELECT id,symbol,1 AS priority,oldest FROM pending UNION ALL
		SELECT btc.id,btc.symbol,0,MIN(p.oldest) FROM pending p JOIN instrument btc ON btc.venue_id=p.venue_id
		AND btc.kind=? AND btc.symbol='BTCUSDT' AND btc.status='TRADING' GROUP BY btc.id
	) SELECT id,symbol FROM targets GROUP BY id,symbol ORDER BY MIN(priority),MIN(oldest),id`, kind, now, now-60000, limit, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]BarTarget, 0, limit+1)
	for rows.Next() {
		var target BarTarget
		if err := rows.Scan(&target.ID, &target.Symbol); err != nil {
			return nil, err
		}
		result = append(result, target)
	}
	return result, rows.Err()
}

func (store *Store) MonitoredTargets(ctx context.Context, kind market.Kind, limit int) ([]BarTarget, error) {
	return store.MonitorTargetsAtLevel(ctx, kind, limit, 2)
}

func (store *Store) MonitorTargetsAtLevel(ctx context.Context, kind market.Kind, limit, level int) ([]BarTarget, error) {
	pool, err := store.MonitorPool(ctx, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	available, err := monitorInstruments(ctx, store.db, kind)
	if err != nil {
		return nil, err
	}
	return selectMonitorTargets(pool, available, limit, level), nil
}

type monitorQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func monitorInstruments(ctx context.Context, query monitorQueryer, kind market.Kind) (map[string]BarTarget, error) {
	rows, err := query.QueryContext(ctx, `SELECT i.id,i.symbol,i.asset_id,r.tick FROM instrument i
		JOIN venue v ON v.id=i.venue_id
		JOIN instrument_rule r ON r.instrument_id=i.id AND r.version=(SELECT MAX(version) FROM instrument_rule WHERE instrument_id=i.id)
		WHERE v.code='binance' AND i.kind=? AND i.status='TRADING' ORDER BY i.id`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	available := make(map[string]BarTarget)
	for rows.Next() {
		var target BarTarget
		var assetID string
		if err := rows.Scan(&target.ID, &target.Symbol, &assetID, &target.Tick); err != nil {
			return nil, err
		}
		if _, exists := available[assetID]; !exists {
			available[assetID] = target
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return available, nil
}

func selectMonitorTargets(pool []market.MonitorAllocation, available map[string]BarTarget, limit, level int) []BarTarget {
	var targets []BarTarget
	for _, entry := range pool {
		if target, ok := available[entry.AssetID]; ok && entry.Assigned >= level {
			targets = append(targets, target)
			if len(targets) == limit {
				break
			}
		}
	}
	return targets
}

func (store *Store) BarsAsOf(ctx context.Context, id, step, from, to, asOf int64) ([]market.Bar, error) {
	store.archiveMu.RLock()
	defer store.archiveMu.RUnlock()
	rows, err := store.db.QueryContext(ctx, `WITH versions AS (
		SELECT open_at,open_value,high_value,low_value,close_value,base_volume,quote_volume,1 AS closed,available_at,
		ROW_NUMBER() OVER(PARTITION BY open_at ORDER BY available_at DESC) AS position
		FROM bar_revision WHERE instrument_id=? AND interval_ms=? AND open_at>=? AND open_at<? AND available_at<=?
	) SELECT open_at,open_value,high_value,low_value,close_value,base_volume,quote_volume,closed,available_at
	FROM versions WHERE position=1 ORDER BY open_at`, id, step, from, to, asOf)
	local, err := scanBars(rows, err)
	if err != nil {
		return nil, err
	}
	return store.mergeArchive(ctx, id, step, from, to, asOf, local)
}

func (store *Store) Bars(ctx context.Context, id, step, from, to int64) ([]market.Bar, error) {
	store.archiveMu.RLock()
	defer store.archiveMu.RUnlock()
	return store.currentBars(ctx, id, step, from, to)
}

func (store *Store) currentBars(ctx context.Context, id, step, from, to int64) ([]market.Bar, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT open_at,open_value,high_value,low_value,close_value,base_volume,quote_volume,closed,available_at
		FROM bar_stage WHERE instrument_id=? AND interval_ms=? AND open_at>=? AND open_at<? ORDER BY open_at`, id, step, from, to)
	local, err := scanBars(rows, err)
	if err != nil {
		return nil, err
	}
	return store.mergeArchive(ctx, id, step, from, to, 1<<63-1, local)
}

func chooseBar(rows map[int64]market.Bar, bar market.Bar) {
	prior, exists := rows[bar.OpenAt]
	if !exists || (!prior.Closed && bar.Closed) || (bar.Closed == prior.Closed && bar.AvailableAt >= prior.AvailableAt) {
		rows[bar.OpenAt] = bar
	}
}

func (store *Store) mergeArchive(ctx context.Context, id, step, from, to, asOf int64, local []market.Bar) ([]market.Bar, error) {
	archived, err := store.archivedBars(ctx, id, step, from, to, asOf)
	if err != nil {
		return nil, err
	}
	if len(archived) == 0 {
		return local, nil
	}
	merged := make(map[int64]market.Bar, len(local)+len(archived))
	for _, bar := range archived {
		chooseBar(merged, bar)
	}
	for _, bar := range local {
		chooseBar(merged, bar)
	}
	result := make([]market.Bar, 0, len(merged))
	for _, bar := range merged {
		result = append(result, bar)
	}
	slices.SortFunc(result, func(left, right market.Bar) int {
		if left.OpenAt < right.OpenAt {
			return -1
		}
		if left.OpenAt > right.OpenAt {
			return 1
		}
		return 0
	})
	return result, nil
}

func scanBars(rows *sql.Rows, err error) ([]market.Bar, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]market.Bar, 0)
	for rows.Next() {
		var bar market.Bar
		if err := rows.Scan(&bar.OpenAt, &bar.Open, &bar.High, &bar.Low, &bar.Close, &bar.BaseVolume, &bar.QuoteVolume, &bar.Closed, &bar.AvailableAt); err != nil {
			return nil, err
		}
		result = append(result, bar)
	}
	return result, rows.Err()
}
