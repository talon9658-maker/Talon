package news

import (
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
		if _, err := parseBinanceAnnouncements([]byte(body), time.Now()); err == nil {
			t.Fatalf("invalid response accepted: %s", body)
		}
	}
}
