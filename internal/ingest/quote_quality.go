package ingest

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

type quoteQualityRecorder struct {
	mu            sync.Mutex
	state         string
	status        int
	stamp         int64
	pendingState  string
	pendingStatus int
	lastFailure   time.Time
}

func (recorder *quoteQualityRecorder) applyStream(ctx context.Context, store *storage.Store, quotes *market.Quotes, logger *slog.Logger, kind market.Kind, batch []market.Ticker, received time.Time) bool {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if !quotes.Apply(kind, batch, received, true) {
		return false
	}
	recorder.write(ctx, store, logger, storage.MarketQualitySource{Market: kind, Component: "stream"}, "healthy", 0, time.Now())
	return true
}

func (recorder *quoteQualityRecorder) observe(ctx context.Context, store *storage.Store, logger *slog.Logger, kind market.Kind, component, state string, httpStatus int, at time.Time) {
	recorder.observeMarket(ctx, store, logger, storage.MarketQualitySource{Market: kind, Component: component}, state, httpStatus, at)
}

func (recorder *quoteQualityRecorder) observeMarket(ctx context.Context, store *storage.Store, logger *slog.Logger, source storage.MarketQualitySource, state string, httpStatus int, at time.Time) {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	recorder.write(ctx, store, logger, source, state, httpStatus, at)
}

func (recorder *quoteQualityRecorder) write(ctx context.Context, store *storage.Store, logger *slog.Logger, source storage.MarketQualitySource, state string, httpStatus int, at time.Time) {
	if store == nil || recorder.state == state && recorder.status == httpStatus {
		return
	}
	stamp := at.UnixMilli()
	if stamp < recorder.stamp || (recorder.pendingState == state && recorder.pendingStatus == httpStatus && at.Sub(recorder.lastFailure) < time.Second) {
		return
	}
	writeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := store.RecordMarketQuality(writeCtx, source, state, httpStatus, stamp); err != nil {
		if ctx.Err() == nil {
			logger.Warn("记录行情源质量事件失败", "kind", source.Market, "component", source.Component, "symbol", source.Symbol, "error", err)
		}
		recorder.pendingState, recorder.pendingStatus, recorder.lastFailure = state, httpStatus, at
		return
	}
	recorder.state, recorder.status, recorder.stamp = state, httpStatus, stamp
	recorder.pendingState = ""
}

func (recorder *quoteQualityRecorder) checkSilence(ctx context.Context, store *storage.Store, quotes *market.Quotes, logger *slog.Logger, kind market.Kind) {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	now := time.Now()
	if quoteStreamSilent(quotes.Sources()[kind], now.UnixMilli()) {
		recorder.write(ctx, store, logger, storage.MarketQualitySource{Market: kind, Component: "stream"}, "stale", 0, now)
	}
}

func quoteFailureCode(err error) int {
	var failure *binance.HTTPError
	if errors.As(err, &failure) && failure.Status >= 400 && failure.Status <= 599 {
		return failure.Status
	}
	return 0
}

func quoteStreamSilent(state market.SourceState, stamp int64) bool {
	return state.Stream == "online" && state.ConnectedAt > 0 && stamp-state.ConnectedAt > market.QuoteFreshness.Milliseconds() && !market.FreshQuote(state, stamp)
}

var errMarketProcessing = errors.New("local market data processing failed")

func streamFailureStatus(err error) string {
	switch {
	case errors.Is(err, market.ErrDepthGap):
		return "gap"
	case errors.Is(err, errMarketProcessing):
		return "processing"
	default:
		return failureStatus(err)
	}
}

func reconcileMarketQuality(ctx context.Context, store *storage.Store, logger *slog.Logger, kind market.Kind, component string, targets []storage.BarTarget) bool {
	symbols := make([]string, 0, len(targets))
	for _, target := range targets {
		symbols = append(symbols, target.Symbol)
	}
	operation, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := store.CloseUnsubscribedMarketQuality(operation, kind, component, symbols, time.Now()); err != nil {
		if ctx.Err() == nil {
			logger.Warn("结束已退订市场质量事件失败", "kind", kind, "component", component, "error", err)
		}
		return false
	}
	return true
}
