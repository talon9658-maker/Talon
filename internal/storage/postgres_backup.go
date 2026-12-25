package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/stdlib"
)

type backupWriter struct {
	target    io.Writer
	remaining int64
}

func (writer *backupWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > writer.remaining {
		return 0, errors.New("PostgreSQL dump exceeds the remaining backup budget")
	}
	n, err := writer.target.Write(data)
	writer.remaining -= int64(n)
	return n, err
}

func (store *Store) createPostgresBackup(ctx context.Context, root *os.Root, stage, name string, manifest BackupManifest, budget int64) (string, BackupManifest, error) {
	config, err := pgxConfig(store.postgresDSN)
	if err != nil {
		return "", manifest, err
	}
	staged, err := root.OpenRoot(stage)
	if err != nil {
		return "", manifest, err
	}
	defer staged.Close()
	// An exported snapshot stays open until pg_dump finishes. Keep that
	// connection separate from the serialized application transactions.
	backupDB := stdlib.OpenDB(*config)
	defer backupDB.Close()
	tx, err := backupDB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return "", manifest, err
	}
	defer tx.Rollback()
	var snapshot string
	if err := tx.QueryRowContext(ctx, "SELECT pg_export_snapshot()").Scan(&snapshot); err != nil {
		return "", manifest, err
	}
	var paths []BackupFile
	args := []string{"--no-password", "--format=custom", "--no-owner", "--no-privileges", "--snapshot=" + snapshot}
	if manifest.Scope == "core" {
		args = append(args, "--exclude-table-data=public.bar_partition", "--exclude-table-data=public.bar_partition_instrument")
	} else {
		paths, err = backupPartitions(ctx, tx)
		if err != nil {
			return "", manifest, err
		}
	}
	file, err := staged.OpenFile("talon.pgdump", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", manifest, err
	}
	if source, err := url.Parse(store.postgresDSN); err == nil && (source.Scheme == "postgres" || source.Scheme == "postgresql") {
		source.User = url.User(config.User)
		query := source.Query()
		query.Del("password")
		source.RawQuery = query.Encode()
		args = append(args, "--dbname="+source.String())
	}
	command := exec.CommandContext(ctx, "pg_dump", args...)
	command.Env = append(os.Environ(), "PGHOST="+config.Host, "PGPORT="+strconv.Itoa(int(config.Port)),
		"PGUSER="+config.User, "PGPASSWORD="+config.Password, "PGDATABASE="+config.Database)
	var stderr bytes.Buffer
	command.Stderr = &backupWriter{target: &stderr, remaining: 4096}
	command.Stdout = &backupWriter{target: file, remaining: budget}
	if err := errors.Join(command.Run(), file.Sync(), file.Close()); err != nil {
		message := strings.TrimSpace(stderr.String())
		if config.Password != "" {
			message = strings.ReplaceAll(message, config.Password, "[redacted]")
		}
		return "", manifest, fmt.Errorf("create PostgreSQL dump: %w %s", err, message)
	}
	if err := tx.Commit(); err != nil {
		return "", manifest, err
	}
	database, err := describeBackupFile(staged, "talon.pgdump", budget)
	if err != nil {
		return "", manifest, err
	}
	manifest.Files = append(manifest.Files, database)
	remaining := budget - database.Size
	for _, entry := range paths {
		if err := ctx.Err(); err != nil {
			return "", manifest, err
		}
		if entry.Size > remaining {
			return "", manifest, errors.New("archive exceeds the remaining backup budget")
		}
		if err := backupCopy(root, staged, entry); err != nil {
			return "", manifest, err
		}
		remaining -= entry.Size
		manifest.Files = append(manifest.Files, entry)
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", manifest, err
	}
	if len(body) > backupManifestLimit || int64(len(body)) > remaining {
		return "", manifest, errors.New("manifest exceeds the remaining backup budget")
	}
	file, err = staged.OpenFile("manifest.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", manifest, err
	}
	_, err = file.Write(body)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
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
