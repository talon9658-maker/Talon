package app

import (
	"net/http"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func registerMarketBreadth(mux *http.ServeMux, store *storage.Store, quotes *market.Quotes) {
	mux.HandleFunc("GET /api/v1/market-breadth", func(writer http.ResponseWriter, request *http.Request) {
		latest, reports, err := store.MarketBreadth(request.Context())
		if err != nil {
			apiError(writer, 500, "market_breadth_read_failed", "读取市场异动摘要失败")
			return
		}
		sources := quotes.Sources()
		now := time.Now().UnixMilli()
		state := "warming_up"
		switch {
		case !market.PriceScanSourceReady(sources[market.Spot], now) || !market.PriceScanSourceReady(sources[market.Perpetual], now):
			state = "sources_unavailable"
		case latest != nil && latest.AvailableAt < max(sources[market.Spot].ConnectedAt, sources[market.Perpetual].ConnectedAt):
			state = "warming_up"
		case latest != nil && latest.AvailableAt <= now && now-latest.AvailableAt <= (90*time.Second).Milliseconds():
			state = latest.Status
		case latest != nil:
			state = "stale"
		}
		writeJSON(writer, 200, map[string]any{"state": state, "latest": latest, "data": reports})
	})
}
