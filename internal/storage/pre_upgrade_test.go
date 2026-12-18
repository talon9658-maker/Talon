package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"talon/internal/market"
)

func TestUpgradeStatus(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "workspace")
	if state, err := UpgradeStatus(ctx, dir); err != nil || state != "new" {
		t.Fatalf("fresh directory: %q %v", state, err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := UpgradeStatus(ctx, dir); err == nil {
		t.Fatal("expected an error for an existing directory missing its database")
	}
	store, err := OpenCurrent(ctx, filepath.Join(dir, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if state, err := UpgradeStatus(ctx, dir); err != nil || state != "current" {
		t.Fatalf("live directory: %q %v", state, err)
	}
}

func TestPreUpgradeSnapshotKeepsOldSchemaAndArchive(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "talon.db")
	legacy := migrationPrefix(t, "migrations/026_storage_usage_sample.sql")
	db, err := sql.Open("sqlite", sqliteURI(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{db: db, dataDir: dir}
	t.Cleanup(func() { store.Close() })
	if err := migrate(ctx, db, legacy); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Truncate(time.Minute).Add(-time.Hour).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(start)); err != nil {
		t.Fatal(err)
	}
	bar := market.Bar{OpenAt: start, AvailableAt: start + 60000, Open: "100", Close: "101", High: "102", Low: "99", BaseVolume: "2", QuoteVolume: "200", Closed: true}
	if err := store.SaveBars(ctx, 1, 60000, []market.Bar{bar}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.archiveBars(ctx, time.UnixMilli(start+60000), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO bar_compaction(old_path,old_sha256,old_bytes,replacement_fine,replacement_coarse,from_at,to_at,removed_rows,preserved_rows,added_rows,saved_bytes,completed_at,unlinked)
		VALUES('old-fixture.parquet','fixture',10,'','',?,?,5,0,1,1,?,1)`, start-300000, start, start); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	before := databaseSHA(t, path)
	if state, err := UpgradeStatus(ctx, dir); err != nil || state != "upgrade" {
		t.Fatalf("legacy directory: %q %v", state, err)
	}
	if opened, err := OpenCurrent(ctx, path); !errors.Is(err, ErrUpgradeRequired) {
		if opened != nil {
			opened.Close()
		}
		t.Fatalf("normal startup should refuse in-place migration: %v", err)
	}
	source, err := CreatePreUpgradeBackup(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		t.Fatal(err)
	}
	manifest, manifestErr := readBackupManifest(root)
	root.Close()
	if manifestErr != nil || manifest.Automatic || manifest.Scope != "full" || manifest.Purpose != "pre_upgrade" || manifest.Schema != "migrations/026_storage_usage_sample.sql" || len(manifest.Files) != 2 {
		t.Fatalf("recovery point: %+v %v", manifest, manifestErr)
	}
	backupDB, err := sql.Open("sqlite", sqliteURI(filepath.Join(source, "talon.db"), "ro"))
	if err != nil {
		t.Fatal(err)
	}
	plan, planErr := inspectMigrations(ctx, backupDB, legacy)
	backupDB.Close()
	if planErr != nil || len(plan.pending) != 0 || plan.current != manifest.Schema {
		t.Fatalf("older schema cannot use its protection point: %+v, %v", plan, planErr)
	}
	dest := filepath.Join(t.TempDir(), "upgraded")
	if err := RestoreBackup(ctx, source, dest); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenCurrent(ctx, filepath.Join(dest, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	rows, err := upgraded.Bars(ctx, 1, 60000, start, start+60000)
	if err != nil || len(rows) != 1 || rows[0] != bar {
		t.Fatalf("upgraded data/Parquet: %+v, %v", rows, err)
	}
	status, err := upgraded.LatestArchiveCompaction(ctx, compactionMinute)
	if err != nil || status == nil || status.SourceInterval != compactionMinute || status.TargetInterval != compactionBucket {
		t.Fatalf("legacy archive audit was not assigned its previous retention tier: %+v %v", status, err)
	}
	if _, err := inspectMigrations(ctx, upgraded.db, legacy); err == nil {
		t.Fatal("older binary must reject upgraded directory")
	}
	if actual := databaseSHA(t, path); actual != before {
		t.Fatal("migration changed the original SQLite database")
	}
	if err := os.Truncate(filepath.Join(dir, filepath.FromSlash(manifest.Files[1].Name)), 12); err != nil {
		t.Fatal(err)
	}
	if _, err := CreatePreUpgradeBackup(ctx, dir); err == nil {
		t.Fatal("corrupt archive should prevent publishing a recovery point")
	}
	backups, err := os.ReadDir(filepath.Join(dir, "backups"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("failed upgrade left unusable recovery points: %v %v", backups, err)
	}
}

func migrationPrefix(t *testing.T, through string) fs.FS {
	t.Helper()
	paths, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	result := fstest.MapFS{}
	for _, path := range paths {
		body, err := migrations.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		result[path] = &fstest.MapFile{Data: body}
		if path == through {
			return result
		}
	}
	t.Fatalf("missing migration %s", through)
	return nil
}

func databaseSHA(t *testing.T, path string) [sha256.Size]byte {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(body)
}
