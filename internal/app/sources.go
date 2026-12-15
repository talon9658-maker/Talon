package app

import (
	"net/http"
	"time"

	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
)

func registerSources(mux *http.ServeMux, store *storage.Store, quotes *market.Quotes, online bool) {
	mux.HandleFunc("GET /api/v1/sources", func(w http.ResponseWriter, r *http.Request) {
		feeds, err := store.NewsAndCalendarSources(r.Context())
		if err != nil {
			apiError(w, 500, "source_health_failed", "读取来源状态失败")
			return
		}
		for index := range feeds {
			feeds[index].Error = ""
		}
		markets := quotes.Sources()
		for kind, state := range markets {
			state.CatalogError, state.StreamError = "", ""
			markets[kind] = state
		}
		writeJSON(w, 200, struct {
			AsOf             int64                              `json:"as_of"`
			IngestionEnabled bool                               `json:"ingestion_enabled"`
			Markets          map[market.Kind]market.SourceState `json:"markets"`
			Feeds            []news.Source                      `json:"feeds"`
		}{time.Now().UnixMilli(), online, markets, feeds})
	})
}
