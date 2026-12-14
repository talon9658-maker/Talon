package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const backupLimit int64 = 2 << 30

type BackupFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type BackupManifest struct {
	Version   int          `json:"version"`
	CreatedAt int64        `json:"created_at"`
	Files     []BackupFile `json:"files"`
}

func (store *Store) CreateBackup(ctx context.Context) (string, BackupManifest, error) {
	store.archiveMu.RLock()
	defer store.archiveMu.RUnlock()
	manifest := BackupManifest{Version: 1, CreatedAt: time.Now().UnixMilli(), Files: []BackupFile{}}
	root, err := os.OpenRoot(store.dataDir)
	if err != nil {
		return "", manifest, err
	}
	defer root.Close()
	if err := root.MkdirAll("backups", 0700); err != nil {
		return "", manifest, err
	}
	usage, err := store.StorageUse(ctx)
	if err != nil {
		return "", manifest, err
	}
	budget := min(backupLimit-usage.Backups, usage.Budget*95/100-usage.Total)
	if usage.Protected || budget <= 0 || usage.Available <= uint64(usage.Reserve) {
		return "", manifest, errors.New("insufficient free space for local backup")
	}
	free := usage.Available - uint64(usage.Reserve)
	if free < uint64(budget) {
		budget = int64(free)
	}
	if usage.SQLite > budget {
		return "", manifest, errors.New("SQLite snapshot would exceed the backup budget")
	}
	name := fmt.Sprintf("talon-%s-%s", time.Now().UTC().Format("20060102T150405Z"), rand.Text())
	stage := filepath.Join("backups", name+".pending")
	if err := root.Mkdir(stage, 0700); err != nil {
		return "", manifest, err
	}
	defer root.RemoveAll(stage)
	dest := filepath.Join(store.dataDir, stage, "talon.db")
	if _, err := store.db.ExecContext(ctx, `VACUUM INTO ?`, dest); err != nil {
		return "", manifest, err
	}
	staged, err := root.OpenRoot(stage)
	if err != nil {
		return "", manifest, err
	}
	defer staged.Close()
	database, err := verifyBackupDatabase(ctx, dest, false)
	if err != nil {
		return "", manifest, err
	}
	defer database.Close()
	paths, err := backupPartitions(ctx, database)
	if err != nil {
		return "", manifest, err
	}
	info, err := describeBackupFile(staged, "talon.db", budget)
	if err != nil {
		return "", manifest, err
	}
	manifest.Files = append(manifest.Files, info)
	var total = info.Size
	for _, entry := range paths {
		if err := ctx.Err(); err != nil {
			return "", manifest, err
		}
		if entry.Size > budget-total {
			return "", manifest, errors.New("backup exceeds the remaining backup budget")
		}
		if err := backupCopy(root, staged, entry); err != nil {
			return "", manifest, err
		}
		total += entry.Size
		manifest.Files = append(manifest.Files, entry)
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", manifest, err
	}
	if err := staged.WriteFile("manifest.json", body, 0600); err != nil {
		return "", manifest, err
	}
	if err := database.Close(); err != nil {
		return "", manifest, err
	}
	if err := staged.Close(); err != nil {
		return "", manifest, err
	}
	if err := root.Rename(stage, filepath.Join("backups", name)); err != nil {
		return "", manifest, err
	}
	return name, manifest, nil
}

func backupPartitions(ctx context.Context, db *sql.DB) ([]BackupFile, error) {
	rows, err := db.QueryContext(ctx, `SELECT path,bytes,sha256 FROM bar_partition ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := make([]BackupFile, 0)
	for rows.Next() {
		var entry BackupFile
		if err := rows.Scan(&entry.Name, &entry.Size, &entry.SHA256); err != nil {
			return nil, err
		}
		if !validArchiveName(entry.Name) || entry.Size <= 0 || entry.Size > archiveFileLimit {
			return nil, errors.New("invalid archive reference")
		}
		files = append(files, entry)
	}
	return files, rows.Err()
}

func validArchiveName(name string) bool {
	part, leaf, found := strings.Cut(name, "/")
	return found && part == "market-bars" && fs.ValidPath(name) && !strings.ContainsAny(leaf, "/\\:") && strings.HasSuffix(leaf, ".parquet")
}

func describeBackupFile(root *os.Root, name string, limit int64) (BackupFile, error) {
	file, err := root.Open(name)
	if err != nil {
		return BackupFile{}, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return BackupFile{}, err
	}
	if !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > limit {
		return BackupFile{}, errors.New("backup member size or file type invalid")
	}
	hash := sha256.New()
	count, err := io.Copy(hash, io.LimitReader(file, limit+1))
	if err != nil || count != stat.Size() {
		return BackupFile{}, errors.New("could not read backup member")
	}
	return BackupFile{Name: name, Size: count, SHA256: hex.EncodeToString(hash.Sum(nil))}, nil
}

func backupCopy(source, target *os.Root, expected BackupFile) error {
	input, err := source.Open(expected.Name)
	if err != nil {
		return err
	}
	defer input.Close()
	stat, err := input.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() != expected.Size {
		return fmt.Errorf("invalid backup member %s", expected.Name)
	}
	if err := target.MkdirAll(filepath.Dir(expected.Name), 0700); err != nil {
		return err
	}
	output, err := target.OpenFile(expected.Name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	count, copyErr := io.Copy(io.MultiWriter(output, hash), io.LimitReader(input, expected.Size+1))
	if err := errors.Join(copyErr, output.Sync(), output.Close()); err != nil {
		return err
	}
	if count != expected.Size || hex.EncodeToString(hash.Sum(nil)) != expected.SHA256 {
		return fmt.Errorf("backup member failed checksum: %s", expected.Name)
	}
	return nil
}

func verifyBackupDatabase(ctx context.Context, path string, restore bool) (*sql.DB, error) {
	db, err := sql.Open("sqlite", sqliteURI(path, "ro"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	defer func() {
		if err != nil {
			db.Close()
		}
	}()
	var result string
	err = db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&result)
	if err == nil && result != "ok" {
		err = errors.New("SQLite integrity check failed")
	}
	if err != nil {
		return nil, err
	}
	var check any
	err = db.QueryRowContext(ctx, `SELECT "table" FROM pragma_foreign_key_check LIMIT 1`).Scan(&check)
	if err == nil {
		err = errors.New("SQLite foreign key integrity check failed")
		return nil, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	err = nil
	if restore {
		var version string
		err = db.QueryRowContext(ctx, `SELECT version FROM schema_migration ORDER BY version DESC LIMIT 1`).Scan(&version)
		if err != nil {
			return nil, err
		}
		paths, scanErr := fs.Glob(migrations, "migrations/*.sql")
		if scanErr != nil || len(paths) == 0 || version > paths[len(paths)-1] {
			err = errors.New("backup requires a newer TALON build")
			return nil, err
		}
	}
	return db, nil
}

func RestoreBackup(ctx context.Context, source, destination string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.Open("manifest.json")
	if err != nil {
		return err
	}
	const manifestLimit = 8 << 20
	body, err := io.ReadAll(io.LimitReader(file, manifestLimit+1))
	file.Close()
	var manifest BackupManifest
	if err != nil || len(body) > manifestLimit || json.Unmarshal(body, &manifest) != nil || manifest.Version != 1 || len(manifest.Files) == 0 {
		return errors.New("invalid backup manifest")
	}
	byName := map[string]BackupFile{}
	var bytes int64
	for _, entry := range manifest.Files {
		if entry.Name != "talon.db" && !validArchiveName(entry.Name) || entry.Size <= 0 || entry.Size > backupLimit-bytes || byName[entry.Name].Name != "" {
			return errors.New("invalid backup manifest member")
		}
		bytes += entry.Size
		byName[entry.Name] = entry
	}
	if byName["talon.db"].Name == "" {
		return errors.New("backup database is missing")
	}
	full, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	parent, base := filepath.Dir(full), filepath.Base(full)
	target, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer target.Close()
	if _, err := target.Lstat(base); err == nil {
		return errors.New("restore requires a new data directory")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if free, err := diskAvailable(parent); err != nil || free < uint64(bytes)+(64<<20) {
		return errors.New("insufficient free space for restore")
	}
	stage := "talon-restore-" + rand.Text()
	if err := target.Mkdir(stage, 0700); err != nil {
		return err
	}
	defer target.RemoveAll(stage)
	staged, err := target.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer staged.Close()
	for _, entry := range manifest.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := backupCopy(root, staged, entry); err != nil {
			return err
		}
	}
	stagePath := filepath.Join(parent, stage, "talon.db")
	database, err := verifyBackupDatabase(ctx, stagePath, true)
	if err != nil {
		return err
	}
	paths, err := backupPartitions(ctx, database)
	closeErr := database.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return err
	}
	if len(paths)+1 != len(manifest.Files) {
		return errors.New("archive references differ from backup manifest")
	}
	for _, entry := range paths {
		if byName[entry.Name] != entry {
			return errors.New("archive digest differs from SQLite catalog")
		}
	}
	restored, err := Open(ctx, stagePath)
	if err != nil {
		return err
	}
	err = transact(ctx, restored.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE strategy_external SET status='uncertain',last_status='backup_restored' WHERE status IN ('pending','sending')`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE strategy_outbox SET suppressed_at=? WHERE delivered_at IS NULL AND suppressed_at IS NULL`, time.Now().UnixMilli())
		return err
	})
	if err := errors.Join(err, restored.Close()); err != nil {
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := target.Mkdir(base, 0700); err != nil {
		return errors.New("restore destination already exists or cannot be created")
	}
	if err := target.Rename(stage, base); err != nil {
		if moveErr := moveRestoreToReserved(target, stage, base); moveErr != nil {
			return errors.Join(err, moveErr)
		}
	}
	return nil
}

func moveRestoreToReserved(root *os.Root, stage, base string) error {
	entries, err := fs.ReadDir(root.FS(), stage)
	if err != nil {
		return err
	}
	var moved []string
	for _, entry := range entries {
		name := entry.Name()
		if err := root.Rename(filepath.Join(stage, name), filepath.Join(base, name)); err != nil {
			for index := len(moved) - 1; index >= 0; index-- {
				value := moved[index]
				if rollback := root.Rename(filepath.Join(base, value), filepath.Join(stage, value)); rollback != nil {
					return errors.Join(err, rollback)
				}
			}
			return errors.Join(err, root.Remove(base))
		}
		moved = append(moved, name)
	}
	return nil
}
