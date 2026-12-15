package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"talon/internal/storage"
)

func TestNewsHeatRankingEndpointIsCurrentOnly(t *testing.T) {
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mux := http.NewServeMux()
	registerNews(mux, store)
	read := func(query string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/news-heat/ranking"+query, nil))
		return response
	}
	if response := read("?as_of=1"); response.Code != http.StatusBadRequest {
		t.Fatalf("historical watch rank should be rejected: %d %s", response.Code, response.Body)
	}
	response := read("")
	var rank storage.NewsHeatRanking
	if err := json.NewDecoder(response.Body).Decode(&rank); err != nil || response.Code != http.StatusOK || rank.Status != "no_watch" || rank.Data == nil || len(rank.Data) != 0 || rank.AsOf <= 0 {
		t.Fatalf("empty rank response: %d %+v %v", response.Code, rank, err)
	}
}
