package app

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/notify"
	"talon/internal/storage"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestT0506MultifactorStrategyLocalLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	mux := http.NewServeMux()
	registerStrategy(mux, store)
	registerNotifications(mux, store, nil)
	request := func(method, path string, body any, status int, out any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(method, "/api/v1/"+path, bytes.NewReader(raw)))
		if recorder.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, recorder.Code, status, recorder.Body)
		}
		if out != nil {
			if err := json.Unmarshal(recorder.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var list struct{ Data []strategy.Template }
	request(http.MethodGet, "strategy-templates", nil, 200, &list)
	var tree strategy.Tree
	for _, template := range list.Data {
		if template.ID == "T05-06" {
			tree = template.Tree
		}
	}
	if tree.Mode != "observation" || len(tree.Root.Children) != 6 {
		t.Fatalf("T05-06 example missing/not default observation: %+v", tree)
	}
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, []market.Listing{listing}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	var rule storage.StrategyRule
	request(http.MethodPost, "strategies", map[string]any{"name": "量价与新闻贯通", "tree": tree}, 201, &rule)
	if rule.State != "draft" {
		t.Fatalf("template enabled itself: %+v", rule)
	}
	request(http.MethodPut, "strategies/"+rule.ID, map[string]any{"state": "enabled", "revision": rule.Revision}, 200, &rule)
	now := time.Now()
	hour, minute := time.Hour.Milliseconds(), time.Minute.Milliseconds()
	cutoff := now.Truncate(time.Hour).Add(time.Hour).UnixMilli()
	grace := int64(20000)
	if err := store.SetMonitorLock(ctx, 1, 3, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	for _, group := range []struct {
		step, count, end int64
		volume           string
	}{
		{hour, 168, cutoff, "500000"}, {4 * hour, 181, cutoff - cutoff%(4*hour), "2000000"}, {minute, 6, cutoff + 5*minute, "1000"},
	} {
		bars := make([]market.Bar, 0, group.count)
		for index := group.count; index > 0; index-- {
			open := group.end - index*group.step
			bars = append(bars, market.Bar{OpenAt: open, AvailableAt: open + group.step, Open: "100", High: "105", Low: "100", Close: "102", BaseVolume: "10", QuoteVolume: group.volume, Closed: true})
		}
		if err := store.SaveBars(ctx, 1, group.step, bars); err != nil {
			t.Fatal(err)
		}
	}
	for index, value := range []string{"100", "111"} {
		at := cutoff - int64(1-index)*hour
		if err := store.SaveDerivative(ctx, 2, market.DerivativeSample{ObservedAt: at, AvailableAt: at + 1000, OpenInterest: value}, 0); err != nil {
			t.Fatal(err)
		}
	}
	writeTrade := func(offset int64, available int64, large string) {
		t.Helper()
		row := market.TradeMinute{OpenAt: cutoff + offset*minute, AvailableAt: available, Status: "OK", Buy: "200", Sell: "20", BaseVolume: "2", LargeBuy: large, LargeSell: "10", SmallBuy: "50", SmallSell: "10", Thresholds: []float64{10, 100}}
		if err := store.SaveTradeMinute(ctx, 1, row); err != nil {
			t.Fatal(err)
		}
	}
	for offset := int64(-15); offset < 0; offset++ {
		available := cutoff + (offset+1)*minute
		if offset == -11 {
			available = cutoff + 10000
		}
		writeTrade(offset, available, "150")
	}
	for _, source := range news.Sources() {
		for delta := int64(1440); delta >= 0; delta -= 5 {
			at := cutoff - delta*minute
			source.CheckedAt, source.SuccessAt, source.Status = at, at, "ready"
			if err := store.SaveNews(ctx, source, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(asOf int64, want strategy.Truth) strategy.Evidence {
		t.Helper()
		rows, err := scanStrategy(ctx, store, rule.Tree, nil, cutoff, asOf, 20)
		if err != nil || len(rows) != 1 || rows[0].Evidence.Truth != want {
			t.Fatalf("wanted %s at %d, got %+v %v", want, asOf, rows, err)
		}
		return rows[0].Evidence
	}
	check(cutoff+5000, strategy.Unknown)
	evidence := check(cutoff+grace, strategy.True)
	for index, want := range []string{"12000000", "0.05", "1", "0.11", "3", "0"} {
		if evidence.Children[index].Observation.Value != want {
			t.Fatalf("condition %d: %+v", index, evidence.Children[index])
		}
	}
	targets := []storage.ExternalTarget{{Channel: "webhook", Profile: "offline-fixture"}}
	store.ConfigureExternalTargets(targets)
	for range 2 {
		if err := evaluateStrategyWindow(ctx, store, rule, cutoff, cutoff+grace, hour); err != nil {
			t.Fatal(err)
		}
	}
	job, err := store.ClaimExternal(ctx, cutoff+grace, targets)
	if err != nil || job.ID == 0 || job.Attempts != 1 {
		t.Fatalf("expected one external attempt in queue: %+v %v", job, err)
	}
	if err := store.FinishExternal(ctx, job, notify.Result{Status: "uncertain", Reason: "offline_fixture"}, time.UnixMilli(cutoff+grace)); err != nil {
		t.Fatal(err)
	}
	if again, err := store.ClaimExternal(ctx, cutoff+grace, targets); err != nil || again.ID != 0 {
		t.Fatalf("duplicate delivery: %+v %v", again, err)
	}
	if err := store.DeliverStrategyAlerts(ctx, cutoff+grace); err != nil {
		t.Fatal(err)
	}
	var signals struct{ Data []storage.StrategySignal }
	request(http.MethodGet, "strategy-signals", nil, 200, &signals)
	if len(signals.Data) != 1 || signals.Data[0].AlertID == nil || signals.Data[0].Delivery != "delivered" || signals.Data[0].Digest != rule.Digest || signals.Data[0].Evidence.Truth != strategy.True {
		t.Fatalf("signal not committed once: %+v", signals)
	}
	var deliveries struct{ Data []storage.ExternalStatus }
	request(http.MethodGet, "strategy-signals/"+signals.Data[0].ID+"/deliveries", nil, 200, &deliveries)
	if len(deliveries.Data) != 1 || deliveries.Data[0].Status != "uncertain" || deliveries.Data[0].Attempts != 1 {
		t.Fatalf("external delivery status: %+v", deliveries)
	}
	trackDue(ctx, store, slog.Default(), cutoff+6*minute)
	var tracks struct{ Data []storage.TrackResult }
	request(http.MethodGet, "strategy-signals/"+signals.Data[0].ID+"/tracks", nil, 200, &tracks)
	if len(tracks.Data) != 7 || tracks.Data[0].Status != "covered" || tracks.Data[0].Return != "0.000000000000" {
		t.Fatalf("tracking after maturity: %+v", tracks)
	}
	pool, err := store.MonitorPool(ctx, cutoff+grace)
	if err != nil || len(pool) != 1 || pool[0].Assigned != 3 || len(pool[0].Sources) != 1 || pool[0].Sources[0] != "manual" {
		t.Fatalf("manually locked L3 must not get a redundant demand: %+v, %v", pool, err)
	}
	negative := news.Source{Key: "sec", Category: "regulation", CheckedAt: cutoff - 1000}
	if err := store.SaveNews(ctx, negative, []news.Article{{ExternalID: "fixture-veto", Title: "SEC rejects Bitcoin ETF", URL: "https://www.sec.gov/fixture-veto", PublishedAt: cutoff - 2000}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReviewNewsDirection(ctx, 1, 1, 0, "negative", "隔离测试核验", cutoff); err != nil {
		t.Fatal(err)
	}
	veto := check(cutoff+grace, strategy.False)
	if observation := veto.Children[5].Observation; observation.Value != "1" || len(observation.NewsEventIDs) != 1 {
		t.Fatalf("confirmed news should veto otherwise-valid market conditions: %+v", observation)
	}
}

func TestLargePositiveBucketsCannotNetAcrossIndependentWindows(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const minute = int64(60000)
	end := time.Now().Truncate(5 * time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(end)); err != nil {
		t.Fatal(err)
	}
	for offset := int64(-15); offset < 0; offset++ {
		amount := "100"
		if offset < -10 {
			amount = "2"
		}
		row := market.TradeMinute{OpenAt: end + offset*minute, AvailableAt: end + (offset+1)*minute, Status: "OK", Buy: "200", Sell: "10", BaseVolume: "2", LargeBuy: amount, LargeSell: "10", Thresholds: []float64{1, 10}}
		if err := store.SaveTradeMinute(ctx, 1, row); err != nil {
			t.Fatal(err)
		}
	}
	node := strategy.Node{Indicator: "I17.large_positive_buckets", Market: "spot", Window: "15m", Unit: "count", Compare: "eq", Value: "3"}
	result := strategy.Evaluate(node, end, func(node strategy.Node) strategy.Observation {
		return strategyObservation(ctx, store, storage.ContractPair{Spot: 1}, node, end, end)
	})
	if result.Truth != strategy.False || result.Observation.Value != "2" {
		t.Fatalf("two large positive buckets must not cover a negative bucket: %+v", result)
	}
}
