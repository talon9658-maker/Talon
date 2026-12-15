package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"
)

func CreatePreUpgradeBackup(ctx context.Context, source string) (string, error) {
	path := filepath.Join(source, "talon.db")
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("upgrade requires an existing TALON SQLite file")
	}
	db, err := sql.Open("sqlite", sqliteURI(path, "ro"))
	if err != nil {
		return "", err
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	plan, err := inspectMigrations(ctx, db, migrations)
	if err != nil {
		return "", err
	}
	if plan.current == "" || len(plan.pending) == 0 {
		return "", errors.New("upgrade requires an older supported TALON schema")
	}
	store := &Store{db: db, dataDir: source}
	name, _, err := store.createBackupSnapshot(ctx, time.Now(), false, false, "pre_upgrade", plan.current)
	if err != nil {
		return "", err
	}
	return filepath.Join(source, "backups", name), nil
}
