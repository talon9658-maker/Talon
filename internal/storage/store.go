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
	ErrNotFound        = errors.New("asset not found")
	ErrConflict        = errors.New("watch revision conflict")
	ErrUpgradeRequired = errors.New("database requires a side-by-side upgrade")
)

type Store struct {
	db              *sql.DB
	dataDir         string
	postgresDSN     string
	archiveMu       sync.RWMutex
	previewMu       sync.Mutex
	compactionAfter [len(archiveRetention)]int64
	compactionNext  int
	backupMu        sync.Mutex
	spaceMu         sync.Mutex
	spaceAt         time.Time
	spacePaused     bool
	researchMu      sync.Mutex
	research        ResearchStatus
	researchGate    context.Context
	researchCancel  context.CancelFunc
	depth           *market.DepthCache
	externalTargets []ExternalTarget
}

func (store *Store) AttachDepthCache(cache *market.DepthCache) { store.depth = cache }

func Open(ctx context.Context, path string) (*Store, error) {
	return openStore(ctx, path, true)
}

func OpenCurrent(ctx context.Context, path string) (*Store, error) {
	return openStore(ctx, path, false)
}

func openStore(ctx context.Context, path string, allowUpgrade bool) (*Store, error) {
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
	plan, err := inspectMigrations(ctx, db, migrations)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if !allowUpgrade && plan.current != "" && len(plan.pending) > 0 {
		return nil, errors.Join(ErrUpgradeRequired, db.Close())
	}
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil || mode != "wal" {
		if err == nil {
			err = fmt.Errorf("SQLite journal mode is %q", mode)
		}
		return nil, errors.Join(err, db.Close())
	}
	if err := applyMigrations(ctx, db, plan.pending); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	store := &Store{db: db, dataDir: filepath.Dir(absolute)}
	if err := db.QueryRowContext(ctx, `SELECT paused,revision,updated_at FROM research_control WHERE singleton=1`).Scan(&store.research.Paused, &store.research.Revision, &store.research.UpdatedAt); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return store, nil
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

func (store *Store) Close() error {
	store.researchMu.Lock()
	if store.researchCancel != nil {
		store.researchCancel()
	}
	store.researchMu.Unlock()
	return store.db.Close()
}

func migrate(ctx context.Context, db *sql.DB, scripts fs.FS) error {
	plan, err := inspectMigrations(ctx, db, scripts)
	if err != nil {
		return err
	}
	return applyMigrations(ctx, db, plan.pending)
}

type migrationScript struct {
	name, digest string
	canonical    []byte
}

type migrationPlan struct {
	current string
	pending []migrationScript
}

func inspectMigrations(ctx context.Context, db *sql.DB, scripts fs.FS) (migrationPlan, error) {
	var plan migrationPlan
	entries, err := fs.Glob(scripts, "migrations/*.sql")
	if err != nil || len(entries) == 0 {
		return plan, fmt.Errorf("missing migration scripts: %v", err)
	}
	var hasHistory, hasObjects bool
	err = db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sqlite_schema WHERE name='schema_migration' AND type='table'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*' AND name<>'schema_migration')`).Scan(&hasHistory, &hasObjects)
	if err != nil {
		return plan, err
	}
	var applied []migrationScript
	if hasHistory {
		rows, err := db.QueryContext(ctx, `SELECT version,sha256 FROM schema_migration ORDER BY version`)
		if err != nil {
			return plan, err
		}
		defer rows.Close()
		for rows.Next() {
			var known migrationScript
			if err := rows.Scan(&known.name, &known.digest); err != nil {
				return plan, err
			}
			applied = append(applied, known)
			if len(applied) > len(entries) {
				return plan, errors.New("database schema is newer than this TALON build")
			}
		}
		if err := rows.Err(); err != nil {
			return plan, err
		}
	}
	if len(applied) == 0 && hasObjects {
		return plan, errors.New("database has application objects but no TALON migration history")
	}
	for index, name := range entries {
		body, err := fs.ReadFile(scripts, name)
		if err != nil {
			return plan, err
		}
		canonical := bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
		digest := fmt.Sprintf("%x", sha256.Sum256(canonical))
		if index < len(applied) {
			windowsDigest := fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(canonical, []byte("\n"), []byte("\r\n"))))
			if known := applied[index]; known.name != name || (known.digest != digest && known.digest != windowsDigest) {
				return plan, fmt.Errorf("migration history mismatch: %s", name)
			}
			plan.current = name
			continue
		}
		plan.pending = append(plan.pending, migrationScript{name: name, digest: digest, canonical: canonical})
	}
	return plan, nil
}

func applyMigrations(ctx context.Context, db *sql.DB, pending []migrationScript) error {
	if len(pending) == 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migration (
		version TEXT PRIMARY KEY, sha256 TEXT NOT NULL, applied_at INTEGER NOT NULL
	) STRICT`); err != nil {
		return err
	}
	for _, script := range pending {
		if err := transact(ctx, db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(script.canonical)); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO schema_migration VALUES(?,?,?)`, script.name, script.digest, time.Now().UnixMilli())
			return err
		}); err != nil {
			return fmt.Errorf("migration %s: %w", script.name, err)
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
