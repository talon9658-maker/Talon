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
	assets, err := fs.Sub(web.Assets, "dist")
	if err != nil {
		return fmt.Errorf("读取内嵌工作台: %w", err)
	}
	server, err := app.Start(config, assets, slog.Default())
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx)
}
