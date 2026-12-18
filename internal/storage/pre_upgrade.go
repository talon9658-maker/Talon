package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"time"
)

func UpgradeStatus(ctx context.Context, source string) (string, error) {
	if _, err := os.Lstat(source); errors.Is(err, os.ErrNotExist) {
		return "new", nil
	} else if err != nil {
		return "", err
	}
	db, plan, err := inspectUpgrade(ctx, source)
	if err != nil {
		return "", err
	}
	defer db.Close()
	if len(plan.pending) > 0 {
		return "upgrade", nil
	}
	return "current", nil
}

func inspectUpgrade(ctx context.Context, source string) (*sql.DB, migrationPlan, error) {
	path := filepath.Join(source, "talon.db")
	info, err := os.Lstat(path)
	if err != nil {
		return nil, migrationPlan{}, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, migrationPlan{}, errors.New("upgrade requires an existing TALON SQLite file")
	}
	db, err := sql.Open("sqlite", sqliteURI(path, "ro"))
	if err != nil {
		return nil, migrationPlan{}, err
	}
	db.SetMaxOpenConns(1)
	plan, err := inspectMigrations(ctx, db, migrations)
	if err == nil && plan.current == "" {
		err = errors.New("missing TALON migration history")
	}
	if err != nil {
		return nil, migrationPlan{}, errors.Join(err, db.Close())
	}
	return db, plan, nil
}

func CreatePreUpgradeBackup(ctx context.Context, source string) (string, error) {
	db, plan, err := inspectUpgrade(ctx, source)
	if err != nil {
		return "", err
	}
	defer db.Close()
	if len(plan.pending) == 0 {
		return "", errors.New("upgrade requires an older supported TALON schema")
	}
	store := &Store{db: db, dataDir: source}
	name, _, err := store.createBackupSnapshot(ctx, time.Now(), false, false, "pre_upgrade", plan.current)
	if err != nil {
		return "", err
	}
	return filepath.Join(source, "backups", name), nil
}
