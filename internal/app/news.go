package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"talon/internal/news"
	"talon/internal/storage"
	"time"
)

func registerNews(mux *http.ServeMux, store *storage.Store) {
	registerNewsTranslation(mux, store)
	registerNewsCorroboration(mux, store)
	var newsHeatQuery sync.Mutex
	mux.HandleFunc("GET /api/v1/news-heat/ranking", func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.RawQuery != "" {
			apiError(writer, 400, "invalid_news_heat_ranking", "新闻自选排行仅支持当前时点")
			return
		}
		if !newsHeatQuery.TryLock() {
			apiError(writer, 503, "news_heat_busy", "正在计算另一项新闻热度，请稍后再试")
			return
		}
		defer newsHeatQuery.Unlock()
		ctx, cancel := context.WithTimeout(request.Context(), 4*time.Second)
		defer cancel()
		result, err := store.NewsHeatRanking(ctx, time.Now().UnixMilli())
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			apiError(writer, 503, "news_heat_timeout", "新闻热度查询超时，请稍后再试")
		case err != nil:
			apiError(writer, 500, "news_heat_read_failed", "读取新闻热度失败")
		default:
			writeJSON(writer, 200, result)
		}
	})
	mux.HandleFunc("GET /api/v1/news-heat", func(writer http.ResponseWriter, request *http.Request) {
		params := request.URL.Query()
		asset, err := strconv.ParseInt(params.Get("asset_id"), 10, 64)
		if err != nil || asset <= 0 {
			apiError(writer, 400, "invalid_asset", "资产标识无效")
			return
		}
		asOf := time.Now().UnixMilli()
		if raw := params.Get("as_of"); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed <= 0 || parsed > asOf {
				apiError(writer, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = parsed
		}
		if !newsHeatQuery.TryLock() {
			apiError(writer, 503, "news_heat_busy", "正在计算另一项新闻热度，请稍后再试")
			return
		}
		defer newsHeatQuery.Unlock()
		ctx, cancel := context.WithTimeout(request.Context(), 4*time.Second)
		defer cancel()
		ticker, err := store.AssetTicker(ctx, asset)
		if errors.Is(err, sql.ErrNoRows) {
			apiError(writer, 404, "asset_not_found", "资产不存在")
			return
		}
		if err == nil {
			result, err := store.NewsHeat(ctx, ticker, asOf)
			if err == nil {
				writeJSON(writer, 200, result)
				return
			}
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			apiError(writer, 503, "news_heat_timeout", "新闻热度查询超时，请稍后再试")
			return
		}
		apiError(writer, 500, "news_heat_read_failed", "读取新闻热度失败")
	})
	mux.HandleFunc("POST /api/v1/news-events/{id}/direction-review", func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.RawQuery != "" {
			apiError(writer, 400, "invalid_news_review", "只能对当前新闻版本进行核验")
			return
		}
		event, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
		if err != nil || event <= 0 {
			apiError(writer, 400, "invalid_news_event", "新闻事件标识无效")
			return
		}
		var payload struct {
			Revision  string `json:"revision_id"`
			Review    string `json:"review_id"`
			Direction string `json:"direction"`
			Note      string `json:"note"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF {
			apiError(writer, 400, "invalid_news_review", "核验格式无效")
			return
		}
		revision, err := strconv.ParseInt(payload.Revision, 10, 64)
		if err != nil || revision <= 0 {
			apiError(writer, 422, "invalid_news_review", "缺少当前新闻版本")
			return
		}
		var review int64
		if payload.Review != "" {
			review, err = strconv.ParseInt(payload.Review, 10, 64)
			if err != nil || review <= 0 {
				apiError(writer, 422, "invalid_news_review", "核验版本无效")
				return
			}
		}
		result, err := store.ReviewNewsDirection(request.Context(), event, revision, review, payload.Direction, payload.Note, time.Now().UnixMilli())
		switch {
		case errors.Is(err, storage.ErrNotFound):
			apiError(writer, 404, "news_event_not_found", "新闻事件不存在")
		case errors.Is(err, storage.ErrConflict):
			apiError(writer, 409, "news_review_conflict", "文章或核验已更新，请先查看最新版本")
		case errors.Is(err, storage.ErrInvalidNewsReview):
			apiError(writer, 422, "invalid_news_review", "请选择方向并填写核验依据（最多 480 字节）")
		case err != nil:
			apiError(writer, 500, "news_review_write_failed", "保存方向核验失败")
		default:
			writeJSON(writer, 201, map[string]any{"data": result})
		}
	})
	mux.HandleFunc("POST /api/v1/news-events/manual", func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			Category    string `json:"category"`
			Title       string `json:"title"`
			URL         string `json:"url"`
			PublishedAt int64  `json:"published_at"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF {
			apiError(writer, 400, "invalid_news_article", "手动录入格式无效")
			return
		}
		stamp := time.Now().UnixMilli()
		title := strings.Join(strings.Fields(payload.Title), " ")
		address, err := url.Parse(payload.URL)
		if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil || len(payload.URL) > 1500 || len(title) == 0 || len(title) > 512 || !news.ValidCategory(payload.Category) || payload.PublishedAt < 0 || payload.PublishedAt > stamp {
			apiError(writer, 422, "invalid_news_article", "请检查标题、HTTPS 链接、新闻分类和发布时间")
			return
		}
		canonical := news.CanonicalURL(address, payload.URL)
		if canonical == "" {
			apiError(writer, 422, "invalid_news_article", "链接无效")
			return
		}
		if err := store.SaveManualArticle(request.Context(), payload.Category, news.Article{ExternalID: canonical, Title: title, URL: canonical, PublishedAt: payload.PublishedAt}, stamp); err != nil {
			apiError(writer, 500, "news_write_failed", "保存手动新闻失败")
			return
		}
		writeJSON(writer, 201, map[string]bool{"saved": true})
	})
	mux.HandleFunc("GET /api/v1/news-alerts", func(writer http.ResponseWriter, request *http.Request) {
		rows, err := store.NewsAlerts(request.Context())
		if err != nil {
			apiError(writer, 500, "news_alerts_read_failed", "读取新闻提醒失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": rows})
	})
	mux.HandleFunc("GET /api/v1/anomaly-episodes/{id}/news", func(writer http.ResponseWriter, request *http.Request) {
		id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_episode", "异动标识无效")
			return
		}
		rows, err := store.NewsContext(request.Context(), id)
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "episode_not_found", "异动不存在")
			return
		}
		if err != nil {
			apiError(writer, 500, "news_context_failed", "读取关联新闻失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": rows})
	})
	mux.HandleFunc("GET /api/v1/news-events/{id}", func(writer http.ResponseWriter, request *http.Request) {
		id, asOf, ok := newsEventQuery(writer, request)
		if !ok {
			return
		}
		event, err := store.NewsEvent(request.Context(), id, asOf)
		if err != nil {
			writeNewsEventError(writer, err)
			return
		}
		writeJSON(writer, 200, map[string]any{"data": event, "as_of": asOf})
	})
	mux.HandleFunc("GET /api/v1/news-events/{id}/anomalies", func(writer http.ResponseWriter, request *http.Request) {
		id, asOf, ok := newsEventQuery(writer, request)
		if !ok {
			return
		}
		result, err := store.NewsAnomalies(request.Context(), id, asOf)
		if err != nil {
			writeNewsEventError(writer, err)
			return
		}
		writeJSON(writer, 200, result)
	})
	mux.HandleFunc("GET /api/v1/news-events", func(writer http.ResponseWriter, request *http.Request) {
		params := request.URL.Query()
		category := params.Get("category")
		if category != "" && !news.ValidCategory(category) {
			apiError(writer, 400, "invalid_news_category", "新闻分类无效")
			return
		}
		asOf := time.Now().UnixMilli()
		if value := params.Get("as_of"); value != "" {
			stamp, err := strconv.ParseInt(value, 10, 64)
			if err != nil || stamp <= 0 || stamp > asOf {
				apiError(writer, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
				return
			}
			asOf = stamp
		}
		filter := storage.NewsEventFilter{Category: category}
		if !readEventFilters(writer, params, &filter.AssetID, &filter.From, &filter.To) {
			return
		}
		var events []storage.NewsEvent
		var truncated bool
		var err error
		if filter.AssetID != 0 || filter.From != 0 || filter.To != 0 {
			events, truncated, err = store.FilterNewsEvents(request.Context(), filter, asOf, 40)
		} else {
			events, err = store.NewsEvents(request.Context(), category, asOf, 40)
		}
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "asset_not_found", "资产不存在")
			return
		}
		if err != nil {
			apiError(writer, 500, "news_read_failed", "读取新闻事件失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": events, "as_of": asOf, "truncated": truncated})
	})
	mux.HandleFunc("GET /api/v1/news-sources", func(writer http.ResponseWriter, request *http.Request) {
		sources, err := store.NewsAndCalendarSources(request.Context())
		if err != nil {
			apiError(writer, 500, "news_source_read_failed", "读取新闻源失败")
			return
		}
		for index := range sources {
			sources[index].Error = ""
		}
		writeJSON(writer, 200, map[string]any{"data": sources})
	})
}

func newsEventQuery(writer http.ResponseWriter, request *http.Request) (id, asOf int64, ok bool) {
	id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		apiError(writer, 400, "invalid_news_event", "新闻事件标识无效")
		return 0, 0, false
	}
	asOf = time.Now().UnixMilli()
	if value := request.URL.Query().Get("as_of"); value != "" {
		stamp, err := strconv.ParseInt(value, 10, 64)
		if err != nil || stamp <= 0 || stamp > asOf {
			apiError(writer, 400, "invalid_as_of", "as_of 必须是当前时刻以前的 UTC 毫秒")
			return 0, 0, false
		}
		asOf = stamp
	}
	return id, asOf, true
}

func writeNewsEventError(writer http.ResponseWriter, err error) {
	if errors.Is(err, storage.ErrNotFound) {
		apiError(writer, 404, "news_event_not_found", "该时点没有这条新闻")
		return
	}
	apiError(writer, 500, "news_read_failed", "读取新闻事件或关联异动失败")
}
