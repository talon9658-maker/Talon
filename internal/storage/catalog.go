package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"talon/internal/market"
)

func (store *Store) SaveCatalog(ctx context.Context, venue string, kind market.Kind, listings []market.Listing, observed time.Time) error {
	if len(listings) == 0 {
		return errors.New("empty catalog snapshot")
	}
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO venue(code) VALUES(?) ON CONFLICT DO NOTHING`, venue); err != nil {
			return err
		}
		var venueID int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM venue WHERE code=?`, venue).Scan(&venueID); err != nil {
			return err
		}
		stamp := observed.UnixMilli()
		result, err := tx.ExecContext(ctx, `INSERT INTO catalog_watermark VALUES(?,?,?)
			ON CONFLICT(venue_id,kind) DO UPDATE SET refreshed_at=excluded.refreshed_at
			WHERE excluded.refreshed_at>catalog_watermark.refreshed_at`, venueID, kind, stamp)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil || changed == 0 {
			return err
		}
		seen := make(map[string]struct{}, len(listings))
		for _, listing := range listings {
			if _, exists := seen[listing.Symbol]; exists {
				return fmt.Errorf("duplicate listing %q", listing.Symbol)
			}
			seen[listing.Symbol] = struct{}{}
			if err := saveListing(ctx, tx, venueID, kind, listing, stamp); err != nil {
				return fmt.Errorf("listing %s: %w", listing.Symbol, err)
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE instrument SET status='UNKNOWN'
			WHERE venue_id=? AND kind=? AND last_seen_at<? AND status NOT IN ('UNKNOWN','DELISTED')`, venueID, kind, stamp)
		return err
	})
}

func saveListing(ctx context.Context, tx *sql.Tx, venueID int64, kind market.Kind, listing market.Listing, stamp int64) error {
	if listing.AssetKey == "" || listing.Symbol == "" || listing.Ticker == "" || listing.Tick == "" || listing.Step == "" || listing.Multiplier == "" {
		return errors.New("incomplete listing")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO asset(asset_key,ticker) VALUES(?,?) ON CONFLICT DO NOTHING`, listing.AssetKey, listing.Ticker); err != nil {
		return err
	}
	var assetID, instrumentID, storedAssetID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM asset WHERE asset_key=?`, listing.AssetKey).Scan(&assetID); err != nil {
		return err
	}
	err := tx.QueryRowContext(ctx, `INSERT INTO instrument(venue_id,asset_id,kind,symbol,status,first_seen_at,last_seen_at)
		VALUES(?,?,?,?,?,?,?) ON CONFLICT(venue_id,kind,symbol) DO UPDATE SET status=excluded.status,last_seen_at=excluded.last_seen_at
		RETURNING id,asset_id`, venueID, assetID, kind, listing.Symbol, listing.Status, stamp, stamp).Scan(&instrumentID, &storedAssetID)
	if err != nil {
		return err
	}
	if storedAssetID != assetID {
		return errors.New("listing reuses a symbol for a different asset")
	}
	var version int
	var tick, step, multiplier string
	err = tx.QueryRowContext(ctx, `SELECT version,tick,step,multiplier FROM instrument_rule WHERE instrument_id=? ORDER BY version DESC LIMIT 1`, instrumentID).Scan(&version, &tick, &step, &multiplier)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if tick == listing.Tick && step == listing.Step && multiplier == listing.Multiplier {
		return nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO instrument_rule VALUES(?,?,?,?,?,?)`, instrumentID, version+1, listing.Tick, listing.Step, listing.Multiplier, stamp)
	return err
}

func (store *Store) Instruments(ctx context.Context, kind market.Kind, after int64, limit int) ([]market.Instrument, error) {
	return store.FilteredInstruments(ctx, CatalogFilter{Kind: kind}, after, limit)
}

func (store *Store) WatchedSymbols(ctx context.Context, kind market.Kind, limit, offset int) ([]string, int, error) {
	var total int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM watch w
		JOIN instrument i ON i.asset_id=w.asset_id
		WHERE w.watched=1 AND i.kind=? AND i.status='TRADING'`, kind).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := store.db.QueryContext(ctx, `SELECT i.symbol FROM watch w
		JOIN instrument i ON i.asset_id=w.asset_id
		WHERE w.watched=1 AND i.kind=? AND i.status='TRADING'
		ORDER BY i.id LIMIT ? OFFSET ?`, kind, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	symbols := make([]string, 0)
	for rows.Next() {
		var symbol string
		if err := rows.Scan(&symbol); err != nil {
			return nil, 0, err
		}
		symbols = append(symbols, symbol)
	}
	return symbols, total, rows.Err()
}

type CatalogFilter struct {
	Kind          market.Kind
	Status        string
	Search        string
	InstrumentIDs []int64
}

func (filter CatalogFilter) parameters(after int64, limit int) []any {
	return []any{filter.Kind, filter.Status, strings.ToUpper(filter.Search), after, limit}
}

const catalogMatch = `(?1='' OR i.kind=?1) AND (?2='' OR i.status=?2)
	AND (?3='' OR instr(upper(a.ticker),?3)>0 OR instr(upper(i.symbol),?3)>0)`

func (store *Store) FilteredInstruments(ctx context.Context, filter CatalogFilter, after int64, limit int) ([]market.Instrument, error) {
	query := `SELECT i.id,a.id,i.kind,i.symbol,a.ticker,i.status,r.tick,r.step,r.multiplier,r.version,
		COALESCE(w.watched,0),COALESCE(w.revision,0),COALESCE(l.sha256,'')
		FROM instrument i JOIN asset a ON a.id=i.asset_id
		JOIN instrument_rule r ON r.instrument_id=i.id AND r.version=(SELECT MAX(version) FROM instrument_rule WHERE instrument_id=i.id)
		LEFT JOIN watch w ON w.asset_id=a.id
		LEFT JOIN asset_logo l ON l.asset_id=a.id
		WHERE i.id>?4 AND ` + catalogMatch
	params := filter.parameters(after, limit)
	if len(filter.InstrumentIDs) > 0 {
		ids, err := json.Marshal(filter.InstrumentIDs)
		if err != nil {
			return nil, err
		}
		query += ` AND i.id IN (SELECT CAST(value AS BIGINT) FROM json_each(?6))`
		params = append(params, string(ids))
	}
	rows, err := store.db.QueryContext(ctx, query+` ORDER BY i.id LIMIT ?5`, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]market.Instrument, 0)
	for rows.Next() {
		var item market.Instrument
		if err := rows.Scan(&item.ID, &item.AssetID, &item.Kind, &item.Symbol, &item.Ticker, &item.Status, &item.Tick, &item.Step, &item.Multiplier, &item.RuleVersion, &item.Watched, &item.WatchRevision, &item.LogoSHA256); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (store *Store) Assets(ctx context.Context, filter CatalogFilter, after int64, limit int) ([]market.Asset, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT a.id,a.asset_key,a.ticker,coalesce(w.watched,0),coalesce(w.revision,0),coalesce(l.sha256,'')
		FROM asset a LEFT JOIN watch w ON w.asset_id=a.id
		LEFT JOIN asset_logo l ON l.asset_id=a.id
		WHERE a.id>?4 AND EXISTS (SELECT 1 FROM instrument i WHERE i.asset_id=a.id AND `+catalogMatch+`)
		ORDER BY a.id LIMIT ?5`, filter.parameters(after, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]market.Asset, 0)
	for rows.Next() {
		var item market.Asset
		if err := rows.Scan(&item.ID, &item.Key, &item.Ticker, &item.Watched, &item.WatchRevision, &item.LogoSHA256); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (store *Store) SetWatch(ctx context.Context, assetID string, watched bool, revision int) (market.Watch, error) {
	id, err := strconv.ParseInt(assetID, 10, 64)
	if err != nil || id <= 0 {
		return market.Watch{}, ErrNotFound
	}
	var response market.Watch
	err = transact(ctx, store.db, func(tx *sql.Tx) error {
		var err error
		response, err = updateWatch(ctx, tx, id, watched, revision, time.Now().UnixMilli())
		return err
	})
	return response, err
}

const MaxWatchBatch = 50

var ErrInvalidWatchBatch = errors.New("invalid watch batch")

type WatchTarget struct {
	Watched  bool   `json:"watched"`
	AssetID  string `json:"asset_id"`
	Revision int    `json:"revision"`
}

type WatchResult struct {
	AssetID string `json:"asset_id"`
	market.Watch
}

func (store *Store) SetWatchBatch(ctx context.Context, targets []WatchTarget) ([]WatchResult, error) {
	if len(targets) == 0 || len(targets) > MaxWatchBatch {
		return nil, ErrInvalidWatchBatch
	}
	ids := make([]int64, len(targets))
	seen := make(map[int64]struct{}, len(targets))
	for index, target := range targets {
		id, err := strconv.ParseInt(target.AssetID, 10, 64)
		if err != nil || id <= 0 || target.Revision < 0 {
			return nil, ErrInvalidWatchBatch
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, ErrInvalidWatchBatch
		}
		seen[id] = struct{}{}
		ids[index] = id
	}
	results := make([]WatchResult, 0, len(targets))
	stamp := time.Now().UnixMilli()
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		for index, id := range ids {
			watch, err := updateWatch(ctx, tx, id, targets[index].Watched, targets[index].Revision, stamp)
			if err != nil {
				return err
			}
			results = append(results, WatchResult{AssetID: strconv.FormatInt(id, 10), Watch: watch})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

func updateWatch(ctx context.Context, tx *sql.Tx, id int64, watched bool, revision int, stamp int64) (market.Watch, error) {
	var response market.Watch
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(w.watched,0),COALESCE(w.revision,0) FROM asset a LEFT JOIN watch w ON w.asset_id=a.id WHERE a.id=?`, id).Scan(&response.Watched, &response.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return response, ErrNotFound
	}
	if err != nil {
		return response, err
	}
	if response.Revision != revision {
		return response, ErrConflict
	}
	if response.Watched == watched {
		return response, nil
	}
	response = market.Watch{Watched: watched, Revision: revision + 1}
	_, err = tx.ExecContext(ctx, `INSERT INTO watch VALUES(?,?,?,?) ON CONFLICT(asset_id) DO UPDATE SET watched=excluded.watched,revision=excluded.revision,updated_at=excluded.updated_at`, id, response.Watched, response.Revision, stamp)
	return response, err
}

func (store *Store) TradingSymbols(ctx context.Context, kind market.Kind) ([]string, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT i.symbol FROM instrument i JOIN venue v ON v.id=i.venue_id WHERE v.code='binance' AND i.kind=? AND i.status='TRADING'`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var symbols []string
	for rows.Next() {
		var symbol string
		if err := rows.Scan(&symbol); err != nil {
			return nil, err
		}
		symbols = append(symbols, symbol)
	}
	return symbols, rows.Err()
}
