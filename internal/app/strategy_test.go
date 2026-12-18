package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"talon/internal/market"
	"talon/internal/storage"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestStrategyPreviewUsesAsOfBarsAndMissingCoverage(t *testing.T) {
	instance, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	ctx := context.Background()
	step := int64(time.Hour / time.Millisecond)
	end := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour).UnixMilli()
	ticker := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := instance.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{ticker}, time.Now()); err != nil {
		t.Fatal(err)
	}
	initial := market.Bar{OpenAt: end - step, AvailableAt: end + 100, Closed: true, Open: "10", High: "11", Low: "10", Close: "10", BaseVolume: "10", QuoteVolume: "100"}
	revised := initial
	revised.AvailableAt, revised.QuoteVolume = end+300, "120"
	if err := instance.store.SaveBars(ctx, 1, step, []market.Bar{initial, revised}); err != nil {
		t.Fatal(err)
	}
	filter := strategy.Node{Indicator: "quote_volume", Market: "spot", Window: "1h", Unit: "USDT", Compare: "gte", Value: "120"}
	tree := strategy.Tree{Schema: 1, Scope: "static", Clock: "close:1h", Mode: "observation", ConfirmWindows: 1, InstrumentIDs: []string{"1"}, Root: filter}
	stronger := filter
	stronger.Value = "115"
	tree.Escalation = &stronger
	cookie, token := openTestSession(t, instance)
	invoke := func(asOf int64, want strategy.Truth) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"tree": tree, "as_of": asOf})
		client := http.Client{Timeout: 2 * time.Second}
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+instance.Addr()+"/api/v1/strategies/preview", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set(csrfHeader, token)
		request.AddCookie(cookie)
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var result struct {
			Data []previewRow `json:"data"`
		}
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil || response.StatusCode != 200 || len(result.Data) != 1 || result.Data[0].Evidence.Truth != want {
			t.Fatalf("preview HTTP %d at %d: %+v, %v", response.StatusCode, asOf, result, err)
		}
		if tree.Root.Op == "" && (result.Data[0].Escalation == nil || result.Data[0].Escalation.Truth != want) {
			t.Fatalf("upgrade preview did not use visible price evidence: %+v", result.Data[0])
		}
	}
	invoke(end+10, strategy.Unknown)
	invoke(end+200, strategy.False)
	invoke(end+400, strategy.True)
	tree.Root = strategy.Node{Op: "AND", Children: []strategy.Node{filter, {Indicator: "confirmed_negative_news", Market: "asset", Window: "24h", Unit: "count", Compare: "eq", Value: "0"}}}
	invoke(end+400, strategy.Unknown)
}

func TestStrategyScheduledEscalationExposedByAlertAPI(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const step = int64(60000)
	start := time.Now().Add(-time.Hour).Truncate(time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(start)); err != nil {
		t.Fatal(err)
	}
	root := strategy.Node{Indicator: "quote_volume", Market: "spot", Window: "1m", Unit: "USDT", Compare: "gte", Value: "100"}
	stronger := root
	stronger.Value = "200"
	tree := strategy.Tree{Schema: 1, Scope: "spot", Clock: "close:1m", Mode: "strict", ConfirmWindows: 1, Root: root, Escalation: &stronger}
	rule, err := store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "volume", Tree: &tree}, start)
	if err != nil {
		t.Fatal(err)
	}
	rule, err = store.ChangeStrategy(ctx, 1, storage.RuleChange{Revision: rule.Revision, State: "enabled"}, start)
	if err != nil {
		t.Fatal(err)
	}
	for index, volume := range []string{"150", "250"} {
		openAt := start + int64(index)*step
		cutoff := openAt + step
		bar := market.Bar{OpenAt: openAt, AvailableAt: cutoff, Closed: true, Open: "10", High: "11", Low: "10", Close: "10", BaseVolume: "10", QuoteVolume: volume}
		if err := store.SaveBars(ctx, 1, step, []market.Bar{bar}); err != nil {
			t.Fatal(err)
		}
		if err := evaluateStrategyWindow(ctx, store, rule, cutoff, cutoff+20000, step); err != nil {
			t.Fatal(err)
		}
		if err := store.DeliverStrategyAlerts(ctx, cutoff+21000); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	registerStrategy(mux, store)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/alerts/1", nil))
	var result struct {
		Data   storage.StrategyAlert  `json:"data"`
		Signal storage.StrategySignal `json:"signal"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != 200 || result.Data.Severity != "P1" || result.Data.UpgradedAt == nil || result.Signal.Severity != "P1" || result.Signal.Escalation == nil || result.Signal.Escalation.CutoffAt != start+2*step {
		t.Fatalf("scheduled escalation API: %d %+v %v", response.Code, result, err)
	}
}
