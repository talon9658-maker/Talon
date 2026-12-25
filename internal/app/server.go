package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gofrs/flock"

	"talon/internal/ingest"
	"talon/internal/market"
	"talon/internal/notify"
	"talon/internal/storage"
)

type Server struct {
	assets        fs.FS
	listener      net.Listener
	httpAddress   string
	server        *http.Server
	lock          *flock.Flock
	logger        *slog.Logger
	store         *storage.Store
	quotes        *market.Quotes
	depth         *market.DepthCache
	marketEnabled bool
	readOnly      bool
	pauseDelivery bool
	marketControl *ingest.MarketControl
	channels      []notify.Channel
}

func Start(config Config, assets fs.FS, logger *slog.Logger) (*Server, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	channels, err := notificationChannels(config.MarketEnabled && !config.ReadOnly)
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(assets, "index.html"); err != nil {
		return nil, fmt.Errorf("读取内嵌工作台入口: %w", err)
	}
	if err := os.MkdirAll(config.DataDir, 0700); err != nil {
		return nil, fmt.Errorf("创建数据目录 %q: %w，请检查写权限或使用 -data-dir", config.DataDir, err)
	}
	lock, err := lockDataDirectory(config.DataDir)
	if err != nil {
		return nil, err
	}
	if err := checkWritable(config.DataDir); err != nil {
		return nil, errors.Join(fmt.Errorf("数据目录 %q 不可写: %w，请检查写权限或使用 -data-dir", config.DataDir, err), lock.Close())
	}
	listener, err := net.Listen("tcp", config.Listen)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("监听 %s: %w，请检查端口或使用 -listen", config.Listen, err), lock.Close())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var store *storage.Store
	if config.PostgresDSN != "" {
		store, err = storage.OpenPostgres(ctx, config.DataDir, config.PostgresDSN)
	} else {
		store, err = storage.OpenCurrent(ctx, filepath.Join(config.DataDir, "talon.db"))
	}
	if err != nil {
		if config.PostgresDSN == "" && errors.Is(err, storage.ErrUpgradeRequired) {
			err = fmt.Errorf("请用 -upgrade-from %q -data-dir <全新目录> 先创建旧版恢复点并升级: %w", config.DataDir, err)
		}
		return nil, errors.Join(fmt.Errorf("打开应用数据库: %w", err), listener.Close(), lock.Close())
	}
	quotes := market.NewQuotes()
	settings, err := store.MarketIngestionSettings(ctx)
	if err != nil {
		return nil, errors.Join(err, store.Close(), listener.Close(), lock.Close())
	}
	marketEnabled := config.MarketEnabled && !config.ReadOnly
	marketControl := ingest.NewMarketControl(marketEnabled, settings)
	depth := market.NewDepthCache()
	store.AttachDepthCache(depth)
	store.ConfigureExternalTargets(externalTargets(channels))
	httpAddress := listener.Addr().String()
	if config.ContainerHost != "" {
		httpAddress = config.ContainerHost
	}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if !marketControl.Enabled(kind) {
			quotes.CatalogStatus(kind, "paused", "", time.Time{})
			quotes.StreamStatus(kind, "paused", "")
		}
	}
	handler := newHandler(httpAddress, assets, store, quotes, depth, marketEnabled, channels, config.DevWeb, marketControl)
	if config.ReadOnly {
		next := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				apiError(w, http.StatusServiceUnavailable, "migration_preview", "数据库迁移验证中，当前为只读模式")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	return &Server{
		assets:        assets,
		listener:      listener,
		httpAddress:   httpAddress,
		lock:          lock,
		logger:        logger,
		store:         store,
		quotes:        quotes,
		depth:         depth,
		marketEnabled: marketEnabled,
		readOnly:      config.ReadOnly,
		pauseDelivery: config.PauseDelivery,
		marketControl: marketControl,
		channels:      channels,
		server: &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 5 * time.Second,
			WriteTimeout:      15 * time.Second,
			IdleTimeout:       60 * time.Second,
		},
	}, nil
}

func lockDataDirectory(directory string) (*flock.Flock, error) {
	lock := flock.New(filepath.Join(directory, "talon.lock"), flock.SetFlag(os.O_CREATE|os.O_RDWR))
	locked, err := lock.TryLock()
	if err != nil {
		return nil, fmt.Errorf("锁定数据目录 %q: %w，请检查写权限或使用 -data-dir", directory, err)
	}
	if !locked {
		return nil, fmt.Errorf("数据目录 %q 已被其他 TALON 实例使用，请先退出该实例", directory)
	}
	return lock, nil
}

func checkWritable(directory string) error {
	probe, err := os.CreateTemp(directory, ".talon-write-check-*")
	if err != nil {
		return err
	}
	closeErr := probe.Close()
	return errors.Join(closeErr, os.Remove(probe.Name()))
}

func (instance *Server) Addr() string {
	return instance.listener.Addr().String()
}

func (instance *Server) Run(ctx context.Context) (err error) {
	defer func() { err = errors.Join(err, instance.store.Close(), instance.lock.Close()) }()
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	instance.server.BaseContext = func(net.Listener) context.Context { return workerCtx }
	workersDone := make(chan struct{})
	go func() {
		defer close(workersDone)
		if instance.readOnly {
			return
		}
		var workers sync.WaitGroup
		workers.Go(func() { ingest.RunArchive(workerCtx, instance.store, instance.logger) })
		workers.Go(func() { ingest.RunBackupRotation(workerCtx, instance.store, instance.logger) })
		workers.Go(func() { ingest.RunStorageSampling(workerCtx, instance.store, instance.logger) })
		workers.Go(func() { runStrategySchedule(workerCtx, instance.store, instance.logger) })
		workers.Go(func() { runTrackingSchedule(workerCtx, instance.store, instance.logger) })
		workers.Go(func() { ingest.RunCalendar(workerCtx, instance.store, instance.logger, instance.marketEnabled) })
		if instance.marketEnabled {
			workers.Go(func() { ingest.RunAssetLogos(workerCtx, instance.store, instance.assets, instance.logger) })
			workers.Go(func() { runBarBackfillJobs(workerCtx, instance.store, instance.logger, instance.marketControl) })
			workers.Go(func() { runTradeReplayJobs(workerCtx, instance.store, instance.logger, instance.marketControl) })
			workers.Go(func() { ingest.RunAnomalyFollowups(workerCtx, instance.store, instance.logger) })
			if !instance.pauseDelivery {
				workers.Go(func() { runNotifications(workerCtx, instance.store, instance.channels, instance.logger) })
			}
			workers.Go(func() {
				ingest.Run(workerCtx, instance.store, instance.quotes, instance.depth, instance.logger, instance.marketControl)
			})
			workers.Go(func() { instance.sampleSpotScores(workerCtx) })
			workers.Go(func() { ingest.RunNews(workerCtx, instance.store, instance.logger) })
		}
		workers.Wait()
	}()
	defer func() { cancelWorkers(); <-workersDone }()
	instance.logger.Info("TALON 已启动", "url", "http://"+instance.httpAddress)
	serveDone := make(chan error, 1)
	go func() { serveDone <- instance.server.Serve(instance.listener) }()
	select {
	case err = <-serveDone:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownErr := instance.server.Shutdown(shutdownCtx)
		if shutdownErr != nil {
			shutdownErr = errors.Join(shutdownErr, instance.server.Close())
		}
		if serveErr := <-serveDone; !errors.Is(serveErr, http.ErrServerClosed) {
			return errors.Join(shutdownErr, serveErr)
		}
		return shutdownErr
	}
}
