package storage

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"talon/internal/market"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestStrategyVersionSignalOutboxAndTracking(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	const minute = int64(60000)
	stamp := time.Now().Truncate(time.Minute).Add(-time.Hour).UnixMilli()
	asset := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{asset}, time.UnixMilli(stamp)); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[5].Tree
	tree.ConfirmWindows = 2
	rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "BTC 观察", Tree: &tree}, stamp)
	if err != nil || rule.State != "draft" || rule.Version != 1 || len(rule.Digest) != 64 {
		t.Fatalf("draft: %+v %v", rule, err)
	}
	id, _ := strconv.ParseInt(rule.ID, 10, 64)
	activate := func(state string, at int64) {
		t.Helper()
		next, err := store.ChangeStrategy(ctx, id, RuleChange{Revision: rule.Revision, State: state}, at)
		if err != nil {
			t.Fatal(err)
		}
		rule = next
	}
	activate("observation", stamp)
	if _, err := store.ChangeStrategy(ctx, id, RuleChange{Revision: 1, State: "paused"}, stamp); !errors.Is(err, ErrConflict) {
		t.Fatalf("edit race: %v", err)
	}
	entry := func(cutoff int64, value strategy.Truth) {
		t.Helper()
		if err := store.RecordStrategyEvaluation(ctx, rule, "1", cutoff, cutoff+20000, minute, strategy.Evidence{Truth: value, Node: "sample"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	assertSignals := func(count int) []StrategySignal {
		t.Helper()
		rows, err := store.StrategySignals(ctx, stamp+20*minute)
		if err != nil || len(rows) != count {
			t.Fatalf("signals %d: %+v %v", count, rows, err)
		}
		return rows
	}
	entry(stamp+minute, strategy.True)
	entry(stamp+minute, strategy.True)
	entry(stamp+2*minute, strategy.Unknown)
	entry(stamp+3*minute, strategy.True)
	assertSignals(0)
	entry(stamp+4*minute, strategy.True)
	if signals := assertSignals(1); signals[0].Delivery != "observation" || signals[0].AlertID != nil {
		t.Fatalf("observation emitted notice: %+v", signals)
	}
	activate("enabled", stamp+5*minute)
	entry(stamp+5*minute, strategy.True)
	const endOffset = 6 * minute
	if _, err := store.db.Exec(`CREATE TRIGGER test_outbox_failure BEFORE INSERT ON strategy_outbox BEGIN SELECT RAISE(ABORT,'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", stamp+endOffset, stamp+endOffset+20000, minute, strategy.Evidence{Truth: strategy.True}, nil); err == nil {
		t.Fatal("expected atomic outbox failure")
	}
	assertSignals(1)
	if _, err := store.db.Exec(`DROP TRIGGER test_outbox_failure`); err != nil {
		t.Fatal(err)
	}
	entry(stamp+endOffset, strategy.True)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.DeliverStrategyAlerts(ctx, stamp+7*minute); err != nil {
			t.Fatal(err)
		}
	}
	signals := assertSignals(2)
	if signals[0].Delivery != "delivered" || signals[0].AlertID == nil || signals[0].Digest != rule.Digest {
		t.Fatalf("outbox: %+v", signals[0])
	}
	notice, _ := strconv.ParseInt(*signals[0].AlertID, 10, 64)
	if err := store.AcknowledgeStrategyAlert(ctx, notice, stamp+7*minute); err != nil {
		t.Fatal(err)
	}
	entry(stamp+7*minute, strategy.Unknown)
	if row := assertSignals(2)[0]; row.RecoveredAt != nil {
		t.Fatalf("unknown input closed the signal: %+v", row)
	}
	entry(stamp+8*minute, strategy.False)
	entry(stamp+9*minute, strategy.False)
	signal := assertSignals(2)[0]
	if signal.RecoveredAt == nil || signal.AcknowledgedAt == nil {
		t.Fatalf("recovery: %+v", signal)
	}
	if *signal.RecoveredAt != stamp+8*minute+20000 || signal.RecoveredCutoff == nil || *signal.RecoveredCutoff != stamp+8*minute || signal.RecoveryEvidence == nil || signal.RecoveryEvidence.Truth != strategy.False || signal.RecoveryEvidence.Node != "sample" {
		t.Fatalf("first confirmed false was not frozen: %+v", signal)
	}
	newTree := tree
	newTree.ConfirmWindows = 3
	newRule, err := store.ChangeStrategy(ctx, id, RuleChange{Revision: rule.Revision, Tree: &newTree}, stamp+8*minute)
	if err != nil || newRule.Version != 2 || newRule.State != "draft" || newRule.Digest == rule.Digest {
		t.Fatalf("revision: %+v %v", newRule, err)
	}
	restored, err := store.ChangeStrategy(ctx, id, RuleChange{Revision: newRule.Revision, Restore: 1}, stamp+9*minute)
	if err != nil || restored.Version != 3 || restored.Digest != rule.Digest || assertSignals(2)[0].Version != 1 {
		t.Fatalf("restore: %+v %v", restored, err)
	}
	from := stamp + endOffset
	var bars []market.Bar
	for off := int64(-1); off < 5; off++ {
		openAt := from + off*minute
		if off == 2 {
			continue
		}
		bar := market.Bar{OpenAt: openAt, AvailableAt: openAt + minute, Open: "100", High: "120", Low: "80", Close: "100", BaseVolume: "10", QuoteVolume: "1000", Closed: true}
		if off == 4 {
			bar.Close = "110"
		}
		bars = append(bars, bar)
	}
	if err := store.SaveBars(ctx, 1, minute, bars); err != nil {
		t.Fatal(err)
	}
	correction := bars[0]
	correction.Close, correction.AvailableAt = "105", from+2*minute
	if err := store.SaveBars(ctx, 1, minute, []market.Bar{correction}); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.DueTracks(ctx, from+5*minute, 10)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("due tracking: %+v %v", tasks, err)
	}
	for _, task := range tasks {
		for range 2 {
			if err := store.FinishTrack(ctx, task, task.Due+minute); err != nil {
				t.Fatal(err)
			}
		}
	}
	signalID, _ := strconv.ParseInt(signal.ID, 10, 64)
	tracks, err := store.StrategyTracks(ctx, signalID)
	if err != nil || len(tracks) != 7 || tracks[0].Status != "partial" || tracks[0].Return != "0.100000000000" || tracks[0].StartPrice != "100" || tracks[0].MFE != "" || tracks[0].Covered != 3 || tracks[0].Expected != 4 {
		t.Fatalf("tracks: %+v %v", tracks, err)
	}
	if tracks[0].Benchmark != "0.100000000000" || tracks[0].Excess != "0.000000000000" {
		t.Fatalf("paired return: %+v", tracks[0])
	}
	if tracks[0].PathVersion != 1 || tracks[0].MFEBar != nil || tracks[0].MAEBar != nil || tracks[0].ReversalAt != nil || tracks[0].ReversalDirection != "" {
		t.Fatalf("partial tracks must not claim extrema or reversals: %+v", tracks[0])
	}
	if err := store.SaveStrategyFeedback(ctx, signalID, SignalFeedback{Verdict: "false_positive", Note: "isolated fixture", UpdatedAt: from + 8*minute}); err != nil {
		t.Fatal(err)
	}
	feedback, err := store.StrategyFeedback(ctx, signalID)
	if err != nil || feedback.Verdict != "false_positive" {
		t.Fatalf("feedback: %+v %v", feedback, err)
	}
	summary, err := store.StrategyReview(ctx, time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range summary {
		if item.Horizon == 5*minute && item.Mode == "strict" {
			found = item.Total == 1 && item.Partial == 1 && item.BenchmarkCount == 1 && item.FalsePositive == 1
		}
	}
	if !found {
		t.Fatalf("review: %+v", summary)
	}
}
