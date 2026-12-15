package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestSectorTagsEndpointRevisionAndMissingAsset(t *testing.T) {
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	listing := market.Listing{AssetKey: "binance:ETH", Ticker: "ETH", Symbol: "ETHUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(t.Context(), "binance", market.Spot, []market.Listing{listing}, time.Now()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerMarketBreadth(mux, store, market.NewQuotes())
	send := func(method, asset, body string, expected int) storage.SectorTags {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(method, "/api/v1/sector-tags/"+asset, strings.NewReader(body)))
		if response.Code != expected {
			t.Fatalf("%s %s: got %d want %d: %s", method, asset, response.Code, expected, response.Body)
		}
		var result storage.SectorTags
		if expected == http.StatusOK {
			if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	send(http.MethodGet, "999", "", 404)
	if initial := send(http.MethodGet, "1", "", 200); initial.Revision != 0 || initial.Tags == nil || len(initial.Tags) != 0 {
		t.Fatalf("new asset should be unclassified: %+v", initial)
	}
	send(http.MethodPut, "1", `{"revision":0,"tags":null}`, 400)
	send(http.MethodPut, "1", `{"revision":0,"tags":[],"valid_from_at":1}`, 400)
	if result := send(http.MethodPut, "1", `{"revision":0,"tags":[" DeFi ","金融"]}`, 200); result.Revision != 1 || len(result.Tags) != 2 || result.Tags[0] != "defi" {
		t.Fatalf("canonical edited tags: %+v", result)
	}
	send(http.MethodPut, "1", `{"revision":0,"tags":[]}`, 409)
	if same := send(http.MethodPut, "1", `{"revision":1,"tags":["金融","defi"]}`, 200); same.Revision != 1 {
		t.Fatalf("identical update should not add a revision: %+v", same)
	}
}
