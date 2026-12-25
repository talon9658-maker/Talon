package app

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"talon/internal/ingest"
	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
)

type marketSourceHealth struct {
	market.SourceState
	Enabled    bool           `json:"enabled"`
	HTTPStatus map[string]int `json:"http_status,omitempty"`
}

func registerSources(mux *http.ServeMux, store *storage.Store, quotes *market.Quotes, online bool, controls ...*ingest.MarketControl) {
	control := optionalMarketControl(controls)
	var updates sync.Mutex
	mux.HandleFunc("PUT /api/v1/sources/markets/{kind}", func(w http.ResponseWriter, r *http.Request) {
		kind := market.Kind(r.PathValue("kind"))
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if kind != market.Spot && kind != market.Perpetual || decoder.Decode(&input) != nil || input.Enabled == nil || decoder.Decode(new(any)) != io.EOF {
			apiError(w, 400, "invalid_market_setting", "请选择市场与采集开关状态")
			return
		}
		if !online || control == nil {
			apiError(w, 503, "market_paused", "外部采集已全局暂停")
			return
		}
		updates.Lock()
		defer updates.Unlock()
		if err := store.SetMarketIngestion(r.Context(), kind, *input.Enabled); err != nil {
			apiError(w, 500, "market_setting_failed", "保存市场采集设置失败")
			return
		}
		control.Set(kind, *input.Enabled)
		writeJSON(w, 200, input)
	})
	mux.HandleFunc("GET /api/v1/sources", func(w http.ResponseWriter, r *http.Request) {
		feeds, err := store.NewsAndCalendarSources(r.Context())
		if err != nil {
			apiError(w, 500, "source_health_failed", "读取来源状态失败")
			return
		}
		for index := range feeds {
			feeds[index].Error = ""
		}
		incidents, err := store.QuoteQualityIncidents(r.Context())
		if err != nil {
			apiError(w, 500, "source_health_failed", "读取来源状态失败")
			return
		}
		markets := make(map[market.Kind]marketSourceHealth, 2)
		for kind, state := range quotes.Sources() {
			enabled := online && control.Enabled(kind)
			status := make(map[string]int)
			if control != nil && !enabled {
				state.Catalog, state.Stream = "paused", "paused"
			} else if enabled && state.Stream == "paused" {
				state.Catalog, state.Stream = "connecting", "connecting"
			}
			for _, incident := range incidents {
				if enabled && incident.Market == kind && incident.EndedAt == nil && incident.Symbol == "" && incident.HTTPStatus > 0 {
					if incident.Component == "catalog" && incident.State == state.Catalog || incident.Component == "stream" && incident.State == state.Stream {
						status[incident.Component] = incident.HTTPStatus
					}
				}
			}
			state.CatalogError, state.StreamError = "", ""
			markets[kind] = marketSourceHealth{state, enabled, status}
		}
		writeJSON(w, 200, struct {
			AsOf             int64                              `json:"as_of"`
			IngestionEnabled bool                               `json:"ingestion_enabled"`
			Markets          map[market.Kind]marketSourceHealth `json:"markets"`
			Feeds            []news.Source                      `json:"feeds"`
		}{time.Now().UnixMilli(), online, markets, feeds})
	})
}

func optionalMarketControl(controls []*ingest.MarketControl) *ingest.MarketControl {
	if len(controls) != 0 {
		return controls[0]
	}
	return nil
}
