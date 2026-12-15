package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxAssetSectors = 8
const maxActiveSectors = 32

var ErrInvalidSectorTags = errors.New("invalid sector tags")
var ErrSectorLimit = errors.New("too many active sectors")

type SectorTags struct {
	Revision int      `json:"revision"`
	Tags     []string `json:"tags"`
}

type sectorTagQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (store *Store) SectorTags(ctx context.Context, assetID int64) (SectorTags, error) {
	result, _, err := readSectorTags(ctx, store.db, assetID)
	return result, err
}

func readSectorTags(ctx context.Context, query sectorTagQuery, assetID int64) (SectorTags, int64, error) {
	result := SectorTags{Tags: make([]string, 0)}
	rows, err := query.QueryContext(ctx, `SELECT coalesce(s.revision,0),coalesce(s.updated_at,0),coalesce(m.sector_code,'')
		FROM asset a LEFT JOIN sector_assignment s ON s.asset_id=a.id
		LEFT JOIN sector_member m ON m.asset_id=a.id AND m.valid_to_at IS NULL WHERE a.id=? ORDER BY m.sector_code`, assetID)
	if err != nil {
		return result, 0, err
	}
	defer rows.Close()
	var updated int64
	found := false
	for rows.Next() {
		var tag string
		if err := rows.Scan(&result.Revision, &updated, &tag); err != nil {
			return result, 0, err
		}
		found = true
		if tag != "" {
			result.Tags = append(result.Tags, tag)
		}
	}
	if err := rows.Err(); err != nil {
		return result, 0, err
	}
	if !found {
		return result, 0, ErrNotFound
	}
	return result, updated, nil
}

func (store *Store) SetSectorTags(ctx context.Context, assetID int64, revision int, tags []string, stamp int64) (SectorTags, error) {
	if assetID <= 0 || revision < 0 || stamp <= 0 || len(tags) > maxAssetSectors {
		return SectorTags{}, ErrInvalidSectorTags
	}
	canonical := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.Join(strings.Fields(strings.ToLower(tag)), " ")
		if tag == "" || utf8.RuneCountInString(tag) > 32 || strings.IndexFunc(tag, func(char rune) bool {
			return !unicode.IsLetter(char) && !unicode.IsNumber(char) && char != ' ' && char != '-' && char != '_'
		}) != -1 || slices.Contains(canonical, tag) {
			return SectorTags{}, ErrInvalidSectorTags
		}
		canonical = append(canonical, tag)
	}
	slices.Sort(canonical)
	var result SectorTags
	err := transact(ctx, store.db, func(tx *sql.Tx) error {
		current, updated, err := readSectorTags(ctx, tx, assetID)
		if err != nil {
			return err
		}
		if current.Revision != revision {
			return ErrConflict
		}
		if slices.Equal(current.Tags, canonical) {
			result = current
			return nil
		}
		var lastScan int64
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(observed_at),0) FROM market_breadth_latest`).Scan(&lastScan); err != nil {
			return err
		}
		if stamp <= updated || stamp <= lastScan {
			return ErrConflict
		}
		for _, tag := range current.Tags {
			if !slices.Contains(canonical, tag) {
				if _, err := tx.ExecContext(ctx, `UPDATE sector_member SET valid_to_at=? WHERE asset_id=? AND sector_code=? AND valid_to_at IS NULL`, stamp, assetID, tag); err != nil {
					return err
				}
			}
		}
		for _, tag := range canonical {
			if !slices.Contains(current.Tags, tag) {
				if _, err := tx.ExecContext(ctx, `INSERT INTO sector_member(asset_id,sector_code,valid_from_at) VALUES(?,?,?)`, assetID, tag, stamp); err != nil {
					return err
				}
			}
		}
		var active int
		if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT sector_code) FROM sector_member WHERE valid_to_at IS NULL`).Scan(&active); err != nil {
			return err
		}
		if active > maxActiveSectors {
			return ErrSectorLimit
		}
		result = SectorTags{Revision: revision + 1, Tags: canonical}
		_, err = tx.ExecContext(ctx, `INSERT INTO sector_assignment VALUES(?,?,?) ON CONFLICT(asset_id) DO UPDATE SET revision=excluded.revision,updated_at=excluded.updated_at`, assetID, result.Revision, stamp)
		return err
	})
	return result, err
}
