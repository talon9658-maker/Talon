package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"talon/internal/market"
	"talon/internal/storage"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestExternalChannelConfigurationIsNeverExposedInStatus(t *testing.T) {
	t.Setenv("TALON_ALERT_WEBHOOK", "https://example.com/opaque-secret-path")
	t.Setenv("TALON_FEISHU_WEBHOOK", "")
	channels, err := notificationChannels(true)
	if err != nil || len(channels) != 1 {
		t.Fatalf("configured channel: %v", err)
	}
	mux := http.NewServeMux()
	registerNotifications(mux, nil, channels)
	response := httptest.NewRecorder()
	request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/notification-channels", nil)
	if err != nil {
		t.Fatal(err)
	}
	mux.ServeHTTP(response, request)
	if strings.Contains(response.Body.String(), "opaque-secret") || strings.Contains(response.Body.String(), "example.com") || !strings.Contains(response.Body.String(), `"webhook":true`) {
		t.Fatalf("channel status: %s", response.Body.String())
	}
	if channels, err := notificationChannels(false); err != nil || len(channels) != 0 {
		t.Fatalf("offline config: %+v %v", channels, err)
	}
}

func TestReviewAPIHasIndependentFeedback(t *testing.T) {
	server, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	now := time.Now().Truncate(time.Minute)
	ctx := context.Background()
	stamp := now.UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := server.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[0].Tree
	rule, err := server.store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "Smoke", Tree: &tree}, stamp)
	if err != nil {
		t.Fatal(err)
	}
	if rule.ID != "1" {
		t.Fatalf("unexpected rule %s", rule.ID)
	}
	rule, err = server.store.ChangeStrategy(ctx, 1, storage.RuleChange{Revision: rule.Revision, State: "observation"}, stamp)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.store.RecordStrategyEvaluation(ctx, rule, "1", stamp, stamp, 60000, strategy.Evidence{Truth: strategy.True, Node: "immutable"}, nil); err != nil {
		t.Fatal(err)
	}
	client := http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	base := "http://" + server.Addr() + "/api/v1"
	request, _ := http.NewRequest(http.MethodPut, base+"/strategy-signals/1/feedback", strings.NewReader(`{"verdict":"false_positive","note":"test"}`))
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("feedback response %d", response.StatusCode)
	}
	response, err = client.Get(base + "/strategy-review")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var review struct {
		Data []storage.StrategyReview `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&review); err != nil || len(review.Data) != 7 || review.Data[0].FalsePositive != 1 {
		t.Fatalf("review: %+v %v", review, err)
	}
	rows, err := server.store.StrategySignals(ctx, time.Now().UnixMilli())
	if err != nil || len(rows) != 1 || rows[0].Evidence.Node != "immutable" {
		t.Fatalf("feedback altered frozen evidence: %+v %v", rows, err)
	}
}
