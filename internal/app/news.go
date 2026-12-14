package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"talon/internal/news"
	"talon/internal/storage"
	"time"
)

func registerNews(mux *http.ServeMux, store *storage.Store) {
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
		events, err := store.NewsEvents(request.Context(), category, asOf, 40)
		if err != nil {
			apiError(writer, 500, "news_read_failed", "读取新闻事件失败")
			return
		}
		writeJSON(writer, 200, map[string]any{"data": events, "as_of": asOf})
	})
	mux.HandleFunc("GET /api/v1/news-sources", func(writer http.ResponseWriter, request *http.Request) {
		sources, err := store.NewsSources(request.Context())
		if err != nil {
			apiError(writer, 500, "news_source_read_failed", "读取新闻源失败")
			return
		}
		calendar, err := store.NewsSource(request.Context(), news.Source{Key: "fomc_calendar", Name: "美联储会议日历", Category: "macro", URL: news.FOMCURL})
		if err != nil {
			apiError(writer, 500, "news_source_read_failed", "读取日历来源失败")
			return
		}
		sources = append(sources, calendar)
		writeJSON(writer, 200, map[string]any{"data": sources})
	})
}
