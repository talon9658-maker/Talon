package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
	"talon/internal/strategy"
)

func TestSavedStrategyVersionCanBePreviewedAndOnlyCurrentCanActivate(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mux := http.NewServeMux()
	registerStrategy(mux, store)
	request := func(path string, payload any, status int, target any) {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/strategies"+path, bytes.NewReader(body)))
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", path, response.Code, status, response.Body)
		}
		if target != nil {
			if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
				t.Fatal(err)
			}
		}
	}
	stamp := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(stamp)); err != nil {
		t.Fatal(err)
	}
	const hour = int64(time.Hour / time.Millisecond)
	if err := store.SaveBars(ctx, 1, hour, []market.Bar{{OpenAt: stamp - hour, AvailableAt: stamp, Closed: true,
		Open: "10", High: "11", Low: "10", Close: "10", BaseVolume: "10", QuoteVolume: "100"}}); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Tree{Schema: 1, Scope: "static", Clock: "close:1h", Mode: "observation", ConfirmWindows: 1, InstrumentIDs: []string{"1"},
		Root: strategy.Node{Indicator: "quote_volume", Market: "spot", Window: "1h", Unit: "USDT", Compare: "gte", Value: "90"}}
	var original, edited, active storage.StrategyRule
	request("", map[string]any{"name": "版本校验", "tree": tree}, 201, &original)
	base := "/" + original.ID
	tree.Root.Value = "110"
	edit := map[string]any{"definition": tree, "base_revision": original.Revision}
	request(base+"/versions", edit, 201, &edited)
	request(base+"/versions", edit, 409, nil)
	if edited.Version != 2 || edited.State != "draft" || original.Digest == edited.Digest {
		t.Fatalf("editing did not create a distinct draft: %+v", edited)
	}
	for _, sample := range []struct {
		rule  storage.StrategyRule
		truth strategy.Truth
	}{{original, strategy.True}, {edited, strategy.False}} {
		var preview struct {
			Data    []previewRow `json:"data"`
			Version int          `json:"version"`
			Digest  string       `json:"sha256"`
		}
		request(base+"/preview", map[string]any{"version": sample.rule.Version, "as_of": stamp}, 200, &preview)
		if len(preview.Data) != 1 || preview.Data[0].Evidence.Truth != sample.truth || preview.Digest != sample.rule.Digest || preview.Version != sample.rule.Version {
			t.Fatalf("incorrect saved version evaluated: %+v", preview)
		}
	}
	request(base+"/preview", map[string]any{"version": 999}, 404, nil)
	request(base+"/preview", map[string]any{"version": 1, "instrument_ids": []string{"1", "1"}}, 400, nil)
	start := map[string]any{"version": original.Version, "revision": edited.Revision, "mode": "strict", "confirmed": true}
	request(base+"/activate", start, 409, nil)
	start["version"], start["confirmed"] = edited.Version, false
	request(base+"/activate", start, 422, nil)
	start["confirmed"] = true
	request(base+"/activate", start, 200, &active)
	if active.State != "enabled" || active.Version != edited.Version || active.Digest != edited.Digest || active.Revision != edited.Revision+1 {
		t.Fatalf("wrong strategy activation: %+v", active)
	}
	request(base+"/activate", start, 409, nil)
	if signals, err := store.StrategySignals(ctx, time.Now().UnixMilli()); err != nil || len(signals) != 0 {
		t.Fatalf("version preview or activation evaluated or emitted a signal synchronously: %+v %v", signals, err)
	}
}
