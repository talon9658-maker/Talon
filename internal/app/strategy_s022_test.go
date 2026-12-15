package app

import (
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
	"talon/internal/strategy"
)

func TestS022PrefersStrongestPolicyAndRecoversOnlyWithCoverage(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const step = int64(60000)
	end := time.Now().Add(-10 * time.Minute).Truncate(time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, []market.Listing{listing}, time.UnixMilli(end-step)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.SetWatch(ctx, "1", true, 0); err != nil {
		t.Fatal(err)
	}
	policy := map[string]news.Source{}
	for _, source := range news.Sources() {
		if !news.OfficialPolicy(source.Key, source.Category) {
			continue
		}
		for _, at := range []int64{end - 5*step, end - 2*step} {
			source.Status, source.CheckedAt = "ready", at
			if err := store.SaveNews(ctx, source, nil); err != nil {
				t.Fatal(err)
			}
		}
		policy[source.Key] = source
	}
	publish := func(key, title string, at int64) {
		t.Helper()
		source := policy[key]
		source.CheckedAt = at
		item := news.Article{ExternalID: key, Title: title, URL: "https://example.invalid/" + key, PublishedAt: at - 1}
		if err := store.SaveNews(ctx, source, []news.Article{item}); err != nil {
			t.Fatal(err)
		}
	}
	publish("fed", "FOMC issues federal funds rate decision", end-5000)
	publish("sec", "SEC rejects Bitcoin fund application", end-4000)
	var tree strategy.Tree
	for _, template := range strategy.Templates() {
		if template.ID == "S022" {
			tree = template.Tree
			break
		}
	}
	if err := strategy.Validate(tree); err != nil {
		t.Fatal(err)
	}
	draft, err := store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "S022 政策回放", Tree: &tree}, end-2*step)
	if err != nil {
		t.Fatal(err)
	}
	rule, err := store.ChangeStrategy(ctx, 1, storage.RuleChange{State: "observation", Revision: draft.Revision}, end-step)
	if err != nil {
		t.Fatal(err)
	}
	eve := func(cutoff int64, want strategy.Truth) *strategy.Observation {
		t.Helper()
		rows, err := scanStrategy(ctx, store, tree, nil, cutoff, cutoff+20000, 20)
		if err != nil || len(rows) != 1 || rows[0].InstrumentID != "1" || rows[0].Evidence.Truth != want {
			t.Fatalf("one representative asset with %s: %+v %v", want, rows, err)
		}
		if err := evaluateStrategyWindow(ctx, store, rule, cutoff, cutoff+20000, step); err != nil {
			t.Fatal(err)
		}
		return rows[0].Evidence.Observation
	}
	if result := eve(end, strategy.True); result == nil || result.Value != "100" || len(result.NewsEventIDs) != 1 || result.NewsEventIDs[0] != "1" {
		t.Fatalf("highest-impact policy was not frozen: %+v", result)
	}
	sec := policy["sec"]
	sec.Status, sec.CheckedAt = "offline", end+1
	if err := store.SaveNews(ctx, sec, nil); err != nil {
		t.Fatal(err)
	}
	eve(end+step, strategy.Unknown)
	if rows, err := store.StrategySignals(ctx, end+step); err != nil || len(rows) != 1 || rows[0].RecoveredAt != nil || rows[0].AlertID != nil {
		t.Fatalf("coverage gap must not recover or notify in observation mode: %+v %v", rows, err)
	}
	sec.Status = "ready"
	for _, stamp := range []int64{end + step + 1, end + 2*step + 1} {
		sec.CheckedAt = stamp
		if err := store.SaveNews(ctx, sec, nil); err != nil {
			t.Fatal(err)
		}
	}
	eve(end+3*step, strategy.False)
	if rows, err := store.StrategySignals(ctx, end+4*step); err != nil || len(rows) != 1 || rows[0].RecoveredCutoff == nil || *rows[0].RecoveredCutoff != end+3*step {
		t.Fatalf("complete quiet source window did not resolve the signal: %+v %v", rows, err)
	}
}
