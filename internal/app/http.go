package app

import (
	"io/fs"
	"net/http"
	"time"

	"talon/internal/market"
	"talon/internal/notify"
	"talon/internal/storage"
)

var version = "0.1.0-dev"

func newHandler(address string, assets fs.FS, store *storage.Store, quotes *market.Quotes, depth *market.DepthCache, marketEnabled bool, channels []notify.Channel) http.Handler {
	mux := http.NewServeMux()
	var feed feedCounters
	registerCatalog(mux, store)
	registerQuotes(mux, store, quotes, &feed)
	registerBars(mux, store, marketEnabled, &http.Client{Timeout: 10 * time.Second})
	registerBarBackfillJobs(mux, store, marketEnabled)
	registerDerivatives(mux, store)
	registerAnomalyAlerts(mux, store)
	registerTimeline(mux, store)
	registerMarketBreadth(mux, store, quotes)
	registerQuoteQuality(mux, store)
	registerNews(mux, store)
	registerSources(mux, store, quotes, marketEnabled)
	registerCalendar(mux, store)
	registerTrades(mux, store)
	registerMarketAnalysis(mux, store, depth)
	registerRadar(mux, store, depth)
	registerStrategy(mux, store)
	registerNotifications(mux, store, channels)
	registerSystem(mux, store, quotes, &feed)
	mux.HandleFunc("GET /api/v1/health", func(writer http.ResponseWriter, request *http.Request) {
		sources := quotes.Sources()
		now := time.Now().UnixMilli()
		spot, perp := market.FreshQuote(sources[market.Spot], now), market.FreshQuote(sources[market.Perpetual], now)
		marketStatus := "not_connected"
		if spot && perp {
			marketStatus = "online"
		} else if spot || perp {
			marketStatus = "partial"
		}
		status := struct {
			Version string                             `json:"version"`
			Live    bool                               `json:"live"`
			Ready   bool                               `json:"ready"`
			AsOf    int64                              `json:"as_of"`
			Market  string                             `json:"market"`
			Sources map[market.Kind]market.SourceState `json:"sources"`
		}{version, true, true, now, marketStatus, sources}
		writeJSON(writer, http.StatusOK, status)
	})
	mux.Handle("GET /assets/", http.FileServerFS(assets))
	mux.HandleFunc("GET /{$}", func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(writer, request, assets, "index.html")
	})
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestID := newRequestID()
		writer.Header().Set("X-Request-ID", requestID)
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		if request.Host != address {
			http.Error(writer, "Invalid host", http.StatusForbidden)
			return
		}
		if origin := request.Header.Get("Origin"); origin != "" && origin != "http://"+address {
			http.Error(writer, "Invalid origin", http.StatusForbidden)
			return
		}
		if request.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(writer, "Invalid request site", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(writer, request)
	})
}
