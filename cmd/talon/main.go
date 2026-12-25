package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"talon/internal/app"
	"talon/internal/storage"
	"talon/web"
)

func main() {
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		slog.Error("TALON 启动失败", "error", err)
		os.Exit(1)
	}
}

func run() error {
	config, err := app.ParseConfig(os.Args[1:])
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if config.HealthProbe {
		return app.ProbeHealth(ctx, config)
	}
	if config.CheckUpgrade {
		if config.PostgresDSN != "" {
			store, err := storage.OpenPostgres(ctx, config.DataDir, config.PostgresDSN)
			if err != nil {
				return err
			}
			fmt.Println("current")
			return store.Close()
		}
		status, err := storage.UpgradeStatus(ctx, config.DataDir)
		if err != nil {
			return err
		}
		fmt.Println(status)
		return nil
	}
	if config.SnapshotTo != "" {
		return app.SnapshotSQLite(ctx, config.DataDir, config.SnapshotTo)
	}
	if config.ImportFrom != "" {
		report, err := storage.ImportSQLiteToPostgres(ctx, config.ImportFrom, config.DataDir, config.PostgresDSN)
		if err != nil {
			return err
		}
		return storage.WritePostgresImportReport(os.Stdout, report)
	}
	if config.UpgradeFrom != "" {
		backup, err := app.UpgradeData(ctx, config.UpgradeFrom, config.DataDir)
		if err != nil {
			return err
		}
		fmt.Printf("升级前完整恢复点: %s\n已升级至新目录: %s\n", backup, config.DataDir)
		return nil
	}
	if config.RestoreFrom != "" {
		if err := storage.RestoreBackup(ctx, config.RestoreFrom, config.DataDir); err != nil {
			return err
		}
		fmt.Printf("备份已恢复至 %s\n", config.DataDir)
		return nil
	}
	assets, err := fs.Sub(web.Assets, "dist")
	if err != nil {
		return fmt.Errorf("读取内嵌工作台: %w", err)
	}
	server, err := app.Start(config, assets, slog.Default())
	if err != nil {
		return err
	}
	return server.Run(ctx)
}
