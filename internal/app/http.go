package app

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"time"
)

const version = "0.1.0-dev"

func newHandler(address string, assets fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json; charset=utf-8")
		writer.Header().Set("Cache-Control", "no-store")
		status := struct {
			Version string `json:"version"`
			Live    bool   `json:"live"`
			Ready   bool   `json:"ready"`
			AsOf    int64  `json:"as_of"`
			Market  string `json:"market"`
		}{version, true, true, time.Now().UnixMilli(), "not_connected"}
		_ = json.NewEncoder(writer).Encode(status)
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
