package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func registerMarketBreadth(mux *http.ServeMux, store *storage.Store, quotes *market.Quotes) {
	mux.HandleFunc("GET /api/v1/sector-tags/{asset_id}", func(writer http.ResponseWriter, request *http.Request) {
		asset, err := strconv.ParseInt(request.PathValue("asset_id"), 10, 64)
		if err != nil || asset <= 0 {
			apiError(writer, 400, "invalid_asset", "资产标识无效")
			return
		}
		result, err := store.SectorTags(request.Context(), asset)
		writeSectorTags(writer, result, err)
	})
	mux.HandleFunc("PUT /api/v1/sector-tags/{asset_id}", func(writer http.ResponseWriter, request *http.Request) {
		asset, err := strconv.ParseInt(request.PathValue("asset_id"), 10, 64)
		if err != nil || asset <= 0 {
			apiError(writer, 400, "invalid_asset", "资产标识无效")
			return
		}
		var payload struct {
			Revision *int     `json:"revision"`
			Tags     []string `json:"tags"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || payload.Revision == nil || payload.Tags == nil || decoder.Decode(new(any)) != io.EOF {
			apiError(writer, 400, "invalid_sector_tags", "请提交标签列表和当前修订号")
			return
		}
		result, err := store.SetSectorTags(request.Context(), asset, *payload.Revision, payload.Tags, time.Now().UnixMilli())
		writeSectorTags(writer, result, err)
	})
	mux.HandleFunc("GET /api/v1/market-breadth", func(writer http.ResponseWriter, request *http.Request) {
		latest, reports, err := store.MarketBreadth(request.Context())
		if err != nil {
			apiError(writer, 500, "market_breadth_read_failed", "读取市场异动摘要失败")
			return
		}
		sectors, err := store.SectorBreadthReports(request.Context())
		if err != nil {
			apiError(writer, 500, "sector_breadth_read_failed", "读取板块异动摘要失败")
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
		writeJSON(writer, 200, map[string]any{"state": state, "latest": latest, "data": reports, "sector_reports": sectors})
	})
}

func writeSectorTags(writer http.ResponseWriter, result storage.SectorTags, err error) {
	switch {
	case errors.Is(err, storage.ErrInvalidSectorTags):
		apiError(writer, 400, "invalid_sector_tags", "最多 8 个不重复的标签，每项不超过 32 个汉字、字母、数字、空格、短横或下划线")
	case errors.Is(err, storage.ErrSectorLimit):
		apiError(writer, 409, "sector_limit", "已达到 32 个活动板块的上限")
	case errors.Is(err, storage.ErrConflict):
		apiError(writer, 409, "sector_revision_conflict", "标签或扫描状态已变更，请重新读取后编辑")
	case errors.Is(err, storage.ErrNotFound):
		apiError(writer, 404, "asset_not_found", "资产不存在")
	case err != nil:
		apiError(writer, 500, "sector_tags_failed", "无法读取或保存板块标签")
	default:
		writeJSON(writer, 200, result)
	}
}
