package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
	"talon/internal/strategy"
)

func TestEpisodesTimelineKeepsWatermarkAndStableCrossKindCursor(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	base := time.Now().UTC().Truncate(time.Minute).Add(-10 * time.Minute)
	minute := time.Minute.Milliseconds()
	stamp := base.UnixMilli()
	const symbol = "BTCUSDT"
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: symbol, Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, base.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, at := range []int64{stamp - minute, stamp} {
		candidate := market.AnomalyCandidate{Kind: "price_up", ObservedAt: at, AvailableAt: at, Value: .04, Threshold: .03, Active: true}
		if err := store.ApplyAnomalies(ctx, 1, []market.AnomalyCandidate{candidate}); err != nil {
			t.Fatal(err)
		}
	}
	tree := strategy.Templates()[0].Tree
	rule, err := store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "观察", Tree: &tree}, stamp-minute)
	if err != nil {
		t.Fatal(err)
	}
	rule, err = store.ChangeStrategy(ctx, 1, storage.RuleChange{Revision: rule.Revision, State: "observation"}, stamp-minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", stamp-minute, stamp, minute, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
		t.Fatal(err)
	}
	article := news.Article{ExternalID: "timeline", Title: "Bitcoin market report", URL: "https://www.sec.gov/timeline", PublishedAt: stamp - 2*minute}
	source := news.Source{Key: "sec", Category: "regulation", CheckedAt: stamp}
	if err := store.SaveNews(ctx, source, []news.Article{article}); err != nil {
		t.Fatal(err)
	}
	date := news.CalendarEntry{Key: "timeline", Title: "Future schedule", Category: "macro", TimeZone: "UTC", LocalDate: base.Add(time.Hour).Format("2006-01-02"), ScheduledAt: stamp + 60*minute, Importance: 1, AssetID: "1"}
	if _, err := store.SaveCalendarManual(ctx, date, 0, stamp); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerTimeline(mux, store)
	registerCalendar(mux, store)
	registerDerivatives(mux, store)
	registerStrategy(mux, store)
	registerNews(mux, store)
	get := func(path string, status int, result any) {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/"+path, nil))
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", path, response.Code, status, response.Body)
		}
		if result != nil {
			if err := json.Unmarshal(response.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	type page struct {
		Data []storage.TimelineEvent `json:"data"`
		AsOf int64                   `json:"as_of"`
		Next string                  `json:"next_cursor"`
	}
	frozen := fmt.Sprintf("episodes?asset_id=1&window=1h&limit=2&as_of=%d", stamp)
	var first, second, marketOnly page
	get(frozen, 200, &first)
	if len(first.Data) != 2 || first.Next == "" || first.Data[0].Kind != "signal" || first.Data[1].Kind != "news" || first.Data[1].Label != "Bitcoin market report" {
		t.Fatalf("unexpected first page: %+v", first)
	}
	article.Title, source.CheckedAt = "Ethereum correction", stamp+minute
	if err := store.SaveNews(ctx, source, []news.Article{article}); err != nil {
		t.Fatal(err)
	}
	date.Cancelled = true
	if _, err := store.SaveCalendarManual(ctx, date, 1, stamp+minute); err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyAnomalies(ctx, 1, []market.AnomalyCandidate{{Kind: "price_up", ObservedAt: stamp+minute, AvailableAt: stamp+minute,
		Value: 0, Threshold: .03, Recovered: true}}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", stamp, stamp+minute, minute, strategy.Evidence{Truth: strategy.False}, nil); err != nil {
		t.Fatal(err)
	}
	get("episodes?asset_id=1&window=1h&limit=2&cursor="+url.QueryEscape(first.Next), 200, &second)
	if len(second.Data) != 2 || second.Data[0].Kind != "calendar" || second.Data[0].State != "scheduled" || second.Data[0].ObservedAt == nil || *second.Data[0].ObservedAt != date.ScheduledAt || second.Data[1].Kind != "anomaly" || second.Next != "" || second.AsOf != stamp {
		t.Fatalf("cursor did not freeze revised evidence: %+v", second)
	}
	var calendar struct{ Data storage.CalendarVersion }
	get(second.Data[0].DetailPath[len("/api/v1/"):], 200, &calendar)
	if calendar.Data.Revision != 1 || calendar.Data.Cancelled {
		t.Fatalf("detail did not resolve at frozen watermark: %+v", calendar)
	}
	var anomaly struct{ Data storage.Episode }
	get(second.Data[1].DetailPath[len("/api/v1/"):], 200, &anomaly)
	if len(anomaly.Data.Members) != 1 || anomaly.Data.Members[0].Phase != "triggered" {
		t.Fatalf("later recovery leaked into historical anomaly detail: %+v", anomaly)
	}
	var signal struct{ Data storage.StrategySignal }
	get(first.Data[0].DetailPath[len("/api/v1/"):], 200, &signal)
	if signal.Data.RecoveredAt != nil || signal.Data.RecoveryEvidence != nil {
		t.Fatalf("later recovery leaked into historical signal detail: %+v", signal)
	}
	get(fmt.Sprintf("strategy-signals/1?as_of=%d", stamp-1), 404, nil)
	get(fmt.Sprintf("episodes?scope=SPOT&as_of=%d", stamp), 200, &marketOnly)
	if len(marketOnly.Data) != 2 || slices.ContainsFunc(marketOnly.Data, func(e storage.TimelineEvent) bool { return e.Kind == "news" || e.Kind == "calendar" }) {
		t.Fatalf("market filter included unscoped items: %+v", marketOnly)
	}
	get(fmt.Sprintf("episodes?asset_id=1&kind=news&as_of=%d", stamp+minute), 200, &marketOnly)
	if len(marketOnly.Data) != 0 {
		t.Fatalf("retracted asset reference remained searchable: %+v", marketOnly)
	}
	get("episodes?scope=SPOT&cursor="+url.QueryEscape(first.Next), 409, nil)
	get("episodes?cursor=bad", 400, nil)
	get("episodes?asset_id=999", 404, nil)
}
