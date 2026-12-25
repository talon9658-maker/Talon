package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	parquet "github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/compress/zstd"

	"talon/internal/market"
)

const (
	archiveRows        = 8192
	archiveSchema      = 1
	archiveFootprint   = 20 << 30
	archiveDiskReserve = 2 << 30
	archiveFileLimit   = 16 << 20
	dayMillis          = 86400000
)

var ErrArchiveSpace = errors.New("insufficient archive space")
var ErrArchiveUnavailable = errors.New("archived market data unavailable")

type archiveRow struct {
	InstrumentID int64  `parquet:"instrument_id"`
	OpenAt       int64  `parquet:"open_at"`
	AvailableAt  int64  `parquet:"available_at"`
	Open         string `parquet:"open"`
	High         string `parquet:"high"`
	Low          string `parquet:"low"`
	Close        string `parquet:"close"`
	BaseVolume   string `parquet:"base_volume"`
	QuoteVolume  string `parquet:"quote_volume"`
}

func (row archiveRow) bar() market.Bar {
	return market.Bar{OpenAt: row.OpenAt, AvailableAt: row.AvailableAt, Open: row.Open, High: row.High, Low: row.Low, Close: row.Close, BaseVolume: row.BaseVolume, QuoteVolume: row.QuoteVolume, Closed: true}
}

type partition struct {
	name    string
	digest  string
	count   int
	size    int64
	version int
}

func (store *Store) ArchiveBars(ctx context.Context, before time.Time) (int, error) {
	return store.archiveBars(ctx, before, func() error { return store.archiveSpace(ctx) })
}

func (store *Store) archiveBars(ctx context.Context, before time.Time, checkSpace func() error) (int, error) {
	store.archiveMu.Lock()
	defer store.archiveMu.Unlock()
	var start, step int64
	err := store.db.QueryRowContext(ctx, `SELECT open_at,interval_ms FROM bar_revision WHERE open_at<? ORDER BY open_at,interval_ms LIMIT 1`, before.UnixMilli()).Scan(&start, &step)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	end := min(before.UnixMilli(), (start/dayMillis+1)*dayMillis)
	rows, err := store.archiveInput(ctx, step, start, end)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	if err := checkSpace(); err != nil {
		return 0, err
	}
	archive, err := os.OpenRoot(store.dataDir)
	if err != nil {
		return 0, err
	}
	defer archive.Close()
	if err := archive.MkdirAll("market-bars", 0700); err != nil {
		return 0, err
	}
	p, err := stageArchive(ctx, archive, rows, step)
	if err != nil {
		return 0, err
	}
	if err := store.publishArchive(ctx, step, p, rows); err != nil {
		return 0, errors.Join(err, store.discardUnpublished(archive, p.name))
	}
	return len(rows), nil
}

func stageArchive(ctx context.Context, archive *os.Root, rows []archiveRow, step int64) (partition, error) {
	name := filepath.Join("market-bars", fmt.Sprintf("%s-%d-%s.parquet", time.UnixMilli(rows[0].OpenAt).UTC().Format("2006-01-02"), step, rand.Text()))
	file, err := archive.OpenFile(name+".pending", os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return partition{}, err
	}
	defer archive.Remove(name + ".pending")
	p, err := writeArchive(file, rows, step)
	if err != nil {
		return partition{}, err
	}
	p.name = name
	if err := ctx.Err(); err != nil {
		return partition{}, err
	}
	if err := archive.Rename(name+".pending", name); err != nil {
		return partition{}, err
	}
	return p, nil
}

func (store *Store) discardUnpublished(root *os.Root, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var referenced bool
	err := store.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM bar_partition WHERE path=?)`, filepath.ToSlash(name)).Scan(&referenced)
	if err != nil || referenced {
		return err
	}
	return root.Remove(name)
}

func (store *Store) archiveInput(ctx context.Context, step, start, end int64) ([]archiveRow, error) {
	query, err := store.db.QueryContext(ctx, `SELECT instrument_id,open_at,available_at,open_value,high_value,low_value,close_value,base_volume,quote_volume
		FROM bar_revision WHERE interval_ms=? AND open_at>=? AND open_at<? ORDER BY instrument_id,open_at,available_at LIMIT ?`, step, start, end, archiveRows)
	if err != nil {
		return nil, err
	}
	defer query.Close()
	rows := make([]archiveRow, 0)
	for query.Next() {
		var row archiveRow
		if err := query.Scan(&row.InstrumentID, &row.OpenAt, &row.AvailableAt, &row.Open, &row.High, &row.Low, &row.Close, &row.BaseVolume, &row.QuoteVolume); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, query.Err()
}

func writeArchive(file *os.File, rows []archiveRow, step int64) (result partition, err error) {
	defer func() { err = errors.Join(err, file.Close()) }()
	writer := parquet.NewGenericWriter[archiveRow](file, parquet.Compression(&zstd.Codec{}), parquet.MaxRowsPerRowGroup(2048),
		parquet.KeyValueMetadata("talon.interval_ms", fmt.Sprint(step)), parquet.KeyValueMetadata("talon.schema", fmt.Sprint(archiveSchema)))
	count, err := writer.Write(rows)
	if err != nil {
		return result, err
	}
	if count != len(rows) {
		return result, io.ErrShortWrite
	}
	if err := writer.Close(); err != nil {
		return result, err
	}
	if err := file.Sync(); err != nil {
		return result, err
	}
	info, err := file.Stat()
	if err != nil {
		return result, err
	}
	digest, err := fileDigest(file, info.Size())
	if err != nil {
		return result, err
	}
	result = partition{digest: digest, size: info.Size(), count: len(rows), version: archiveSchema}
	actual, err := readArchiveFile(file, result)
	if err != nil {
		return result, err
	}
	if !slices.Equal(rows, actual) {
		return result, errors.New("Parquet readback differs from SQLite rows")
	}
	return result, nil
}

func fileDigest(file *os.File, size int64) (string, error) {
	if size <= 0 || size > archiveFileLimit {
		return "", errors.New("Parquet fragment exceeds size limit")
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, io.NewSectionReader(file, 0, size)); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func readArchiveFile(file *os.File, p partition) ([]archiveRow, error) {
	if p.version != archiveSchema || p.count <= 0 || p.count > archiveRows {
		return nil, errors.New("unsupported Parquet fragment")
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() != p.size {
		return nil, errors.New("incorrect Parquet fragment size")
	}
	actual, err := fileDigest(file, p.size)
	if err != nil {
		return nil, err
	}
	if actual != p.digest {
		return nil, errors.New("incorrect Parquet fragment checksum")
	}
	opened, err := parquet.OpenFile(file, p.size)
	if err != nil {
		return nil, err
	}
	if opened.NumRows() != int64(p.count) {
		return nil, errors.New("incorrect Parquet fragment row count")
	}
	reader := parquet.NewGenericReader[archiveRow](opened)
	defer reader.Close()
	rows := make([]archiveRow, p.count)
	for offset := 0; offset < len(rows); {
		count, err := reader.Read(rows[offset:])
		offset += count
		if offset == len(rows) && errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if count == 0 {
			return nil, io.ErrNoProgress
		}
	}
	return rows, nil
}

func (store *Store) publishArchive(ctx context.Context, step int64, p partition, rows []archiveRow) error {
	return transact(ctx, store.db, func(tx *sql.Tx) error {
		if err := insertPartition(ctx, tx, step, p, rows); err != nil {
			return err
		}
		for batch := range slices.Chunk(rows, 200) {
			args := make([]any, 1, 1+3*len(batch))
			args[0] = step
			for _, row := range batch {
				args = append(args, row.InstrumentID, row.OpenAt, row.AvailableAt)
			}
			keys := `interval_ms=? AND (instrument_id,open_at,available_at) IN (VALUES ` + strings.Repeat(`(?,?,?),`, len(batch)-1) + `(?,?,?))`
			if _, err := tx.ExecContext(ctx, `DELETE FROM bar_revision WHERE `+keys, args...); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM bar_stage WHERE closed=1 AND `+keys, args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func insertPartition(ctx context.Context, tx *sql.Tx, step int64, p partition, rows []archiveRow) error {
	left, right := rows[0].OpenAt, rows[0].OpenAt
	for _, row := range rows {
		left = min(left, row.OpenAt)
		right = max(right, row.OpenAt)
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO bar_partition(interval_ms,from_at,to_at,path,sha256,rows,bytes,schema_version,published_at)
		VALUES(?,?,?,?,?,?,?,?,?) RETURNING id`, step, left, right+step, filepath.ToSlash(p.name), p.digest, p.count, p.size, p.version, time.Now().UnixMilli()).Scan(&id); err != nil {
		return err
	}
	seen := make(map[int64]bool)
	for _, row := range rows {
		if !seen[row.InstrumentID] {
			if _, err := tx.ExecContext(ctx, `INSERT INTO bar_partition_instrument VALUES(?,?)`, id, row.InstrumentID); err != nil {
				return err
			}
			seen[row.InstrumentID] = true
		}
	}
	return nil
}

func (store *Store) archiveSpace(ctx context.Context) error {
	return store.archiveScratchSpace(ctx, archiveFileLimit)
}

func (store *Store) archiveScratchSpace(ctx context.Context, scratch int64) error {
	usage, err := store.StorageUse(ctx)
	if err != nil {
		return err
	}
	if !archiveScratchAllowed(usage, scratch) {
		return ErrArchiveSpace
	}
	return nil
}

func archiveScratchAllowed(usage DiskUsage, scratch int64) bool {
	return !usage.Protected && usage.Available >= uint64(usage.Reserve+scratch) && usage.Total <= usage.Budget*95/100-scratch
}

func (store *Store) archivedBars(ctx context.Context, id, step, from, to, asOf int64) ([]market.Bar, error) {
	query, err := store.db.QueryContext(ctx, `SELECT p.path,p.sha256,p.rows,p.bytes,p.schema_version FROM bar_partition p
		JOIN bar_partition_instrument i ON i.partition_id=p.id WHERE i.instrument_id=? AND p.interval_ms=? AND p.from_at<? AND p.to_at>? ORDER BY p.id`, id, step, to, from)
	if err != nil {
		return nil, err
	}
	defer query.Close()
	var partitions []partition
	for query.Next() {
		var p partition
		if err := query.Scan(&p.name, &p.digest, &p.count, &p.size, &p.version); err != nil {
			return nil, err
		}
		partitions = append(partitions, p)
	}
	if err := query.Err(); err != nil || len(partitions) == 0 {
		return nil, err
	}
	root, err := os.OpenRoot(store.dataDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var result []market.Bar
	for _, p := range partitions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, err := root.Open(filepath.FromSlash(p.name))
		if err != nil {
			return nil, fmt.Errorf("%w: open Parquet fragment %s: %w", ErrArchiveUnavailable, p.name, err)
		}
		rows, err := readArchiveFile(file, p)
		file.Close()
		if err != nil {
			return nil, fmt.Errorf("%w: read Parquet fragment %s: %w", ErrArchiveUnavailable, p.name, err)
		}
		for _, row := range rows {
			if row.InstrumentID == id && row.OpenAt >= from && row.OpenAt < to && row.AvailableAt <= asOf {
				result = append(result, row.bar())
			}
		}
	}
	return result, nil
}
