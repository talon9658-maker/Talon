package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"talon/internal/storage"
)

func SnapshotSQLite(ctx context.Context, directory, destination string) (err error) {
	lock, err := lockDataDirectory(directory)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	return storage.SnapshotSQLite(ctx, directory, destination)
}

func UpgradeData(ctx context.Context, source, destination string) (backup string, err error) {
	source, err = filepath.Abs(source)
	if err != nil {
		return "", err
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return "", err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return "", err
	}
	destination = filepath.Join(parent, filepath.Base(destination))
	if _, err := os.Lstat(destination); err == nil {
		return "", errors.New("升级需要一个尚不存在的新数据目录")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	relative, err := filepath.Rel(source, destination)
	if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return "", errors.New("新数据目录不能位于旧数据目录中")
	}
	lock, err := lockDataDirectory(source)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	backup, err = storage.CreatePreUpgradeBackup(ctx, source)
	if err != nil {
		return "", fmt.Errorf("无法创建升级前完整恢复点，旧库未升级: %w", err)
	}
	if err := storage.RestoreBackup(ctx, backup, destination); err != nil {
		return backup, fmt.Errorf("迁移新目录失败；旧库未升级，已保留恢复点 %q: %w", backup, err)
	}
	return backup, nil
}
