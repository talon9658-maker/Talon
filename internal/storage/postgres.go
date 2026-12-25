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
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed postgres_migrations/*.sql
var postgresMigrations embed.FS

const postgresVersionTable = "postgres_schema_migration"

func (store *Store) DatabaseHealth(ctx context.Context) (string, error) {
	if store.postgresDSN == "" {
		return "sqlite", nil
	}
	return "postgres", store.db.PingContext(ctx)
}

func OpenPostgres(ctx context.Context, directory, dsn string) (*Store, error) {
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	config, err := pgxConfig(dsn)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(postgresConnector{stdlib.GetConnector(*config)})
	// Serialize application transactions as with SQLite, preserving the semantics
	// of read/modify/write workflows. Navicat has a separate server connection.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := checkPostgresSchema(ctx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	store := &Store{db: db, dataDir: absolute, postgresDSN: dsn}
	if err := db.QueryRowContext(ctx, "SELECT paused,revision,updated_at FROM research_control WHERE singleton=1").Scan(&store.research.Paused, &store.research.Revision, &store.research.UpdatedAt); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return store, nil
}

func pgxConfig(dsn string) (*pgx.ConnConfig, error) {
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid TALON PostgreSQL connection configuration")
	}
	config.DefaultQueryExecMode = pgx.QueryExecModeExec
	if config.RuntimeParams == nil {
		config.RuntimeParams = make(map[string]string)
	}
	config.RuntimeParams["search_path"] = "public"
	return config, nil
}

func postgresScripts() ([]migrationScript, error) {
	paths, err := fs.Glob(postgresMigrations, "postgres_migrations/*.sql")
	if err != nil || len(paths) == 0 {
		return nil, errors.New("missing PostgreSQL migration scripts")
	}
	scripts := make([]migrationScript, 0, len(paths))
	for _, path := range paths {
		body, err := postgresMigrations.ReadFile(path)
		if err != nil {
			return nil, err
		}
		body = bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
		scripts = append(scripts, migrationScript{name: path, canonical: body, digest: fmt.Sprintf("%x", sha256.Sum256(body))})
	}
	return scripts, nil
}

func checkPostgresSchema(ctx context.Context, db *sql.DB) error {
	scripts, err := postgresScripts()
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT version,sha256 FROM "+postgresVersionTable+" ORDER BY version")
	if err != nil {
		return fmt.Errorf("read PostgreSQL migration history: %w", err)
	}
	defer rows.Close()
	for _, script := range scripts {
		var version, digest string
		if !rows.Next() {
			return errors.Join(ErrUpgradeRequired, rows.Err())
		}
		if err := rows.Scan(&version, &digest); err != nil {
			return err
		}
		if version != script.name || digest != script.digest {
			return fmt.Errorf("PostgreSQL migration history mismatch at %s", script.name)
		}
	}
	if rows.Next() {
		return errors.New("PostgreSQL schema is newer than this TALON build")
	}
	return rows.Err()
}
