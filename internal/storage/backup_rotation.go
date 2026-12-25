package storage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

var managedBackupName = regexp.MustCompile(`^talon-\d{8}T\d{6}Z-[A-Z2-7]{26}$`)

type localBackup struct {
	name     string
	manifest BackupManifest
}

type BackupRotation struct {
	Created  string `json:"created,omitempty"`
	Removed  int    `json:"removed"`
	Retained int    `json:"retained"`
}

func (store *Store) RotateBackups(ctx context.Context, now time.Time) (BackupRotation, error) {
	store.backupMu.Lock()
	defer store.backupMu.Unlock()
	var result BackupRotation
	root, err := os.OpenRoot(store.dataDir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	if err := root.MkdirAll("backups", 0700); err != nil {
		return result, err
	}
	backups, err := root.OpenRoot("backups")
	if err != nil {
		return result, err
	}
	defer backups.Close()
	names, err := fs.ReadDir(backups.FS(), ".")
	if err != nil {
		return result, err
	}
	var available []localBackup
	for _, entry := range names {
		if !entry.IsDir() || !managedBackupName.MatchString(entry.Name()) {
			continue
		}
		folder, err := backups.OpenRoot(entry.Name())
		if err != nil {
			continue
		}
		manifest, err := readBackupManifest(folder)
		_, pinErr := folder.Lstat("KEEP")
		folder.Close()
		if err != nil || !manifest.Automatic || manifest.CreatedAt <= 0 || !errors.Is(pinErr, fs.ErrNotExist) {
			continue
		}
		available = append(available, localBackup{entry.Name(), manifest})
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	date := now.UTC().Format(time.DateOnly)
	createdToday := slices.ContainsFunc(available, func(entry localBackup) bool {
		return time.UnixMilli(entry.manifest.CreatedAt).UTC().Format(time.DateOnly) == date
	})
	if !createdToday {
		name, manifest, err := store.createBackup(ctx, now, true, true)
		if err != nil {
			// The last verified snapshot survives a failed new backup.
			return result, err
		}
		result.Created = name
		available = append(available, localBackup{name, manifest})
	}
	slices.SortFunc(available, func(left, right localBackup) int {
		if diff := cmp.Compare(right.manifest.CreatedAt, left.manifest.CreatedAt); diff != 0 {
			return diff
		}
		return cmp.Compare(left.name, right.name)
	})
	keep := retainedBackups(available)
	result.Retained = len(keep)
	if len(keep) == len(available) {
		return result, nil
	}
	// Only a readable, checksum-verified replacement permits rotation.
	if err := verifyLocalBackup(ctx, backups, available[0]); err != nil {
		return result, fmt.Errorf("newest automatic backup cannot be verified: %w", err)
	}
	for _, entry := range available {
		if keep[entry.name] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		folder, err := backups.OpenRoot(entry.name)
		if err != nil {
			return result, err
		}
		_, pinErr := folder.Lstat("KEEP")
		folder.Close()
		if !errors.Is(pinErr, fs.ErrNotExist) {
			result.Retained++
			continue
		}
		if err := backups.RemoveAll(entry.name); err != nil {
			return result, err
		}
		result.Removed++
	}
	return result, nil
}

func retainedBackups(newestFirst []localBackup) map[string]bool {
	keep := map[string]bool{}
	days, weeks, months := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, entry := range newestFirst {
		stamp := time.UnixMilli(entry.manifest.CreatedAt).UTC()
		year, week := stamp.ISOWeek()
		for _, bucket := range []struct {
			key   string
			used  map[string]bool
			limit int
		}{{stamp.Format(time.DateOnly), days, 7}, {fmt.Sprintf("%d-W%d", year, week), weeks, 4}, {stamp.Format("2006-01"), months, 3}} {
			if len(bucket.used) < bucket.limit && !bucket.used[bucket.key] {
				bucket.used[bucket.key] = true
				keep[entry.name] = true
			}
		}
	}
	return keep
}

func verifyLocalBackup(ctx context.Context, root *os.Root, entry localBackup) error {
	directory, err := root.OpenRoot(entry.name)
	if err != nil {
		return err
	}
	defer directory.Close()
	var hasDB bool
	databaseFile := "talon.db"
	if entry.manifest.Backend == "postgres" {
		databaseFile = "talon.pgdump"
	}
	for _, file := range entry.manifest.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if file.Name == databaseFile {
			hasDB = true
		} else if !validArchiveName(file.Name) {
			return errors.New("invalid backup member")
		}
		actual, err := describeBackupFile(directory, filepath.FromSlash(file.Name), file.Size)
		if err != nil || actual.Size != file.Size || actual.SHA256 != file.SHA256 {
			return fmt.Errorf("invalid checksum for %s", file.Name)
		}
	}
	if !hasDB {
		return errors.New("backup has no database")
	}
	return nil
}
