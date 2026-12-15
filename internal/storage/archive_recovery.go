package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var archiveFragmentName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-\d+-[A-Z2-7]{26}\.parquet(?:\.pending)?$`)

type ArchiveRecovery struct {
	Quarantined int `json:"quarantined"`
	Missing     int `json:"missing"`
	Retired     int `json:"retired"`
}

func (store *Store) RecoverArchive(ctx context.Context) (ArchiveRecovery, error) {
	store.archiveMu.Lock()
	defer store.archiveMu.Unlock()
	var result ArchiveRecovery
	paths, err := backupPartitions(ctx, store.db)
	if err != nil {
		return result, err
	}
	root, err := os.OpenRoot(store.dataDir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	retired, pending, retirementErr := store.recoverRetiredFragments(ctx, root)
	result.Retired = retired
	if pending == nil && retirementErr != nil {
		return result, retirementErr
	}
	known := make(map[string]bool, len(paths))
	for _, file := range paths {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		known[file.Name] = true
		info, err := root.Lstat(filepath.FromSlash(file.Name))
		if errors.Is(err, fs.ErrNotExist) {
			result.Missing++
			continue
		}
		if err != nil {
			return result, err
		}
		if !info.Mode().IsRegular() || info.Size() != file.Size {
			result.Missing++
		}
	}
	entries, err := fs.ReadDir(root.FS(), "market-bars")
	if errors.Is(err, fs.ErrNotExist) {
		return result, retirementErr
	}
	if err != nil {
		return result, err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		name := entry.Name()
		relative := "market-bars/" + name
		if !entry.Type().IsRegular() || !archiveFragmentName.MatchString(name) || known[relative] || pending[relative] {
			continue
		}
		if err := root.MkdirAll("archive-quarantine", 0700); err != nil {
			return result, err
		}
		target := filepath.Join("archive-quarantine", strings.TrimSuffix(name, ".pending")+"-"+rand.Text()+".orphan")
		if err := root.Rename(filepath.FromSlash(relative), target); err != nil {
			return result, err
		}
		result.Quarantined++
	}
	return result, retirementErr
}

func (store *Store) recoverRetiredFragments(ctx context.Context, root *os.Root) (int, map[string]bool, error) {
	type retirement struct {
		source partition
		fine   string
		coarse string
	}
	query, err := store.db.QueryContext(ctx, `SELECT c.old_path,c.old_sha256,c.old_bytes,c.replacement_fine,c.replacement_coarse FROM bar_compaction c
		WHERE c.unlinked=0 AND NOT EXISTS (SELECT 1 FROM bar_partition p WHERE p.path=c.old_path)`)
	if err != nil {
		return 0, nil, err
	}
	defer query.Close()
	paths := make(map[string]bool)
	var pending []retirement
	for query.Next() {
		var retired retirement
		if err := query.Scan(&retired.source.name, &retired.source.digest, &retired.source.size, &retired.fine, &retired.coarse); err != nil {
			return 0, nil, err
		}
		paths[retired.source.name] = true
		pending = append(pending, retired)
	}
	if err := query.Err(); err != nil {
		return 0, nil, err
	}
	var result int
	var failures error
	for _, record := range pending {
		if err := ctx.Err(); err != nil {
			return result, paths, errors.Join(failures, err)
		}
		if err := store.verifyRetirement(ctx, root, record.source, record.fine, record.coarse); err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		if _, err := store.db.ExecContext(ctx, `UPDATE bar_compaction SET unlinked=1 WHERE old_path=?`, record.source.name); err != nil {
			return result, paths, errors.Join(failures, err)
		}
		result++
	}
	return result, paths, failures
}

func (store *Store) verifyRetirement(ctx context.Context, root *os.Root, record partition, replacements ...string) error {
	name := filepath.FromSlash(record.name)
	if filepath.Dir(name) != "market-bars" || !archiveFragmentName.MatchString(filepath.Base(name)) || !strings.HasSuffix(name, ".parquet") {
		return fmt.Errorf("invalid retired Parquet path %q", record.name)
	}
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, replacement := range replacements {
		if replacement == "" {
			continue
		}
		var output partition
		if err := store.db.QueryRowContext(ctx, `SELECT bytes,sha256 FROM bar_partition WHERE path=?`, replacement).Scan(&output.size, &output.digest); err != nil {
			return fmt.Errorf("verify compaction replacement %s: %w", replacement, err)
		}
		output.name = replacement
		if err := verifyRetiredDigest(root, output); err != nil {
			return fmt.Errorf("verify compaction replacement %s: %w", replacement, err)
		}
	}
	if !info.Mode().IsRegular() || info.Size() != record.size {
		return fmt.Errorf("retired Parquet fragment size or type changed: %s", record.name)
	}
	if err := verifyRetiredDigest(root, record); err != nil {
		return err
	}
	return root.Remove(name)
}

func verifyRetiredDigest(root *os.Root, record partition) error {
	file, err := root.Open(filepath.FromSlash(record.name))
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != record.size {
		return errors.Join(fmt.Errorf("Parquet fragment size or type changed: %s", record.name), err, file.Close())
	}
	digest, err := fileDigest(file, record.size)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if digest != record.digest {
		return fmt.Errorf("Parquet fragment checksum changed: %s", record.name)
	}
	return nil
}
