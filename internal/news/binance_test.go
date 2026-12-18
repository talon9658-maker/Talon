package news

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBinanceAnnouncementsFetchAndDeduplicate(t *testing.T) {
	const payload = `{"code":"000000","success":true,"data":{"catalogs":[
		{"catalogId":48,"articles":[{"code":"0123456789abcdef0123456789abcdef","title":"Binance  lists BTCUSDT","releaseDate":1700000000000}]},
		{"catalogId":49,"articles":[{"code":"0123456789abcdef0123456789abcdef","title":"Binance lists BTCUSDT","releaseDate":1700000000000}]},
		{"catalogId":161,"articles":[{"code":"abcdef0123456789abcdef0123456789","title":"Binance delists ETHUSDT"}]},
		{"catalogId":157,"articles":[]},{"catalogId":51,"articles":[]}
	]}}`
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/json" {
			t.Error("missing JSON accept header")
		}
		if r.Header.Get("If-None-Match") == "announcement-v1" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", "announcement-v1")
		_, _ = w.Write([]byte(payload))
	}))
	defer server.Close()
	source := Source{Key: "binance", URL: server.URL}
	result, err := Fetch(t.Context(), server.Client().Transport, source)
	if err != nil || len(result.Articles) != 2 || result.ETag != "announcement-v1" {
		t.Fatalf("unexpected announcement result: %+v %v", result, err)
	}
	first := result.Articles[0]
	if first.ExternalID != "0123456789abcdef0123456789abcdef" || first.Title != "Binance lists BTCUSDT" || first.PublishedAt != 1700000000000 || first.URL != "https://www.binance.com/en/support/announcement/detail/"+first.ExternalID || result.Articles[1].PublishedAt != 0 {
		t.Fatalf("unexpected announcement metadata: %+v", result.Articles)
	}
	source.ETag = result.ETag
	result, err = Fetch(t.Context(), server.Client().Transport, source)
	if err != nil || len(result.Articles) != 0 || result.ETag != source.ETag {
		t.Fatalf("conditional fetch: %+v %v", result, err)
	}
	for _, body := range []string{`{"code":"000000","success":false}`, `{"code":"000000","success":true,"data":{"catalogs":[]}}`, `<html>unavailable</html>`} {
		catalogs := binanceCatalogs()
		var articles []Article
		if _, err := parseBinancePage([]byte(body), 1, time.Now(), 0, catalogs, make(map[string]Article), &articles); err == nil {
			t.Fatalf("invalid response accepted: %s", body)
		}
	}
}

func TestBinanceAnnouncementsRecoverAcrossPages(t *testing.T) {
	now := time.Now()
	watermark := now.Add(-3 * time.Hour).UnixMilli()
	for _, scenario := range []string{"complete", "rate_limited", "repeated_page"} {
		t.Run(scenario, func(t *testing.T) {
			pages := make(chan string, 8)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page := r.URL.Query().Get("pageNo")
				pages <- page
				if r.Header.Get("If-None-Match") != "" {
					t.Error("used a first-page validator for recovery")
				}
				if page == "2" && scenario == "rate_limited" {
					w.Header().Set("Retry-After", "900")
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				w.Header().Set("ETag", "page-"+page)
				entry := func(id int, stamp int64) map[string]any {
					return map[string]any{"code": fmt.Sprintf("%032x", id), "title": fmt.Sprintf("Announcement %d", id), "releaseDate": stamp}
				}
				var entries []map[string]any
				var catalogs []map[string]any
				switch page {
				case "1":
					for i := 0; i < binancePageSize; i++ {
						entries = append(entries, entry(i+1, watermark+2*int64(time.Hour/time.Millisecond)-int64(i)))
					}
					for _, id := range []int{49, 161, 157, 51} {
						catalogs = append(catalogs, map[string]any{"catalogId": id, "total": 0, "articles": []any{}})
					}
				case "2":
					for i := 0; i < binancePageSize; i++ {
						if scenario == "repeated_page" {
							entries = append(entries, entry(i+1, watermark+2*int64(time.Hour/time.Millisecond)-int64(i)))
						} else {
							entries = append(entries, entry(21+i, watermark+int64(time.Hour/time.Millisecond)-int64(i)))
						}
					}
				case "3":
					entries = []map[string]any{entry(41, watermark+100), entry(42, watermark-100)}
				default:
					t.Errorf("unexpected page %q", page)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				catalogs = append(catalogs, map[string]any{"catalogId": 48, "total": 42, "articles": entries})
				_ = json.NewEncoder(w).Encode(map[string]any{"code": "000000", "success": true, "data": map[string]any{"catalogs": catalogs}})
			}))
			defer server.Close()
			source := Source{Key: "binance", URL: server.URL, Status: "ready", SuccessAt: watermark, ETag: "old-page-1"}
			result, err := Fetch(t.Context(), server.Client().Transport, source)
			if scenario != "complete" {
				if err == nil || len(result.Articles) != 0 || result.SuccessAt != 0 || len(pages) != 2 {
					t.Fatalf("failed scan reported success: result=%+v pages=%d err=%v", result, len(pages), err)
				}
				if scenario == "rate_limited" && result.RetryAt.Before(now.Add(14*time.Minute)) {
					t.Fatal("recovery did not preserve the later page's Retry-After")
				}
				return
			}
			if err != nil || len(result.Articles) != 42 || result.ETag != "page-1" || result.SuccessAt <= watermark || len(pages) != 3 {
				t.Fatalf("recovery did not reach the watermark: articles=%d pages=%d err=%v", len(result.Articles), len(pages), err)
			}
			if result.Articles[40].ExternalID != fmt.Sprintf("%032x", 41) {
				t.Fatal("missed the article first visible on page 3")
			}
		})
	}
}
