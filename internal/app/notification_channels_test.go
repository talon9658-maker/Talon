package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/notify"
	"talon/internal/storage"
	"talon/internal/strategy"
)

func TestNotificationChannelSettingsPersistWithoutResumingSuppressedDelivery(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := storage.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	channel, err := notify.NewChannel("webhook", "https://example.com/private-endpoint")
	if err != nil {
		t.Fatal(err)
	}
	channels := []notify.Channel{channel}
	targets := externalTargets(channels)
	store.ConfigureExternalTargets(targets)
	base := time.Now().Truncate(time.Minute).Add(-3 * time.Minute)
	stamp := base.UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, base); err != nil {
		t.Fatal(err)
	}
	createSignal := func() {
		t.Helper()
		tree := strategy.Templates()[0].Tree
		rule, err := store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "通知策略", Tree: &tree}, stamp)
		if err != nil {
			t.Fatal(err)
		}
		id, err := strconv.ParseInt(rule.ID, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		rule, err = store.ChangeStrategy(ctx, id, storage.RuleChange{Revision: rule.Revision, State: "enabled"}, stamp)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.RecordStrategyEvaluation(ctx, rule, "1", stamp, stamp+20000, 60000, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
			t.Fatal(err)
		}
	}
	createSignal()
	createSignal()
	sending, err := store.ClaimExternal(ctx, time.Now().UnixMilli(), targets)
	if err != nil || sending.SignalID != 1 {
		t.Fatalf("expected first job in flight: %+v, %v", sending, err)
	}
	mux := http.NewServeMux()
	registerNotifications(mux, store, channels)
	call := func(method, path, body string, status int, result any) {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
		if response.Code != status || strings.Contains(response.Body.String(), "private-endpoint") || strings.Contains(response.Body.String(), channel.Key) {
			t.Fatalf("%s returned %d, want %d: %s", path, response.Code, status, response.Body)
		}
		if result != nil {
			if err := json.Unmarshal(response.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	const pathWebhook = "/api/v1/channels/webhook"
	call(http.MethodPut, "/api/v1/channels/feishu", `{"enabled":true,"revision":0}`, 422, nil)
	call(http.MethodPut, pathWebhook, `{"enabled":false,"revision":0,"url":"https://example.com/"}`, 400, nil)
	call(http.MethodPut, pathWebhook, `{"enabled":false,"revision":0}`, 200, nil)
	call(http.MethodPut, pathWebhook, `{"enabled":true,"revision":0}`, 409, nil)
	createSignal()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.OpenCurrent(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	store.ConfigureExternalTargets(targets)
	mux = http.NewServeMux()
	registerNotifications(mux, store, channels)
	var listed struct {
		Data   map[string]bool                             `json:"data"`
		States map[string]storage.NotificationChannelState `json:"states"`
	}
	call(http.MethodGet, "/api/v1/notification-channels", "", 200, &listed)
	if listed.Data["webhook"] || !listed.Data["station"] || listed.States["webhook"].Revision != 1 {
		t.Fatalf("disabled channel state was lost: %+v", listed)
	}
	call(http.MethodPut, pathWebhook, `{"enabled":true,"revision":1}`, 200, nil)
	if err := store.FinishExternal(ctx, sending, notify.Result{Status: "retry"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2, 3} {
		rows, err := store.ExternalStatuses(ctx, id)
		if err != nil || len(rows) != 1 || rows[0].Status != "muted" || rows[0].Reason != "channel_disabled" {
			t.Fatalf("re-enable resurrected signal %d: %+v, %v", id, rows, err)
		}
	}
	createSignal()
	job, err := store.ClaimExternal(ctx, time.Now().UnixMilli(), targets)
	if err != nil || job.SignalID != 4 {
		t.Fatalf("new signal did not use re-enabled channel: %+v, %v", job, err)
	}
}
