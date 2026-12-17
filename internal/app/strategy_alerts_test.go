package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/notify"
	"talon/internal/storage"
	"talon/internal/strategy"
)

func TestStrategyAlertActionsKeepConditionAndDeliveryIndependent(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := storage.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().Truncate(time.Minute).Add(-2 * time.Minute)
	stamp := now.UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	targets := []storage.ExternalTarget{{Channel: "webhook", Profile: "test-profile"}}
	store.ConfigureExternalTargets(targets)
	for index := range 2 {
		tree := strategy.Templates()[0].Tree
		rule, err := store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: fmt.Sprintf("规则 %d", index), Tree: &tree}, stamp)
		if err != nil {
			t.Fatal(err)
		}
		rule, err = store.ChangeStrategy(ctx, int64(index+1), storage.RuleChange{Revision: rule.Revision, State: "enabled"}, stamp)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.RecordStrategyEvaluation(ctx, rule, "1", stamp, stamp+20000, 60000, strategy.Evidence{Truth: strategy.True, Node: "冻结证据"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.DeliverStrategyAlerts(ctx, stamp+21000); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerStrategy(mux, store)
	type alert struct {
		ID             string `json:"id"`
		SignalID       string `json:"signal_id"`
		Revision       int    `json:"revision"`
		ConditionState string `json:"condition_state"`
		AcknowledgedAt *int64 `json:"acknowledged_at"`
		IgnoredAt      *int64 `json:"ignored_at"`
		ResolvedAt     *int64 `json:"resolved_at"`
		MutedUntil     *int64 `json:"muted_until"`
	}
	request := func(method, endpoint, body string, expected int, response any) {
		t.Helper()
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(method, "/api/v1/"+endpoint, strings.NewReader(body)))
		if recorder.Code != expected {
			t.Fatalf("%s %s returned %d, want %d: %s", method, endpoint, recorder.Code, expected, recorder.Body)
		}
		if response != nil {
			if err := json.Unmarshal(recorder.Body.Bytes(), response); err != nil {
				t.Fatal(err)
			}
		}
	}
	var page struct {
		Data []alert `json:"data"`
		Next string  `json:"next_cursor"`
	}
	request(http.MethodGet, "alerts?limit=1", "", 200, &page)
	if len(page.Data) != 1 || page.Data[0].ID != "2" || page.Next != "2" {
		t.Fatalf("first alert page: %+v", page)
	}
	request(http.MethodGet, "alerts?limit=1&cursor="+page.Next, "", 200, &page)
	if len(page.Data) != 1 || page.Data[0].SignalID != "1" || page.Data[0].Revision != 0 || page.Data[0].ConditionState != "active" || page.Next != "" {
		t.Fatalf("second alert page: %+v", page)
	}
	var detail struct {
		Data   alert `json:"data"`
		Signal struct {
			ID       string            `json:"id"`
			Evidence strategy.Evidence `json:"evidence"`
		} `json:"signal"`
	}
	request(http.MethodGet, "alerts/1", "", 200, &detail)
	if detail.Data.ID != "1" || detail.Data.SignalID != "1" || detail.Signal.ID != "1" || detail.Signal.Evidence.Node != "冻结证据" {
		t.Fatalf("alert detail must include its frozen signal evidence: %+v", detail)
	}
	request(http.MethodGet, "alerts/bad", "", 400, nil)
	request(http.MethodGet, "alerts/999", "", 404, nil)
	const endpoint = "alerts/1/actions"
	request(http.MethodPost, endpoint, `{"action":"mute","revision":0,"until":1}`, 422, nil)
	request(http.MethodPost, endpoint, `{"action":"resolve"}`, 422, nil)
	request(http.MethodPut, "strategy-alerts/1/ack", "", 200, nil)
	request(http.MethodPost, endpoint, `{"action":"ignore","revision":0}`, 409, nil)
	var change struct{ Data alert }
	request(http.MethodPost, endpoint, `{"action":"ignore","revision":1}`, 200, &change)
	if change.Data.Revision != 2 || change.Data.IgnoredAt == nil || change.Data.AcknowledgedAt == nil || change.Data.ConditionState != "active" {
		t.Fatalf("ignore altered condition or confirmation: %+v", change)
	}
	request(http.MethodPost, endpoint, `{"action":"resolve","revision":2}`, 200, &change)
	if change.Data.Revision != 3 || change.Data.ResolvedAt == nil || change.Data.ConditionState != "active" {
		t.Fatalf("resolution altered trigger state: %+v", change)
	}
	request(http.MethodPost, endpoint, `{"action":"resolve","revision":3}`, 200, &change)
	if change.Data.Revision != 3 {
		t.Fatalf("duplicate resolution bumped revision: %+v", change)
	}
	until := time.Now().Add(10 * time.Minute).UnixMilli()
	request(http.MethodPost, endpoint, fmt.Sprintf(`{"action":"mute","revision":3,"until":%d}`, until), 200, &change)
	if change.Data.Revision != 4 || change.Data.MutedUntil == nil || *change.Data.MutedUntil != until {
		t.Fatalf("mute result: %+v", change)
	}
	var history struct {
		Data []struct {
			ID       string `json:"id"`
			Action   string `json:"action"`
			Revision int    `json:"revision"`
			Until    *int64 `json:"until"`
		} `json:"data"`
		Next string `json:"next_cursor"`
	}
	request(http.MethodGet, endpoint+"?limit=2", "", 200, &history)
	if len(history.Data) != 2 || history.Data[0].Action != "mute" || history.Data[0].Until == nil || *history.Data[0].Until != until || history.Data[1].Action != "resolve" || history.Next == "" {
		t.Fatalf("alert action page was not ordered or paged correctly: %+v", history)
	}
	request(http.MethodGet, endpoint+"?limit=2&cursor="+history.Next, "", 200, &history)
	if len(history.Data) != 2 || history.Data[0].Action != "ignore" || history.Data[1].Action != "ack" || history.Next != "" {
		t.Fatalf("second action page is incorrect: %+v", history)
	}
	request(http.MethodGet, endpoint+"?limit=101", "", 400, nil)
	request(http.MethodGet, endpoint+"?cursor=bad", "", 400, nil)
	request(http.MethodGet, "alerts/999/actions", "", 404, nil)
	status, err := store.ExternalStatuses(ctx, 1)
	if err != nil || len(status) != 1 || status[0].Status != "muted" || status[0].Attempts != 0 {
		t.Fatalf("queued delivery was not muted: %+v %v", status, err)
	}
	status, err = store.ExternalStatuses(ctx, 2)
	if err != nil || len(status) != 1 || status[0].Status != "pending" {
		t.Fatalf("unrelated delivery was changed: %+v %v", status, err)
	}
	job, err := store.ClaimExternal(ctx, time.Now().UnixMilli(), targets)
	if err != nil || job.SignalID != 2 {
		t.Fatalf("muted delivery was reclaimed or unrelated delivery was lost: %+v %v", job, err)
	}
	request(http.MethodPost, "alerts/2/actions", fmt.Sprintf(`{"action":"mute","revision":0,"until":%d}`, until), 200, nil)
	status, err = store.ExternalStatuses(ctx, 2)
	if err != nil || len(status) != 1 || status[0].Status != "sending" || status[0].Attempts != 1 {
		t.Fatalf("mute rewrote an in-flight delivery: %+v %v", status, err)
	}
	if err := store.FinishExternal(ctx, job, notify.Result{Status: "retry"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	status, err = store.ExternalStatuses(ctx, 2)
	if err != nil || len(status) != 1 || status[0].Status != "muted" || status[0].Attempts != 1 {
		t.Fatalf("in-flight retry bypassed mute: %+v %v", status, err)
	}
	request(http.MethodPost, "alerts/999/actions", `{"action":"ack","revision":0}`, 404, nil)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.OpenCurrent(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	mux = http.NewServeMux()
	registerStrategy(mux, store)
	request(http.MethodGet, "alerts?cursor=2", "", 200, &page)
	if len(page.Data) != 1 || page.Data[0].Revision != 4 || page.Data[0].ResolvedAt == nil || page.Data[0].IgnoredAt == nil {
		t.Fatalf("restart lost alert actions: %+v", page)
	}
	request(http.MethodGet, "alerts/1/actions?limit=10", "", 200, &history)
	if len(history.Data) != 4 || history.Data[0].Action != "mute" || history.Data[3].Action != "ack" {
		t.Fatalf("restart lost immutable action history: %+v", history)
	}
}
