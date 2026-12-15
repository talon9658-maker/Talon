package ingest

import (
	"context"
	"log/slog"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

func runPriceScan(ctx context.Context, store *storage.Store, quotes *market.Quotes, logger *slog.Logger) {
	var spot, perpetual market.PriceScanner
	var spotEpoch, perpetualEpoch uint64
	for {
		next := time.Now().Truncate(time.Minute).Add(time.Minute)
		if !wait(ctx, time.Until(next)) {
			return
		}
		now := time.Now()
		spotFrame, perpetualFrame := quotes.PriceScanFrames(now)
		if spotEpoch != spotFrame.Interruptions {
			spot = market.PriceScanner{}
			spotEpoch = spotFrame.Interruptions
		}
		if perpetualEpoch != perpetualFrame.Interruptions {
			perpetual = market.PriceScanner{}
			perpetualEpoch = perpetualFrame.Interruptions
		}
		ready := market.PriceScanSourceReady(spotFrame.State, now.UnixMilli()) && market.PriceScanSourceReady(perpetualFrame.State, now.UnixMilli())
		if err := store.RecordPriceScan(ctx, now, ready, spot.Observe(now, spotFrame.Quotes), perpetual.Observe(now, perpetualFrame.Quotes)); err != nil && ctx.Err() == nil {
			logger.Warn("保存 L1 扫描与市场广度失败", "error", err)
		}
	}
}
