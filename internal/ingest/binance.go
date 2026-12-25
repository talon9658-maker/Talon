package ingest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"sync"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

func Run(ctx context.Context, store *storage.Store, quotes *market.Quotes, depth *market.DepthCache, logger *slog.Logger, control *MarketControl) {
	var workers sync.WaitGroup
	workers.Go(func() { runPriceScan(ctx, store, quotes, logger) })
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		workers.Go(func() {
			for control.wait(ctx, kind) {
				session, cancel, enabled := control.Session(ctx, kind)
				if !enabled {
					continue
				}
				quotes.CatalogStatus(kind, "connecting", "", time.Time{})
				quotes.StreamStatus(kind, "connecting", "")
				runMarketCollectors(session, kind, store, quotes, depth, logger)
				cancel()
				quotes.CatalogStatus(kind, "paused", "", time.Time{})
				quotes.StreamStatus(kind, "paused", "")
			}
		})
	}
	workers.Wait()
}

func runMarketCollectors(ctx context.Context, kind market.Kind, store *storage.Store, quotes *market.Quotes, depth *market.DepthCache, logger *slog.Logger) {
	var workers sync.WaitGroup
	endpoint := binance.PublicEndpoint(kind)
	streamClient := binance.Client{HTTP: &http.Client{Timeout: 12 * time.Second}, Endpoint: endpoint}
	barClient := binance.Client{HTTP: &http.Client{Timeout: 10 * time.Second}, Endpoint: endpoint}
	if kind == market.Spot {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSHandshakeTimeout = 15 * time.Second
		defer transport.CloseIdleConnections()
		streamClient.HTTP = &http.Client{Transport: transport, Timeout: 20 * time.Second}
		barClient = streamClient
	}
	workers.Go(func() {
		runMarket(ctx, kind, streamClient, store, quotes, logger)
	})
	workers.Go(func() {
		runDepth(ctx, kind, binance.Client{HTTP: &http.Client{Timeout: 10 * time.Second}, Endpoint: binance.PublicEndpoint(kind)}, store, depth, logger)
	})
	workers.Go(func() {
		runTrades(ctx, kind, streamClient, store, logger)
	})
	workers.Go(func() {
		runWatchedBars(ctx, kind, barClient, store, logger)
	})
	workers.Go(func() {
		runStrategyBars(ctx, kind, binance.Client{HTTP: &http.Client{Timeout: 5 * time.Second}, Endpoint: binance.PublicEndpoint(kind)}, store, logger)
	})
	if kind == market.Perpetual {
		workers.Go(func() {
			runOIHistory(ctx, binance.Client{HTTP: &http.Client{Timeout: 5 * time.Second}, Endpoint: binance.PublicEndpoint(kind)}, store, logger)
		})
		workers.Go(func() {
			runRatios(ctx, binance.Client{HTTP: &http.Client{Timeout: 5 * time.Second}, Endpoint: binance.PublicEndpoint(kind)}, store, logger)
		})
		workers.Go(func() {
			client := binance.Client{HTTP: &http.Client{Timeout: 5 * time.Second}, Endpoint: binance.PublicEndpoint(kind)}
			runDerivatives(ctx, client, store, logger)
		})
	}
	workers.Wait()
}

func runMarket(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, quotes *market.Quotes, logger *slog.Logger) {
	ready := make(chan struct{})
	var workers sync.WaitGroup
	workers.Go(func() { refreshCatalog(ctx, kind, client, store, quotes, logger, ready) })
	select {
	case <-ready:
		runStream(ctx, kind, client, store, quotes, logger)
	case <-ctx.Done():
	}
	workers.Wait()
}

func refreshCatalog(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, quotes *market.Quotes, logger *slog.Logger, ready chan struct{}) {
	var started bool
	var diagnostics quoteQualityRecorder
	reload := func() error {
		symbols, err := store.TradingSymbols(ctx, kind)
		if err != nil {
			return err
		}
		quotes.Directory(kind, symbols)
		if len(symbols) > 0 && !started {
			close(ready)
			started = true
		}
		return nil
	}
	if err := reload(); err != nil && ctx.Err() == nil {
		logger.Warn("读取缓存目录失败", "kind", kind, "error", err)
	}
	var retry catalogBackoff
	for ctx.Err() == nil {
		catalog, err := client.Catalog(ctx, kind)
		delay := retry.next(kind, err)
		now := time.Now()
		if err == nil {
			err = store.SaveCatalog(ctx, "binance", kind, catalog.Listings, now)
		}
		if err == nil {
			err = reload()
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			quotes.CatalogStatus(kind, marketConnectionStatus(err), reason(err), now)
			diagnostics.observe(ctx, store, logger, kind, "catalog", failureStatus(err), quoteFailureCode(err), now)
			logger.Warn("刷新 Binance 目录失败", "kind", kind, "error", err, "retry_in", delay)
		} else {
			quotes.CatalogStatus(kind, "ready", "", now)
			diagnostics.observe(ctx, store, logger, kind, "catalog", "healthy", 0, now)
			logger.Info("已刷新 Binance 目录", "kind", kind, "included", len(catalog.Listings), "excluded", len(catalog.Excluded), "pending", len(catalog.Pending))
		}
		if !wait(ctx, delay) {
			return
		}
	}
}

type catalogBackoff struct {
	delay time.Duration
}

func (retry *catalogBackoff) next(kind market.Kind, err error) time.Duration {
	const normal = 5 * time.Minute
	var networkError net.Error
	interrupted := errors.As(err, &networkError) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
	if kind == market.Spot && interrupted {
		retry.delay = min(normal, max(15*time.Second, 2*retry.delay))
		return retry.delay
	}
	retry.delay = 0
	return retryDelay(err, normal)
}

func runStream(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, quotes *market.Quotes, logger *slog.Logger) {
	var diagnostics quoteQualityRecorder
	watchOffset := 0
	watchCtx, cancel := context.WithCancel(ctx)
	var watcher sync.WaitGroup
	watcher.Go(func() {
		for wait(watchCtx, 5*time.Second) {
			diagnostics.checkSilence(watchCtx, store, quotes, logger, kind)
		}
	})
	defer func() { cancel(); watcher.Wait() }()
	backoff := time.Second
	for ctx.Err() == nil {
		quotes.StreamStatus(kind, "connecting", "")
		snapshot, err := client.Snapshot(ctx)
		if err == nil {
			quotes.ApplySnapshot(kind, snapshot, time.Now())
		}
		if ctx.Err() != nil {
			return
		}
		var failure *binance.HTTPError
		streamErr := err
		if !errors.As(err, &failure) || (failure.Status != 451 && failure.Status != 403 && failure.Status != 429 && failure.Status != 418) {
			streamResult := make(chan error, 1)
			recovered := make(chan struct{}, 1)
			go func() {
				streamResult <- client.Stream(ctx, func(batch []market.Ticker, received time.Time) {
					if diagnostics.applyStream(ctx, store, quotes, logger, kind, batch, received) {
						select {
						case recovered <- struct{}{}:
						default:
						}
					}
				})
			}()
			poll := time.NewTicker(15 * time.Second)
			waiting := true
			for waiting {
				select {
				case streamErr = <-streamResult:
					waiting = false
				case <-recovered:
					backoff = time.Second
				case <-poll.C:
					watchOffset = refreshWatchedQuotes(ctx, kind, client, store, quotes, logger, watchOffset)
				case <-ctx.Done():
					poll.Stop()
					<-streamResult
					return
				}
			}
			poll.Stop()
		}
		if ctx.Err() != nil {
			return
		}
		quotes.StreamStatus(kind, marketConnectionStatus(streamErr), reason(streamErr))
		diagnostics.observe(ctx, store, logger, kind, "stream", failureStatus(streamErr), quoteFailureCode(streamErr), time.Now())
		logger.Warn("Binance 行情流已断开", "kind", kind, "error", streamErr)
		if !wait(ctx, retryDelay(streamErr, backoff+time.Duration(rand.Int64N(int64(backoff/2))))) {
			return
		}
		backoff = min(2*backoff, time.Minute)
	}
}

func refreshWatchedQuotes(ctx context.Context, kind market.Kind, client binance.Client, store *storage.Store, quotes *market.Quotes, logger *slog.Logger, offset int) int {
	const batchSize = 50
	symbols, total, err := store.WatchedSymbols(ctx, kind, batchSize, offset)
	if err != nil {
		logger.Warn("读取自选币种失败，跳过报价核对", "kind", kind, "error", err)
		return offset
	}
	if len(symbols) == 0 {
		return 0
	}
	rows, err := client.SnapshotSymbols(ctx, symbols)
	if err != nil {
		logger.Warn("自选币种报价核对失败", "kind", kind, "error", err)
		return offset
	}
	quotes.ApplySnapshot(kind, rows, time.Now())
	return (offset + len(symbols)) % total
}

func marketConnectionStatus(err error) string {
	var networkError net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkError) && networkError.Timeout() {
		return "timeout"
	}
	return failureStatus(err)
}

func failureStatus(err error) string {
	var failure *binance.HTTPError
	if errors.As(err, &failure) {
		switch failure.Status {
		case 451, 403:
			return "restricted"
		case 429, 418:
			return "rate_limited"
		}
	}
	return "offline"
}

func reason(err error) string {
	var failure *binance.HTTPError
	if errors.As(err, &failure) {
		return failure.Error()
	}
	return "数据源暂不可用，详细信息见后台日志"
}

func retryDelay(err error, fallback time.Duration) time.Duration {
	var failure *binance.HTTPError
	if errors.As(err, &failure) {
		fallback = max(fallback, time.Until(failure.RetryAt))
		switch failure.Status {
		case 451, 403:
			fallback = max(fallback, 15*time.Minute)
		case 429, 418:
			fallback = max(fallback, time.Minute)
		}
	}
	return fallback
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
