package app

import (
	"net/http"

	"talon/internal/storage"
)

func registerQuoteQuality(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/quote-quality-incidents", func(writer http.ResponseWriter, request *http.Request) {
		rows, err := store.QuoteQualityIncidents(request.Context())
		if err != nil {
			apiError(writer, 500, "quote_quality_read_failed", "读取行情源质量事件失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": rows})
	})
}
