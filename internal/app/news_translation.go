package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"talon/internal/news"
	"talon/internal/storage"
)

func registerNewsTranslation(mux *http.ServeMux, store *storage.Store) {
	key := strings.TrimSpace(os.Getenv("TALON_NEWS_API_KEY"))
	model := strings.TrimSpace(os.Getenv("TALON_NEWS_MODEL"))
	if model == "" {
		model = "agnes-3.0-flash"
	}
	base := strings.TrimSpace(os.Getenv("TALON_NEWS_BASE_URL"))
	if base == "" {
		base = "https://apihub.agnes-ai.com/v1"
	}
	endpoint, err := url.Parse(base)
	configured := key != "" && err == nil && endpoint.Scheme == "https" && endpoint.Host != "" && endpoint.User == nil && endpoint.RawQuery == "" && endpoint.Fragment == ""
	translator := news.NewTranslator(key, model, base)
	if err := translator.SetProxy(strings.TrimSpace(os.Getenv("TALON_NEWS_PROXY_URL"))); err != nil {
		configured = false
	}
	mux.HandleFunc("POST /api/v1/news-events/{id}/translation", func(writer http.ResponseWriter, request *http.Request) {
		if !configured {
			apiError(writer, 503, "translation_not_configured", "新闻翻译尚未配置服务端 API 密钥或模型地址")
			return
		}
		id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			apiError(writer, 400, "invalid_event", "新闻事件标识无效")
			return
		}
		var input struct {
			RevisionID string `json:"revision_id"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF || input.RevisionID == "" {
			apiError(writer, 400, "invalid_translation", "请选择需要翻译的原文版本")
			return
		}
		event, err := store.NewsEvent(request.Context(), id, time.Now().UnixMilli())
		if errors.Is(err, storage.ErrNotFound) {
			apiError(writer, 404, "news_not_found", "新闻事件不存在")
			return
		}
		if err != nil {
			apiError(writer, 500, "news_read_failed", "读取新闻失败")
			return
		}
		var article *storage.NewsArticle
		for i := range event.Articles {
			if event.Articles[i].RevisionID == input.RevisionID {
				article = &event.Articles[i]
				break
			}
		}
		if article == nil {
			apiError(writer, 404, "article_not_found", "原文版本不属于该事件")
			return
		}
		// Translation can outlive the default 15-second response write deadline.
		if err := http.NewResponseController(writer).SetWriteDeadline(time.Now().Add(70 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			apiError(writer, 503, "translation_unavailable", "暂时无法延长翻译请求时限")
			return
		}
		ctx, cancel := context.WithTimeout(request.Context(), 60*time.Second)
		defer cancel()
		result, err := translator.Translate(ctx, news.TranslationInput{RevisionID: article.RevisionID, Title: article.Title, URL: article.URL})
		if err != nil {
			apiError(writer, 502, "translation_failed", err.Error())
			return
		}
		writeJSON(writer, 200, result)
	})
}
