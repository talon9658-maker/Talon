package storage

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
)

type DiskUsage struct {
	Total     int64  `json:"total_bytes"`
	SQLite    int64  `json:"sqlite_bytes"`
	Archive   int64  `json:"archive_bytes"`
	Backups   int64  `json:"backup_bytes"`
	Available uint64 `json:"available_bytes"`
	Budget    int64  `json:"budget_bytes"`
	Reserve   int64  `json:"reserve_bytes"`
	Protected bool   `json:"protected"`
}

func (store *Store) StorageUse(ctx context.Context) (DiskUsage, error) {
	result := DiskUsage{Budget: archiveFootprint, Reserve: archiveDiskReserve}
	free, err := diskAvailable(store.dataDir)
	if err != nil {
		return result, err
	}
	result.Available = free
	err = filepath.WalkDir(store.dataDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(store.dataDir, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		result.Total += info.Size()
		switch {
		case name == "talon.db" || strings.HasPrefix(name, "talon.db-"):
			result.SQLite += info.Size()
		case strings.HasPrefix(name, "market-bars/"):
			result.Archive += info.Size()
		case strings.HasPrefix(name, "backups/"):
			result.Backups += info.Size()
		}
		return nil
	})
	result.Protected = result.Total >= result.Budget*95/100 || result.Available < uint64(result.Reserve)
	return result, err
}
