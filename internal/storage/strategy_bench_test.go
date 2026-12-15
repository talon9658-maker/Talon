package storage

import (
	"context"
	"path/filepath"
	"talon/internal/market"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestReviewExcludesOverlapAndKeepsModesSeparate(t *testing.T) {
	store, err := Open(context.Background(), filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	now := time.Now().Truncate(time.Minute)
	at := now.UnixMilli()
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}}, now); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[0].Tree
	if _, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "overlap", Tree: &tree}, at); err != nil {
		t.Fatal(err)
	}
	for index, sample := range []struct {
		mode   string
		cutoff int64
		value  string
	}{{"strict", at, "0.10"}, {"strict", at + 60000, "0.40"}, {"observation", at + 60000, "0.80"}} {
		key := index + 1
		if _, err := store.db.Exec(`INSERT INTO strategy_signal(id,rule_id,version,instrument_id,cutoff_at,evaluated_at,mode,evidence) VALUES(?,1,1,1,?,?,?,'{}')`, key, sample.cutoff, sample.cutoff, sample.mode); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(`INSERT INTO strategy_track(signal_id,horizon_ms,due_at) VALUES(?,300000,?)`, key, sample.cutoff+300000); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(`INSERT INTO strategy_track_result(signal_id,horizon_ms,measured_at,status,start_price,end_price,return_ratio,mfe,mae,covered_bars,expected_bars,benchmark_return,excess_return) VALUES(?,300000,?,'covered','10','11',?,'0.2','-0.1',5,5,'0.05','0.05')`, key, sample.cutoff+310000, sample.value); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := store.StrategyReview(ctx, at+600000)
	if err != nil || len(rows) != 2 {
		t.Fatalf("reviews %+v %v", rows, err)
	}
	for _, row := range rows {
		switch row.Mode {
		case "strict":
			if row.Total != 2 || row.Overlap != 1 || row.ReturnCount != 1 || row.AvgReturn == nil || *row.AvgReturn != .10 {
				t.Fatalf("strict %+v", row)
			}
		case "observation":
			if row.Total != 1 || row.Overlap != 0 || row.ReturnCount != 1 || row.AvgReturn == nil || *row.AvgReturn != .80 {
				t.Fatalf("observation %+v", row)
			}
		}
	}
}
