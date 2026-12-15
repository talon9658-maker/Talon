package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/strategy"
)

func TestTrackClaimSurvivesRestartAndFencesExpiredWorker(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now()
	cutoff := now.Truncate(time.Minute).Add(-10 * time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(cutoff)); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[0].Tree
	rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "追踪租约", Tree: &tree}, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	rule, err = store.ChangeStrategy(ctx, 1, RuleChange{Revision: rule.Revision, State: "observation"}, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", cutoff, cutoff+20000, 60000, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
		t.Fatal(err)
	}
	claimedAt := now.Add(-2 * time.Minute).UnixMilli()
	type claim struct {
		task  TrackTask
		found bool
		err   error
	}
	claims := make(chan claim, 2)
	for range 2 {
		go func() {
			task, found, err := store.ClaimDueTrack(ctx, claimedAt)
			claims <- claim{task: task, found: found, err: err}
		}()
	}
	var first TrackTask
	for range 2 {
		result := <-claims
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.found {
			if first.Signal != 0 {
				t.Fatalf("same task was handed out twice: %+v %+v", first, result.task)
			}
			first = result.task
		}
	}
	if first.Signal != 1 || first.LeaseUntil <= claimedAt {
		t.Fatalf("first claim: %+v", first)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenCurrent(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.ClaimDueTrack(ctx, first.LeaseUntil-1); err != nil || found {
		t.Fatalf("active claim lost on restart: %v %v", found, err)
	}
	second, found, err := store.ClaimDueTrack(ctx, now.UnixMilli())
	if err != nil || !found || second.Signal != first.Signal || second.Horizon != first.Horizon || second.LeaseUntil <= first.LeaseUntil {
		t.Fatalf("reclaimed task: %+v %v %v", second, found, err)
	}
	if err := store.FinishTrack(ctx, first, first.Due+60000); !errors.Is(err, ErrTrackLeaseLost) {
		t.Fatalf("stale worker settled a reclaimed task: %v", err)
	}
	if err := store.DeferTrack(ctx, first, now.UnixMilli()); !errors.Is(err, ErrTrackLeaseLost) {
		t.Fatalf("stale worker deferred a reclaimed task: %v", err)
	}
	if err := store.DeferTrack(ctx, second, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.ClaimDueTrack(ctx, now.UnixMilli()+59999); err != nil || found {
		t.Fatalf("failed task ignored its backoff: %v %v", found, err)
	}
	third, found, err := store.ClaimDueTrack(ctx, now.UnixMilli()+60000)
	if err != nil || !found {
		t.Fatalf("retry claim: %+v %v %v", third, found, err)
	}
	if err := store.FinishTrack(ctx, third, third.Due+60000); err != nil {
		t.Fatal(err)
	}
	tracks, err := store.StrategyTracks(ctx, third.Signal)
	if err != nil || len(tracks) != 7 || tracks[0].MeasuredAt == nil || *tracks[0].MeasuredAt != third.Due+60000 || tracks[0].SettledAt == nil || *tracks[0].SettledAt <= *tracks[0].MeasuredAt || tracks[0].RetryAt != nil {
		t.Fatalf("settled tracks: %+v %v", tracks, err)
	}
	if results, err := store.StrategyReview(ctx, *tracks[0].SettledAt-1); err != nil || len(results) != 7 || results[0].DueUnmeasured != 1 || results[0].Missing != 0 {
		t.Fatalf("settlement leaked into earlier review: %+v %v", results, err)
	}
	if results, err := store.StrategyReview(ctx, *tracks[0].SettledAt); err != nil || len(results) != 7 || results[0].DueUnmeasured != 0 || results[0].Missing != 1 {
		t.Fatalf("settlement missing from current review: %+v %v", results, err)
	}
	if _, found, err := store.ClaimDueTrack(ctx, now.UnixMilli()+90000); err != nil || found {
		t.Fatalf("completed task became eligible again: %v %v", found, err)
	}
}

func TestTrackRetryAndArchiveFailureKeepVisibleEndpointReturn(t *testing.T) {
	ctx := t.Context()
	directory := t.TempDir()
	path := filepath.Join(directory, "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	minute := time.Minute.Milliseconds()
	from := time.Now().Truncate(time.Hour).Add(-2 * time.Hour).UnixMilli()
	listings := []market.Listing{
		{AssetKey: "binance:ETH", Ticker: "ETH", Symbol: "ETHUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"},
		{AssetKey: "binance:SOL", Ticker: "SOL", Symbol: "SOLUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"},
	}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, listings, time.UnixMilli(from-minute)); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[5].Tree
	rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "追踪质量", Tree: &tree}, from)
	if err != nil {
		t.Fatal(err)
	}
	rule, err = store.ChangeStrategy(ctx, 1, RuleChange{Revision: rule.Revision, State: "observation"}, from)
	if err != nil {
		t.Fatal(err)
	}
	for _, instrument := range []string{"1", "2"} {
		if err := store.RecordStrategyEvaluation(ctx, rule, instrument, from, from+20000, minute, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
			t.Fatal(err)
		}
	}
	bar := func(open int64, close string) market.Bar {
		return market.Bar{OpenAt: open, AvailableAt: open + minute, Closed: true, Open: "100", High: "115", Low: "95", Close: close, BaseVolume: "1", QuoteVolume: "100"}
	}
	if err := store.SaveBars(ctx, 1, minute, []market.Bar{bar(from+minute, "105")}); err != nil {
		t.Fatal(err)
	}
	if count, err := store.archiveBars(ctx, time.UnixMilli(from+2*minute), func() error { return nil }); err != nil || count != 1 {
		t.Fatalf("stage middle minute: %d %v", count, err)
	}
	var archiveName string
	if err := store.db.QueryRow(`SELECT path FROM bar_partition`).Scan(&archiveName); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBars(ctx, 1, minute, []market.Bar{bar(from-minute, "100"), bar(from+4*minute, "110")}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, filepath.FromSlash(archiveName)), []byte("invalid parquet"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBars(ctx, 2, minute, []market.Bar{bar(from-minute, "100")}); err != nil {
		t.Fatal(err)
	}
	due, observed := from+5*minute, from+6*minute
	tasks, err := store.DueTracksWithGrace(ctx, observed, 2)
	if err != nil || len(tasks) != 2 || tasks[0].Signal != 1 || tasks[1].Signal != 2 {
		t.Fatalf("expected both tasks at first tick: %+v %v", tasks, err)
	}
	for range 2 {
		if err := store.DeferTrack(ctx, tasks[0], observed); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenCurrent(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	stillDue, err := store.DueTracksWithGrace(ctx, observed+1000, 16)
	if err != nil || len(stillDue) != 1 || stillDue[0].Signal != tasks[1].Signal {
		t.Fatalf("persistent retry blocked unrelated tracking: %+v %v", stillDue, err)
	}
	if tracks, err := store.StrategyTracks(ctx, 1); err != nil || len(tracks) != 7 || tracks[0].RetryAt == nil || *tracks[0].RetryAt != observed+minute {
		t.Fatalf("incorrect retry status: %+v %v", tracks, err)
	}
	if err := store.FinishTrack(ctx, stillDue[0], observed); err != nil {
		t.Fatal(err)
	}
	retry, err := store.DueTracksWithGrace(ctx, observed+minute, 16)
	if err != nil || len(retry) != 1 || retry[0].Signal != tasks[0].Signal || retry[0].Due != due {
		t.Fatalf("retry did not become eligible: %+v %v", retry, err)
	}
	if err := store.FinishTrack(ctx, retry[0], observed); err != nil {
		t.Fatal(err)
	}
	if rows, err := store.StrategyTracks(ctx, 1); err != nil || len(rows) != 7 || rows[0].Status != "partial" || rows[0].Return != "0.100000000000" || rows[0].ReturnIssue != "" || rows[0].PathIssue != "archive_unavailable" || rows[0].MFE != "" || rows[0].BenchmarkIssue != "market_missing" || rows[0].RetryAt != nil {
		t.Fatalf("bad archive lost valid endpoints or invented a path/benchmark: %+v %v", rows, err)
	}
	if rows, err := store.StrategyTracks(ctx, 2); err != nil || len(rows) != 7 || rows[0].Status != "missing" || rows[0].Return != "" || rows[0].ReturnIssue != "endpoint_missing" {
		t.Fatalf("missing endpoint treated as a return: %+v %v", rows, err)
	}
}

func TestSectorTrackFreezesMembershipAndUsesVisibleReturns(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	minute := time.Minute.Milliseconds()
	cutoff := time.Now().Truncate(time.Hour).Add(-time.Hour).UnixMilli()
	signalAt, settleAt := cutoff+20000, cutoff+6*minute
	var listings []market.Listing
	for _, ticker := range []string{"ETH", "SOL", "LINK", "AAVE", "UNI", "MKR"} {
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: ticker + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, listings, time.UnixMilli(cutoff-minute)); err != nil {
		t.Fatal(err)
	}
	for asset, tags := range map[int64][]string{1: {"生态", "缺样本"}, 2: {"生态", "缺样本"}, 3: {"生态", "缺样本"}, 4: {"生态"}, 5: {"生态"}, 6: {"缺样本"}} {
		if _, err := store.SetSectorTags(ctx, asset, 0, tags, cutoff-minute); err != nil {
			t.Fatal(err)
		}
	}
	tree := strategy.Templates()[0].Tree
	rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "板块基准", Tree: &tree}, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	rule, err = store.ChangeStrategy(ctx, 1, RuleChange{Revision: rule.Revision, State: "observation"}, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", cutoff, signalAt, minute, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetSectorTags(ctx, 4, 1, nil, cutoff+minute); err != nil {
		t.Fatal(err)
	}
	bar := func(open, available int64, close string) market.Bar {
		return market.Bar{OpenAt: open, AvailableAt: available, Closed: true, Open: "100", High: "250", Low: "95", Close: close, BaseVolume: "1", QuoteVolume: "100"}
	}
	for instrument, close := range map[int64]string{1: "112", 2: "101", 3: "103", 4: "105", 5: "107", 6: "109"} {
		available := cutoff + 5*minute
		if instrument == 6 {
			available = settleAt + 1
		}
		if err := store.SaveBars(ctx, instrument, minute, []market.Bar{bar(cutoff-minute, cutoff, "100"), bar(cutoff+4*minute, available, close)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveBars(ctx, 2, minute, []market.Bar{bar(cutoff+4*minute, settleAt+1, "210")}); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.DueTracksWithGrace(ctx, settleAt, 2)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("first due task: %+v %v", tasks, err)
	}
	for range 2 {
		if err := store.FinishTrack(ctx, tasks[0], settleAt); err != nil {
			t.Fatal(err)
		}
	}
	tracks, err := store.StrategyTracks(ctx, 1)
	if err != nil || len(tracks) != 7 || tracks[0].SectorBenchmark == nil {
		t.Fatalf("first settlement: %+v %v", tracks, err)
	}
	benchmark := tracks[0].SectorBenchmark
	groups := make(map[string]SectorTrackResult)
	for _, group := range benchmark.Groups {
		groups[group.Tag] = group
	}
	if group := groups["生态"]; benchmark.Status != "ready" || group.Status != "ready" || group.Universe != 4 || group.Eligible != 4 || group.Median != "0.040000000000" || group.Excess != "0.080000000000" {
		t.Fatalf("incorrect frozen median: %+v", benchmark)
	}
	if group := groups["缺样本"]; group.Status != "coverage_insufficient" || group.Universe != 3 || group.Eligible != 2 || group.Median != "" || group.Excess != "" {
		t.Fatalf("incomplete group produced returns: %+v", group)
	}
}
