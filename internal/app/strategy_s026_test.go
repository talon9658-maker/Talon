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

func TestS026RequiresConfirmedAbsenceBeforeSignal(t *testing.T) {
	var tree strategy.Tree
	for _, template := range strategy.Templates() {
		if template.ID == "S026" {
			tree = template.Tree
			break
		}
	}
	if err := strategy.Validate(tree); err != nil {
		t.Fatal(err)
	}
	const step = int64(300000)
	for _, example := range []struct {
		name        string
		sourceState string
		title       string
		published   int64
		available   int64
		want        strategy.Truth
	}{
		{name: "complete sources, no related reports", want: strategy.True},
		{name: "source interruption", sourceState: "offline", want: strategy.Unknown},
		{name: "undated relevant report", title: "Bitcoin protocol notice", available: -1000, want: strategy.Unknown},
		{name: "known published report", title: "Bitcoin protocol notice", published: -3000, available: -1000, want: strategy.False},
		{name: "later article must not rewrite the cutoff", title: "Bitcoin protocol notice", published: -3000, available: 1000, want: strategy.True},
		{name: "unrelated undated article", title: "Unrelated local announcement", available: -1000, want: strategy.True},
	} {
		t.Run(example.name, func(t *testing.T) {
			ctx := t.Context()
			store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			end := time.Now().Truncate(5 * time.Minute).Add(-5 * time.Minute).UnixMilli()
			asOf := end + 20000
			listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
			if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(end-22*step)); err != nil {
				t.Fatal(err)
			}
			bars := make([]market.Bar, 0, 21)
			for offset := int64(21); offset > 0; offset-- {
				open := end - offset*step
				bar := market.Bar{OpenAt: open, AvailableAt: open + step + 1, Open: "100", High: "106", Low: "99", Close: "100", BaseVolume: "1", QuoteVolume: "100", Closed: true}
				if offset == 1 {
					bar.Close, bar.QuoteVolume = "106", "300"
				}
				bars = append(bars, bar)
			}
			if err := store.SaveBars(ctx, 1, step, bars); err != nil {
				t.Fatal(err)
			}
			sources := news.Sources()
			for _, source := range sources {
				for check := int64(24); check >= 0; check-- {
					source.Status, source.CheckedAt = "ready", end-check*step-2000
					if err := store.SaveNews(ctx, source, nil); err != nil {
						t.Fatal(err)
					}
				}
			}
			if example.sourceState != "" {
				source := sources[0]
				source.Status, source.CheckedAt = example.sourceState, end-1000
				if err := store.SaveNews(ctx, source, nil); err != nil {
					t.Fatal(err)
				}
			}
			if example.title != "" {
				source := sources[0]
				source.Status, source.CheckedAt = "ready", end+example.available
				var published int64
				if example.published != 0 {
					published = end + example.published
				}
				if err := store.SaveNews(ctx, source, []news.Article{{ExternalID: "fixture", Title: example.title, URL: "https://example.invalid/fixture", PublishedAt: published}}); err != nil {
					t.Fatal(err)
				}
			}
			preview, err := scanStrategy(ctx, store, tree, nil, end, asOf, 20)
			if err != nil || len(preview) != 1 || preview[0].Evidence.Truth != example.want {
				t.Fatalf("wanted %s: %+v %v", example.want, preview, err)
			}
			draft, err := store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "S026 回放", Tree: &tree}, end-2)
			if err != nil {
				t.Fatal(err)
			}
			rule, err := store.ChangeStrategy(ctx, 1, storage.RuleChange{State: "enabled", Revision: draft.Revision}, end-1)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := evaluateStrategyWindow(ctx, store, rule, end, asOf, step); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.DeliverStrategyAlerts(ctx, asOf+1); err != nil {
				t.Fatal(err)
			}
			signals, err := store.StrategySignals(ctx, asOf+1)
			if err != nil {
				t.Fatal(err)
			}
			if example.want == strategy.True {
				if len(signals) != 1 || signals[0].AlertID == nil || signals[0].Delivery != "delivered" {
					t.Fatalf("confirmed absence must create exactly one station alert: %+v", signals)
				}
			} else if len(signals) != 0 {
				t.Fatalf("unconfirmed absence created signals: %+v", signals)
			}
		})
	}
}
