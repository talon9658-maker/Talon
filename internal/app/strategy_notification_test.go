package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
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
	store, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mux := http.NewServeMux()
	registerNotifications(mux, store, channels)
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
	now := time.Now().Truncate(time.Minute).Add(-2 * time.Minute)
	ctx := context.Background()
	stamp := now.UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := server.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[0].Tree
	tree.SampleGroup = "opportunity"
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
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	base := "http://" + server.Addr() + "/api/v1"
	cookie, token := openTestSession(t, server)
	response, err := client.Get(base + "/strategy-signals/1/feedback")
	if err != nil {
		t.Fatal(err)
	}
	var feedback storage.SignalFeedback
	if err := json.NewDecoder(response.Body).Decode(&feedback); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || feedback.Verdict != "unreviewed" || feedback.Note != "" || feedback.UpdatedAt != 0 {
		t.Fatalf("initial feedback: status %d, %+v", response.StatusCode, feedback)
	}
	for _, check := range []struct {
		path   string
		status int
	}{{"/strategy-signals/invalid/feedback", http.StatusBadRequest}, {"/strategy-signals/999/feedback", http.StatusNotFound}} {
		response, err := client.Get(base + check.path)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != check.status {
			t.Fatalf("GET %s returned %d, want %d", check.path, response.StatusCode, check.status)
		}
	}
	request, _ := http.NewRequest(http.MethodPut, base+"/strategy-signals/1/feedback", strings.NewReader(`{"verdict":"false_positive","note":"test"}`))
	request.AddCookie(cookie)
	request.Header.Set(csrfHeader, token)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("feedback response %d", response.StatusCode)
	}
	response, err = client.Get(base + "/strategy-signals/1/feedback")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(response.Body).Decode(&feedback); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || feedback.Verdict != "false_positive" || feedback.Note != "test" || feedback.UpdatedAt == 0 {
		t.Fatalf("saved feedback: status %d, %+v", response.StatusCode, feedback)
	}
	response, err = client.Get(base + "/strategy-review")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var review struct {
		Data []storage.StrategyReview `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&review); err != nil || len(review.Data) != 7 || review.Data[0].FalsePositive != 1 || review.Data[0].SampleGroup != "opportunity" {
		t.Fatalf("review: %+v %v", review, err)
	}
	for _, feedback := range []storage.SignalFeedback{
		{Verdict: "false_positive", Note: "first", UpdatedAt: stamp + 3000},
		{Verdict: "useful", Note: "revised", UpdatedAt: stamp + 5000},
	} {
		if err := server.store.SaveStrategyFeedback(ctx, 1, feedback); err != nil {
			t.Fatal(err)
		}
	}
	for _, check := range []struct {
		group             string
		status, wantCount int
	}{{"opportunity", 200, 7}, {"risk", 200, 0}, {"arbitrary", 400, 0}} {
		res, err := client.Get(base + "/strategy-review?sample_group=" + check.group)
		if err != nil {
			t.Fatal(err)
		}
		var filtered struct{ Data []storage.StrategyReview }
		err = json.NewDecoder(res.Body).Decode(&filtered)
		res.Body.Close()
		if err != nil || res.StatusCode != check.status || len(filtered.Data) != check.wantCount {
			t.Fatalf("review for %s: status %d, %+v, %v", check.group, res.StatusCode, filtered, err)
		}
	}
	for _, check := range []struct {
		query       string
		status      int
		wantPending int
		wantFalse   int
	}{
		{strconv.FormatInt(stamp-1, 10), 200, -1, 0},
		{strconv.FormatInt(stamp+1000, 10), 200, 1, 0},
		{strconv.FormatInt(stamp+4000, 10), 200, 1, 1},
		{strconv.FormatInt(stamp+6000, 10), 200, 1, 0},
		{"invalid", 400, -1, 0},
	} {
		res, err := client.Get(base + "/strategy-review?as_of=" + check.query)
		if err != nil {
			t.Fatal(err)
		}
		var historical struct {
			Data []storage.StrategyReview `json:"data"`
			AsOf int64                    `json:"as_of"`
		}
		err = json.NewDecoder(res.Body).Decode(&historical)
		res.Body.Close()
		if err != nil || res.StatusCode != check.status {
			t.Fatalf("historical status %d: %+v %v", res.StatusCode, historical, err)
		}
		if check.wantPending == -1 && len(historical.Data) > 0 {
			t.Fatalf("future signal leaked into history: %+v", historical)
		}
		if check.wantPending == 1 && (len(historical.Data) != 7 || strconv.FormatInt(historical.AsOf, 10) != check.query || historical.Data[0].Pending != check.wantPending || historical.Data[0].DueUnmeasured != 0 || historical.Data[0].FalsePositive != check.wantFalse) {
			t.Fatalf("invalid historical denominators: %+v", historical)
		}
	}
	request, _ = http.NewRequest(http.MethodPut, base+"/strategy-signals/1/feedback", strings.NewReader(`{"verdict":"useful","note":"latest"}`))
	request.AddCookie(cookie)
	request.Header.Set(csrfHeader, token)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("updated feedback response %d", response.StatusCode)
	}
	response, err = client.Get(base + "/strategy-signals/1/feedback")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(response.Body).Decode(&feedback); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || feedback.Verdict != "useful" || feedback.Note != "latest" {
		t.Fatalf("latest feedback: status %d, %+v", response.StatusCode, feedback)
	}
	nextTree := tree
	nextTree.SampleGroup = "risk"
	if _, err := server.store.ChangeStrategy(ctx, 1, storage.RuleChange{Revision: rule.Revision, Tree: &nextTree}, stamp+10000); err != nil {
		t.Fatal(err)
	}
	grouped, err := server.store.StrategyReviewByGroup(ctx, time.Now().UnixMilli(), "opportunity")
	if err != nil || len(grouped) != 7 || grouped[0].Version != 1 {
		t.Fatalf("new strategy version changed past classification: %+v %v", grouped, err)
	}
	rows, err := server.store.StrategySignals(ctx, time.Now().UnixMilli())
	if err != nil || len(rows) != 1 || rows[0].Evidence.Node != "immutable" {
		t.Fatalf("feedback altered frozen evidence: %+v %v", rows, err)
	}
}

func TestStrategySignalsFilterAndPageExposeHistoricalContext(t *testing.T) {
	server, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	ctx := t.Context()
	now := time.Now().Truncate(time.Minute)
	minute := time.Minute.Milliseconds()
	first := now.Add(-3 * time.Hour).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := server.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(first)); err != nil {
		t.Fatal(err)
	}
	older, newer := first, first+120*minute
	for range 2 {
		tree := strategy.Templates()[0].Tree
		rule, err := server.store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "复盘", Tree: &tree}, first)
		if err != nil {
			t.Fatal(err)
		}
		ruleID, _ := strconv.ParseInt(rule.ID, 10, 64)
		rule, err = server.store.ChangeStrategy(ctx, ruleID, storage.RuleChange{Revision: rule.Revision, State: "observation"}, first)
		if err != nil {
			t.Fatal(err)
		}
		for index, sample := range []strategy.Truth{strategy.True, strategy.False, strategy.True} {
			cutoff := first + int64(index)*60*minute
			evidence := strategy.Evidence{Truth: sample, Node: "历史证据", Observation: &strategy.Observation{NewsEventIDs: []string{"7"}}}
			if err := server.store.RecordStrategyEvaluation(ctx, rule, "1", cutoff, cutoff+20000, minute, evidence, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	base := "http://" + server.Addr() + "/api/v1/strategy-signals"
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	query := "?rule_id=1&version=1&mode=observation&limit=1"
	var response struct {
		Data       []storage.StrategySignal `json:"data"`
		NextCursor string                   `json:"next_cursor"`
	}
	readPage := func(url string) {
		t.Helper()
		res, err := client.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("status %d", res.StatusCode)
		}
		response.Data, response.NextCursor = nil, ""
		if err := json.NewDecoder(res.Body).Decode(&response); err != nil {
			t.Fatal(err)
		}
	}
	readPage(base + query)
	if len(response.Data) != 1 || response.NextCursor == "" {
		t.Fatalf("first page: %+v", response)
	}
	item := response.Data[0]
	if item.RuleID != "1" || item.Market != market.Spot || item.InstrumentID != "1" || item.AssetID != "1" || item.CutoffAt != newer || item.EvaluatedAt != newer+20000 || item.Evidence.Observation == nil || len(item.Evidence.Observation.NewsEventIDs) != 1 {
		t.Fatalf("historical context: %+v", item)
	}
	for _, sample := range []struct {
		id   string
		code int
	}{{item.ID, 200}, {"9999", 404}, {"invalid", 400}, {"9999/tracks", 404}, {"invalid/tracks", 400}} {
		res, err := client.Get(base + "/" + sample.id)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != sample.code {
			res.Body.Close()
			t.Fatalf("detail %s returned %d, expected %d", sample.id, res.StatusCode, sample.code)
		}
		if sample.code == 200 {
			var detail struct{ Data storage.StrategySignal }
			if err := json.NewDecoder(res.Body).Decode(&detail); err != nil || detail.Data.ID != item.ID || detail.Data.Digest != item.Digest || detail.Data.EvaluatedAt != item.EvaluatedAt || detail.Data.Evidence.Node != item.Evidence.Node {
				res.Body.Close()
				t.Fatalf("signal detail: %+v %v", detail, err)
			}
		}
		res.Body.Close()
	}
	readPage(base + query + "&cursor=" + response.NextCursor)
	if len(response.Data) != 1 || response.NextCursor != "" || response.Data[0].CutoffAt != older {
		t.Fatalf("older page: %+v", response)
	}
	readPage(base + "?rule_id=1&version=1&mode=strict")
	if len(response.Data) != 0 {
		t.Fatalf("unexpected cross-mode signals: %+v", response)
	}
	res, err := client.Get(base + "?rule_id=1&version=1")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("incomplete filter returned %d", res.StatusCode)
	}
}
