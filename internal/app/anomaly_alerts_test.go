package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestAnomalyAlertsHTTPGroupsTriggersAndSeparatesRecoveryFromAck(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := storage.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	base := time.Now().Truncate(time.Minute).Add(-time.Hour)
	const minute int64 = 60000
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, []market.Listing{listing}, base); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	registerAnomalyAlerts(mux, store)
	registerDerivatives(mux, store)
	call := func(method, route string, expected int, output any) {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(method, route, nil))
		if response.Code != expected {
			t.Fatalf("%s %s returned %d: %s", method, route, response.Code, response.Body)
		}
		if output != nil {
			if err := json.Unmarshal(response.Body.Bytes(), output); err != nil {
				t.Fatal(err)
			}
		}
	}
	const route = "/api/v1/anomaly-alerts"
	var view struct {
		Data []storage.AnomalyStationAlert `json:"data"`
		Next string                        `json:"next_cursor"`
	}
	observe := func(id, offset int64, value float64) {
		t.Helper()
		stamp := base.UnixMilli() + offset*minute
		if err := store.ApplyAnomalies(ctx, id, []market.AnomalyCandidate{{Kind: "price_up", ObservedAt: stamp, AvailableAt: stamp + 1,
			Value: value, Threshold: .03, Active: value >= .03, Recovered: value <= .015}}); err != nil {
			t.Fatal(err)
		}
	}
	observe(1, 0, .04)
	observe(1, 0, .04)
	call(http.MethodGet, route, 200, &view)
	if len(view.Data) != 0 {
		t.Fatalf("unconfirmed or duplicate input raised an alert: %+v", view)
	}
	observe(1, 1, .04)
	observe(2, 1, .04)
	observe(2, 2, .05)
	observe(1, 2, .07)
	observe(1, 3, .09)
	observe(1, 3, .09)
	call(http.MethodGet, route+"?limit=1", 200, &view)
	if len(view.Data) != 1 || view.Data[0].Severity != "P1" || view.Data[0].Value != .07 || view.Next == "" || view.Data[0].Market != market.Spot {
		t.Fatalf("expected exactly one escalation on first stronger sample: %+v", view)
	}
	upgrade := view.Data[0]
	call(http.MethodGet, route+"?limit=1&cursor="+view.Next, 200, &view)
	if len(view.Data) != 1 || view.Data[0].Severity != "P2" || view.Data[0].EpisodeID != upgrade.EpisodeID || view.Next != "" {
		t.Fatalf("cross-market triggers were not grouped: %+v", view)
	}
	ack := route + "/" + upgrade.ID + "/ack"
	var first, retry struct {
		At int64 `json:"acknowledged_at"`
	}
	call(http.MethodPut, ack, 200, &first)
	call(http.MethodPut, ack, 200, &retry)
	if first.At == 0 || first.At != retry.At {
		t.Fatalf("ack was not idempotent: %+v %+v", first, retry)
	}
	call(http.MethodGet, route, 200, &view)
	if len(view.Data) != 2 || view.Data[0].Condition != "active" || view.Data[0].AcknowledgedAt == nil || view.Data[1].AcknowledgedAt != nil {
		t.Fatalf("acknowledgement changed condition or another alert: %+v", view)
	}
	observe(1, 4, .01)
	call(http.MethodGet, route, 200, &view)
	if len(view.Data) != 2 || view.Data[0].Condition != "active" {
		t.Fatalf("one market recovery closed an episode with another active trigger: %+v", view)
	}
	observe(2, 4, .01)
	observe(1, 5, .04)
	observe(1, 6, .04)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.OpenCurrent(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	mux = http.NewServeMux()
	registerAnomalyAlerts(mux, store)
	registerDerivatives(mux, store)
	call(http.MethodGet, route, 200, &view)
	if len(view.Data) != 2 || view.Data[0].Condition != "recovered" || view.Data[0].AcknowledgedAt == nil || *view.Data[0].AcknowledgedAt != first.At {
		t.Fatalf("restart lost recovery/ack evidence, or cooldown sent another reminder: %+v", view)
	}
	var detail struct{ Data storage.Episode }
	call(http.MethodGet, "/api/v1/anomaly-episodes/"+upgrade.EpisodeID, 200, &detail)
	if detail.Data.ID != upgrade.EpisodeID || len(detail.Data.Members) != 4 || detail.Data.Members[0].ID != upgrade.TriggerEventID || detail.Data.Members[2].Phase != "recovered" || detail.Data.Members[3].Phase != "recovered" {
		t.Fatalf("alert does not resolve to original evidence: %+v", detail)
	}
	var historical struct{ Data storage.Episode }
	historicalAsOf := base.Add(2*time.Minute + 10*time.Millisecond).UnixMilli()
	call(http.MethodGet, "/api/v1/anomaly-episodes/"+upgrade.EpisodeID+"?as_of="+strconv.FormatInt(historicalAsOf, 10), 200, &historical)
	for _, member := range historical.Data.Members {
		if member.Phase == "recovered" {
			t.Fatalf("direct anomaly detail leaked a later recovery: %+v", historical)
		}
	}
	call(http.MethodGet, "/api/v1/anomaly-episodes/999", 404, nil)
	call(http.MethodGet, "/api/v1/anomaly-episodes/"+upgrade.EpisodeID+"?as_of=invalid", 400, nil)
	call(http.MethodPut, route+"/999/ack", 404, nil)
	call(http.MethodPut, route+"/bad/ack", 400, nil)
}
