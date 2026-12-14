package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"talon/internal/market"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrNotFound = errors.New("asset not found")
	ErrConflict = errors.New("watch revision conflict")
)

type Store struct {
	db              *sql.DB
	dataDir         string
	archiveMu       sync.RWMutex
	depth           *market.DepthCache
	externalTargets []ExternalTarget
}

func (store *Store) AttachDepthCache(cache *market.DepthCache) { store.depth = cache }

func Open(ctx context.Context, path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteURI(absolute, ""))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil || mode != "wal" {
		if err == nil {
			err = fmt.Errorf("SQLite journal mode is %q", mode)
		}
		return nil, errors.Join(err, db.Close())
	}
	if err := migrate(ctx, db, migrations); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db, dataDir: filepath.Dir(absolute)}, nil
}

func sqliteURI(path, mode string) string {
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	query := url.Values{"_pragma": {"busy_timeout(3000)", "foreign_keys(ON)", "synchronous(FULL)", "cache_size(-8192)"}}
	if mode != "" {
		query.Set("mode", mode)
	}
	return (&url.URL{Scheme: "file", Path: uriPath, RawQuery: query.Encode()}).String()
}

func (store *Store) Close() error { return store.db.Close() }

func migrate(ctx context.Context, db *sql.DB, scripts fs.FS) error {
	entries, err := fs.Glob(scripts, "migrations/*.sql")
	if err != nil || len(entries) == 0 {
		return fmt.Errorf("missing migration scripts: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migration (
		version TEXT PRIMARY KEY, sha256 TEXT NOT NULL, applied_at INTEGER NOT NULL
	) STRICT`); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT version, sha256 FROM schema_migration ORDER BY version`)
	if err != nil {
		return err
	}
	var applied []struct{ name, digest string }
	for rows.Next() {
		var name, digest string
		if err := rows.Scan(&name, &digest); err != nil {
			rows.Close()
			return err
		}
		applied = append(applied, struct{ name, digest string }{name, digest})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(applied) > len(entries) {
		return errors.New("database schema is newer than this TALON build")
	}
	for index, name := range entries {
		body, err := fs.ReadFile(scripts, name)
		if err != nil {
			return err
		}
		canonical := bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
		digest := fmt.Sprintf("%x", sha256.Sum256(canonical))
		if index < len(applied) {
			windowsDigest := fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(canonical, []byte("\n"), []byte("\r\n"))))
			if known := applied[index]; known.name != name || (known.digest != digest && known.digest != windowsDigest) {
				return fmt.Errorf("migration history mismatch: %s", name)
			}
			continue
		}
		if err := transact(ctx, db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(canonical)); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO schema_migration VALUES(?,?,?)`, name, digest, time.Now().UnixMilli())
			return err
		}); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

func transact(ctx context.Context, db *sql.DB, work func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}
