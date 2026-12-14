package ingest

import (
	"context"
	"log/slog"
	"strconv"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

func runPriceScan(ctx context.Context, kind market.Kind, store *storage.Store, quotes *market.Quotes, logger *slog.Logger) {
	var scanner market.PriceScanner
	for {
		next := time.Now().Truncate(time.Minute).Add(time.Minute)
		if !wait(ctx, time.Until(next)) {
			return
		}
		now := time.Now()
		candidates := scanner.Observe(now, quotes.ScanPrices(kind, now))
		if len(candidates) == 0 {
			continue
		}
		batch := make(map[int64][]market.AnomalyCandidate)
		for after := int64(0); ; {
			instruments, err := store.Instruments(ctx, kind, after, 500)
			if err != nil {
				if ctx.Err() == nil {
					logger.Warn("读取 L1 扫描目录失败", "kind", kind, "error", err)
				}
				break
			}
			for _, instrument := range instruments {
				id, err := strconv.ParseInt(instrument.ID, 10, 64)
				if err != nil {
					continue
				}
				after = id
				if rows := candidates[instrument.Symbol]; instrument.Status == "TRADING" && len(rows) > 0 {
					batch[id] = rows
				}
			}
			if len(instruments) < 500 {
				break
			}
		}
		if err := store.ApplyMarketAnomalies(ctx, batch); err != nil && ctx.Err() == nil {
			logger.Warn("保存 L1 扫描结果失败", "kind", kind, "error", err)
		}
	}
}
