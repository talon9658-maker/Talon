package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type LogoTarget struct {
	ID     int64
	Ticker string
	Source string
	Digest string
}

func (store *Store) DueLogos(ctx context.Context, now time.Time) ([]LogoTarget, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT a.id,a.ticker,COALESCE(l.source,''),COALESCE(l.sha256,'')
 FROM asset a LEFT JOIN watch w ON w.asset_id=a.id LEFT JOIN asset_logo l ON l.asset_id=a.id
 WHERE (l.next_retry_at IS NULL OR l.next_retry_at<=?) AND (w.watched=1 OR EXISTS
 (SELECT 1 FROM instrument i WHERE i.asset_id=a.id AND i.status='TRADING'))
 ORDER BY COALESCE(w.watched,0) DESC,a.id LIMIT 32`, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var targets []LogoTarget
	for rows.Next() {
		var item LogoTarget
		if err := rows.Scan(&item.ID, &item.Ticker, &item.Source, &item.Digest); err != nil {
			return nil, err
		}
		targets = append(targets, item)
	}
	return targets, rows.Err()
}

func logoPath(id int64, digest string) string {
	return fmt.Sprintf("asset-logos/%d-%s.png", id, digest)
}

func (store *Store) SaveLogo(ctx context.Context, target LogoTarget, source, url string, data []byte, now time.Time) error {
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	path := logoPath(target.ID, digest)
	dest := filepath.Join(store.dataDir, path)
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(dest), ".logo-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), dest); err != nil {
		return err
	}
	_, err = store.db.ExecContext(ctx, `INSERT INTO asset_logo(asset_id,source,source_url,local_path,sha256,status,updated_at,next_retry_at)
 VALUES(?,?,?,?,?,'ready',?,?) ON CONFLICT(asset_id) DO UPDATE SET source=excluded.source,source_url=excluded.source_url,
 local_path=excluded.local_path,sha256=excluded.sha256,status='ready',updated_at=excluded.updated_at,next_retry_at=excluded.next_retry_at`,
		target.ID, source, url, path, digest, now.UnixMilli(), now.Add(30*24*time.Hour).UnixMilli())
	if err == nil && target.Digest != "" && target.Digest != digest {
		_ = os.Remove(filepath.Join(store.dataDir, logoPath(target.ID, target.Digest)))
	}
	return err
}

func (store *Store) RetryLogo(ctx context.Context, id int64, retry time.Time) error {
	_, err := store.db.ExecContext(ctx, `INSERT INTO asset_logo(asset_id,status,next_retry_at) VALUES(?,'retry',?)
 ON CONFLICT(asset_id) DO UPDATE SET status='retry',next_retry_at=excluded.next_retry_at`, id, retry.UnixMilli())
	return err
}

func (store *Store) AssetLogo(ctx context.Context, id int64) ([]byte, string, error) {
	var digest string
	err := store.db.QueryRowContext(ctx, `SELECT sha256 FROM asset_logo WHERE asset_id=? AND sha256<>''`, id).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(filepath.Join(store.dataDir, logoPath(id, digest)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, "", ErrNotFound
	}
	return data, digest, nil
}

// Backups include the catalog but may omit regenerable logo files.
func (store *Store) CheckLogoCache(ctx context.Context) error {
	rows, err := store.db.QueryContext(ctx, `SELECT asset_id FROM asset_logo WHERE sha256<>''`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, _, err := store.AssetLogo(ctx, id); errors.Is(err, ErrNotFound) {
			if _, err := store.db.ExecContext(ctx, `DELETE FROM asset_logo WHERE asset_id=?`, id); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}
