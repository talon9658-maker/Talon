package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type PostgresImportTable struct {
	Table  string `json:"table"`
	Rows   int64  `json:"rows"`
	SHA256 string `json:"sha256"`
}

type PostgresImportReport struct {
	SourceSchema string                `json:"source_schema"`
	Tables       []PostgresImportTable `json:"tables"`
	Archive      []BackupFile          `json:"archive"`
}

// SnapshotSQLite takes a full copy while the caller holds the source directory lock.
func SnapshotSQLite(ctx context.Context, directory, destination string) error {
	directory, err := filepath.Abs(directory)
	if err != nil {
		return err
	}
	source, plan, err := inspectUpgrade(ctx, directory)
	if err != nil {
		return err
	}
	defer source.Close()
	if err := os.Mkdir(destination, 0700); err != nil {
		return err
	}
	database := filepath.Join(destination, "talon.db")
	if _, err := source.ExecContext(ctx, "VACUUM INTO ?", database); err != nil {
		return err
	}
	copyDB, err := verifyBackupDatabase(ctx, database, true)
	if err != nil {
		return err
	}
	defer copyDB.Close()
	paths, err := backupPartitions(ctx, copyDB)
	if err != nil {
		return err
	}
	from, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer to.Close()
	file, err := describeBackupFile(to, "talon.db", backupLimit)
	if err != nil {
		return err
	}
	manifest := BackupManifest{Version: 1, CreatedAt: time.Now().UnixMilli(), Scope: "full", Purpose: "postgres_import", Schema: plan.current, Files: append([]BackupFile{file}, paths...)}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := backupCopy(from, to, path); err != nil {
			return err
		}
	}
	if err := copyLogoCache(ctx, copyDB, from, to); err != nil {
		return err
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return to.WriteFile("manifest.json", body, 0600)
}

func copyLogoCache(ctx context.Context, db *sql.DB, from, to *os.Root) error {
	var hasLogos bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='asset_logo' AND type='table')").Scan(&hasLogos); err != nil || !hasLogos {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT asset_id,sha256 FROM asset_logo WHERE sha256<>''")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var digest string
		if err := rows.Scan(&id, &digest); err != nil {
			return err
		}
		path := logoPath(id, digest)
		if !strings.HasPrefix(path, "asset-logos/") || strings.ContainsAny(strings.TrimPrefix(path, "asset-logos/"), "/\\:") {
			return fmt.Errorf("invalid logo cache path for asset %d", id)
		}
		entry, err := describeBackupFile(from, path, 1<<20)
		if errors.Is(err, os.ErrNotExist) {
			continue // A prior backup may omit regenerable logos.
		}
		if err != nil {
			return err
		}
		if entry.SHA256 != digest {
			return fmt.Errorf("logo cache checksum mismatch for asset %d", id)
		}
		if err := backupCopy(from, to, entry); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ImportSQLiteToPostgres requires a verified full SQLite backup and a fresh
// target database. Schema creation, data copy and reconciliation are atomic.
func ImportSQLiteToPostgres(ctx context.Context, source, directory, dsn string) (PostgresImportReport, error) {
	var report PostgresImportReport
	source, err := filepath.Abs(source)
	if err != nil {
		return report, err
	}
	from, err := os.OpenRoot(source)
	if err != nil {
		return report, err
	}
	defer from.Close()
	manifest, err := readBackupManifest(from)
	if err != nil || manifest.Scope == "core" || manifest.Backend != "" {
		return report, errors.New("PostgreSQL import requires a full SQLite backup")
	}
	var snapshot BackupFile
	listed := make(map[string]BackupFile)
	for _, file := range manifest.Files {
		if _, duplicate := listed[file.Name]; duplicate || file.Name != "talon.db" && !validArchiveName(file.Name) {
			return report, fmt.Errorf("invalid SQLite backup member %q", file.Name)
		}
		listed[file.Name] = file
		if file.Name == "talon.db" {
			snapshot = file
		}
	}
	actual, err := describeBackupFile(from, "talon.db", backupLimit)
	if err != nil || actual != snapshot {
		return report, errors.New("SQLite snapshot checksum mismatch")
	}
	original, err := verifyBackupDatabase(ctx, filepath.Join(source, "talon.db"), true)
	if err != nil {
		return report, err
	}
	defer original.Close()
	plan, err := inspectMigrations(ctx, original, migrations)
	if err != nil {
		return report, err
	}
	report.SourceSchema = plan.current
	report.Archive, err = backupPartitions(ctx, original)
	if err != nil {
		return report, err
	}
	if len(report.Archive)+1 != len(listed) {
		return report, errors.New("SQLite snapshot and archive manifest differ")
	}
	if err := os.Mkdir(directory, 0700); err != nil {
		return report, err
	}
	output, err := os.OpenRoot(directory)
	if err != nil {
		return report, err
	}
	defer output.Close()
	for _, path := range report.Archive {
		if listed[path.Name] != path {
			return report, fmt.Errorf("archive reference differs from manifest: %s", path.Name)
		}
		if err := backupCopy(from, output, path); err != nil {
			return report, err
		}
	}
	db := original
	if len(plan.pending) != 0 {
		// Upgrade only an isolated copy. The restore path also changes delivery
		// state, which must be preserved exactly in a database migration.
		work, err := os.MkdirTemp(directory, ".sqlite-import-")
		if err != nil {
			return report, err
		}
		defer os.RemoveAll(work)
		path := filepath.Join(work, "talon.db")
		if _, err := original.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
			return report, err
		}
		upgraded, err := Open(ctx, path)
		if err != nil {
			return report, err
		}
		defer upgraded.Close()
		db = upgraded.db
	}
	if err := copyLogoCache(ctx, db, from, output); err != nil {
		return report, err
	}
	config, err := pgxConfig(dsn)
	if err != nil {
		return report, err
	}
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return report, err
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		return report, err
	}
	defer tx.Rollback(context.Background())
	var empty bool
	if err := tx.QueryRow(ctx, "SELECT NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public')").Scan(&empty); err != nil {
		return report, err
	}
	if !empty {
		return report, errors.New("PostgreSQL import requires a fresh target database")
	}
	if err := initializePostgres(ctx, tx); err != nil {
		return report, err
	}
	if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL DEFERRED; ALTER TABLE bar_stage DISABLE TRIGGER USER; ALTER TABLE instrument DISABLE TRIGGER USER; DELETE FROM research_control; DELETE FROM market_ingestion_setting"); err != nil {
		return report, err
	}
	tables, err := sqliteImportTables(ctx, db)
	if err != nil {
		return report, err
	}
	for _, table := range tables {
		result, err := importPostgresTable(ctx, db, tx, table)
		if err != nil {
			return report, fmt.Errorf("import %s: %w", table, err)
		}
		report.Tables = append(report.Tables, result)
	}
	if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE; ALTER TABLE bar_stage ENABLE TRIGGER USER; ALTER TABLE instrument ENABLE TRIGGER USER"); err != nil {
		return report, err
	}
	return report, tx.Commit(ctx)
}

func initializePostgres(ctx context.Context, tx pgx.Tx) error {
	scripts, err := postgresScripts()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "CREATE TABLE "+postgresVersionTable+" (version TEXT PRIMARY KEY, sha256 TEXT NOT NULL, applied_at BIGINT NOT NULL)"); err != nil {
		return err
	}
	for _, script := range scripts {
		if _, err := tx.Exec(ctx, string(script.canonical)); err != nil {
			return fmt.Errorf("apply %s: %w", script.name, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO "+postgresVersionTable+" VALUES ($1,$2,$3)", script.name, script.digest, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

func sqliteImportTables(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name<>'schema_migration' ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables = append(tables, name)
	}
	return tables, rows.Err()
}

func importPostgresTable(ctx context.Context, db *sql.DB, tx pgx.Tx, table string) (PostgresImportTable, error) {
	result := PostgresImportTable{Table: table}
	target := pgx.Identifier{table}.Sanitize()
	columns, keys, pgKeys, err := importColumns(ctx, db, table)
	if err != nil {
		return result, err
	}
	query := "SELECT " + strings.Join(columns, ",") + " FROM " + target + " ORDER BY "
	source, err := db.QueryContext(ctx, query+strings.Join(keys, ","))
	if err != nil {
		return result, err
	}
	defer source.Close()
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	values, pointers := make([]any, len(columns)), make([]any, len(columns))
	for i := range pointers {
		pointers[i] = &values[i]
		columns[i] = strings.ReplaceAll(strings.Trim(columns[i], "\""), "\"\"", "\"")
	}
	result.Rows, err = tx.CopyFrom(ctx, pgx.Identifier{table}, columns, pgx.CopyFromFunc(func() ([]any, error) {
		if !source.Next() {
			return nil, source.Err()
		}
		if err := source.Scan(pointers...); err != nil {
			return nil, err
		}
		return values, encoder.Encode(values)
	}))
	if err != nil {
		return result, err
	}
	result.SHA256 = fmt.Sprintf("%x", hash.Sum(nil))
	actual, digest, err := digestPostgresRows(ctx, tx, query+strings.Join(pgKeys, ","))
	if err != nil {
		return result, err
	}
	if actual != result.Rows || digest != result.SHA256 {
		return result, fmt.Errorf("reconciliation mismatch: SQLite %d/%s, PostgreSQL %d/%s", result.Rows, result.SHA256, actual, digest)
	}
	if slices.Contains(columns, "id") {
		var sequence *string
		if err := tx.QueryRow(ctx, "SELECT pg_get_serial_sequence($1, 'id')", target).Scan(&sequence); err != nil {
			return result, err
		}
		if sequence != nil {
			_, err = tx.Exec(ctx, "SELECT setval($1::regclass, GREATEST(COALESCE(MAX(id),1),1), COALESCE(MAX(id),0)>=1) FROM "+target, *sequence)
		}
	}
	return result, err
}

func digestPostgresRows(ctx context.Context, tx pgx.Tx, query string) (count int64, digest string, err error) {
	rows, err := tx.Query(ctx, query)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return 0, "", err
		}
		if err := encoder.Encode(values); err != nil {
			return 0, "", err
		}
		count++
	}
	return count, fmt.Sprintf("%x", hash.Sum(nil)), rows.Err()
}

func importColumns(ctx context.Context, db *sql.DB, table string) (columns, keys, pgKeys []string, err error) {
	rows, err := db.QueryContext(ctx, "SELECT name,type,pk FROM pragma_table_info(?) ORDER BY cid", table)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	type primary struct {
		position      int
		name, sqlType string
	}
	var primaryKey []primary
	var allColumns []primary
	for rows.Next() {
		var name, sqlType string
		var position int
		if err := rows.Scan(&name, &sqlType, &position); err != nil {
			return nil, nil, nil, err
		}
		quoted := pgx.Identifier{name}.Sanitize()
		columns = append(columns, quoted)
		allColumns = append(allColumns, primary{position, quoted, sqlType})
		if position > 0 {
			primaryKey = append(primaryKey, primary{position, quoted, sqlType})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	if len(primaryKey) == 0 {
		primaryKey = allColumns
	} else {
		slices.SortFunc(primaryKey, func(a, b primary) int { return a.position - b.position })
	}
	for _, key := range primaryKey {
		keys = append(keys, key.name)
		pgKey := key.name
		if strings.EqualFold(key.sqlType, "TEXT") {
			pgKey += " COLLATE \"C\""
		}
		pgKeys = append(pgKeys, pgKey+" NULLS FIRST")
	}
	return columns, keys, pgKeys, nil
}

func WritePostgresImportReport(w io.Writer, report PostgresImportReport) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}
