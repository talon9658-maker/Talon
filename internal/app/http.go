package app

import (
	"io/fs"
	"net/http"
	"time"

	"talon/internal/market"
	"talon/internal/notify"
	"talon/internal/storage"
)

const version = "0.1.0-dev"

func newHandler(address string, assets fs.FS, store *storage.Store, quotes *market.Quotes, depth *market.DepthCache, marketEnabled bool, channels []notify.Channel) http.Handler {
	mux := http.NewServeMux()
	registerCatalog(mux, store)
	registerQuotes(mux, store, quotes)
	registerBars(mux, store, marketEnabled)
	registerDerivatives(mux, store)
	registerNews(mux, store)
	registerCalendar(mux, store)
	registerTrades(mux, store)
	registerMarketAnalysis(mux, store, depth)
	registerRadar(mux, store, depth)
	registerStrategy(mux, store)
	registerNotifications(mux, store, channels)
	registerSystem(mux, store)
	mux.HandleFunc("GET /api/v1/health", func(writer http.ResponseWriter, request *http.Request) {
		sources := quotes.Sources()
		marketStatus := "not_connected"
		if sources[market.Spot].Stream == "online" && sources[market.Perpetual].Stream == "online" {
			marketStatus = "online"
		} else if sources[market.Spot].Stream == "online" || sources[market.Perpetual].Stream == "online" {
			marketStatus = "partial"
		}
		status := struct {
			Version string                             `json:"version"`
			Live    bool                               `json:"live"`
			Ready   bool                               `json:"ready"`
			AsOf    int64                              `json:"as_of"`
			Market  string                             `json:"market"`
			Sources map[market.Kind]market.SourceState `json:"sources"`
		}{version, true, true, time.Now().UnixMilli(), marketStatus, sources}
		writeJSON(writer, http.StatusOK, status)
	})
	mux.Handle("GET /assets/", http.FileServerFS(assets))
	mux.HandleFunc("GET /{$}", func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(writer, request, assets, "index.html")
	})
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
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
