package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"talon/internal/market"
	"talon/internal/storage"
)

func registerCatalog(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("GET /api/v1/assets/{asset_id}/logo", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("asset_id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(w, 400, "invalid_asset_id", "资产标识无效")
			return
		}
		data, digest, err := store.AssetLogo(r.Context(), id)
		if errors.Is(err, storage.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			apiError(w, 500, "logo_read_failed", "读取币种图标失败")
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("ETag", strconv.Quote(digest))
		w.Header().Set("Cache-Control", "private, no-cache")
		if r.URL.Query().Get("v") == digest {
			w.Header().Set("Cache-Control", "private, max-age=2592000, immutable")
		}
		http.ServeContent(w, r, "logo.png", time.Time{}, bytes.NewReader(data))
	})
	mux.HandleFunc("GET /api/v1/assets", func(writer http.ResponseWriter, request *http.Request) {
		filter, limit, after, ok := catalogPageParams(writer, request)
		if !ok {
			return
		}
		items, err := store.Assets(request.Context(), filter, after, limit+1)
		if err != nil {
			apiError(writer, 500, "catalog_read_failed", "读取资产目录失败")
			return
		}
		var next *string
		if len(items) > limit {
			items = items[:limit]
			next = &items[limit-1].ID
		}
		writeJSON(writer, 200, struct {
			Data []market.Asset `json:"data"`
			Next *string        `json:"next_cursor"`
		}{items, next})
	})
	mux.HandleFunc("GET /api/v1/instruments", func(writer http.ResponseWriter, request *http.Request) {
		filter, limit, after, ok := catalogPageParams(writer, request)
		if !ok {
			return
		}
		items, err := store.FilteredInstruments(request.Context(), filter, after, limit+1)
		if err != nil {
			apiError(writer, 500, "catalog_read_failed", "读取交易目录失败")
			return
		}
		var next *string
		if len(items) > limit {
			items = items[:limit]
			next = &items[limit-1].ID
		}
		writeJSON(writer, 200, struct {
			Data []market.Instrument `json:"data"`
			Next *string             `json:"next_cursor"`
		}{items, next})
	})
	mux.HandleFunc("PUT /api/v1/watch/{asset_id}", func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			Watched  *bool `json:"watched"`
			Revision *int  `json:"revision"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || payload.Watched == nil || payload.Revision == nil || *payload.Revision < 0 || decoder.Decode(new(any)) != io.EOF {
			apiError(writer, 400, "invalid_watch", "需提供布尔 watched 和非负 revision")
			return
		}
		result, err := store.SetWatch(request.Context(), request.PathValue("asset_id"), *payload.Watched, *payload.Revision)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			apiError(writer, 404, "asset_not_found", "资产不存在")
		case errors.Is(err, storage.ErrConflict):
			apiError(writer, 409, "revision_conflict", "自选状态已变更，请刷新")
		case err != nil:
			apiError(writer, 500, "watch_write_failed", "保存自选失败")
		default:
			writeJSON(writer, 200, result)
		}
	})
	mux.HandleFunc("PUT /api/v1/watch-batch", func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			Watched *bool `json:"watched"`
			Items   []struct {
				Watched  *bool  `json:"watched"`
				AssetID  string `json:"asset_id"`
				Revision *int   `json:"revision"`
			} `json:"items"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 8192))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || len(payload.Items) == 0 || len(payload.Items) > storage.MaxWatchBatch || decoder.Decode(new(any)) != io.EOF {
			apiError(writer, 400, "invalid_watch_batch", "请提交自选状态及 1–50 个不重复的标的和修订号")
			return
		}
		targets := make([]storage.WatchTarget, 0, len(payload.Items))
		for _, item := range payload.Items {
			if item.Revision == nil || (item.Watched == nil) == (payload.Watched == nil) {
				apiError(writer, 400, "invalid_watch_batch", "请提供修订号，并选择统一或逐项设置自选状态")
				return
			}
			watched := item.Watched
			if watched == nil {
				watched = payload.Watched
			}
			targets = append(targets, storage.WatchTarget{Watched: *watched, AssetID: item.AssetID, Revision: *item.Revision})
		}
		result, err := store.SetWatchBatch(request.Context(), targets)
		switch {
		case errors.Is(err, storage.ErrInvalidWatchBatch):
			apiError(writer, 400, "invalid_watch_batch", "资产标识或修订号无效，或批次中包含重复标的")
		case errors.Is(err, storage.ErrNotFound):
			apiError(writer, 404, "asset_not_found", "部分资产不存在，未保存该批次")
		case errors.Is(err, storage.ErrConflict):
			apiError(writer, 409, "revision_conflict", "部分自选已变更，未保存该批次。请刷新后重新选择")
		case err != nil:
			apiError(writer, 500, "watch_write_failed", "保存自选批次失败")
		default:
			writeJSON(writer, 200, map[string]any{"data": result})
		}
	})
}

func catalogPageParams(writer http.ResponseWriter, request *http.Request) (storage.CatalogFilter, int, int64, bool) {
	params := request.URL.Query()
	filter, ok := catalogFilterParams(writer, params)
	if !ok {
		return filter, 0, 0, false
	}
	limit, after, err := pageParams(params.Get("limit"), params.Get("cursor"))
	if err != nil {
		apiError(writer, 400, "invalid_page", "分页参数无效")
		return filter, 0, 0, false
	}
	return filter, limit, after, true
}

func catalogFilterParams(writer http.ResponseWriter, params url.Values) (storage.CatalogFilter, bool) {
	filter := storage.CatalogFilter{Kind: market.Kind(params.Get("kind")), Status: params.Get("status"), Search: strings.TrimSpace(params.Get("q"))}
	if filter.Kind != "" && !validKind(filter.Kind) {
		apiError(writer, 400, "invalid_kind", "市场类型无效")
		return filter, false
	}
	switch filter.Status {
	case "", "PENDING", "TRADING", "HALTED", "DELISTING", "DELISTED", "UNKNOWN":
	default:
		apiError(writer, 400, "invalid_instrument_status", "交易对状态无效")
		return filter, false
	}
	if len(filter.Search) > 128 || !utf8.ValidString(filter.Search) {
		apiError(writer, 400, "invalid_catalog_search", "搜索词须为最多 128 字节的 UTF-8 文本")
		return filter, false
	}
	return filter, true
}

func pageParams(limitText, cursor string) (int, int64, error) {
	limit, after := 50, int64(0)
	var err error
	if limitText != "" {
		limit, err = strconv.Atoi(limitText)
		if err != nil || limit < 1 || limit > 500 {
			return 0, 0, errors.New("limit out of range")
		}
	}
	if cursor != "" {
		after, err = strconv.ParseInt(cursor, 10, 64)
		if err != nil || after < 1 {
			return 0, 0, errors.New("invalid cursor")
		}
	}
	return limit, after, nil
}

func apiError(writer http.ResponseWriter, status int, code, message string) {
	response := map[string]string{"code": code, "message": message}
	if requestID := writer.Header().Get("X-Request-ID"); requestID != "" {
		response["request_id"] = requestID
	}
	writeJSON(writer, status, response)
}

func writeJSON(writer http.ResponseWriter, status int, data any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(data)
}
