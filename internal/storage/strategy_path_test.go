package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/strategy"
)

func TestStrategyPathUpgradeKeepsLegacyEvidenceUnknown(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	path := filepath.Join(source, "talon.db")
	legacy, err := sql.Open("sqlite", sqliteURI(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = legacy.Close() })
	if err := migrate(ctx, legacy, migrationPrefix(t, "migrations/030_news_monitor_requests.sql")); err != nil {
		t.Fatal(err)
	}
	store := &Store{db: legacy, dataDir: source}
	stamp := time.Now().Truncate(time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(stamp)); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[5].Tree
	tree.ConfirmWindows = 1
	if _, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "旧版信号", Tree: &tree}, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO strategy_signal(rule_id,version,instrument_id,cutoff_at,evaluated_at,mode,evidence,recovered_at) VALUES(1,1,1,?,?,'observation','{"truth":"TRUE"}',?)`, stamp, stamp+20000, stamp+80000); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO strategy_track VALUES(1,300000,?);
		INSERT INTO strategy_track_result VALUES(1,300000,?,'covered','100','101','0.01','0.02','-0.01',4,4,'','')`, stamp+300000, stamp+360000); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO strategy_feedback VALUES(1,'false_positive','旧版标记',?)`, stamp+370000); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO strategy_alert(signal_id,created_at,acknowledged_at) VALUES(1,?,?)`, stamp+21000, stamp+22000); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	before := databaseSHA(t, path)
	recovery, err := CreatePreUpgradeBackup(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "upgraded")
	if err := RestoreBackup(ctx, recovery, destination); err != nil {
		t.Fatal(err)
	}
	upgraded, err := OpenCurrent(ctx, filepath.Join(destination, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	tracks, err := upgraded.StrategyTracks(ctx, 1)
	if err != nil || len(tracks) != 1 || tracks[0].PathVersion != 0 || tracks[0].Return != "0.01" || tracks[0].ReversalAt != nil || tracks[0].MFEBar != nil {
		t.Fatalf("legacy result became path evidence: %+v, %v", tracks, err)
	}
	signals, err := upgraded.StrategySignals(ctx, stamp+400000)
	if err != nil || len(signals) != 1 || signals[0].RecoveredAt == nil || *signals[0].RecoveredAt != stamp+80000 || signals[0].RecoveredCutoff != nil || signals[0].RecoveryEvidence != nil {
		t.Fatalf("legacy recovery became detailed evidence: %+v, %v", signals, err)
	}
	if feedback, err := upgraded.StrategyFeedback(ctx, 1); err != nil || feedback.Verdict != "false_positive" || feedback.Note != "旧版标记" || feedback.UpdatedAt != stamp+370000 {
		t.Fatalf("migration lost legacy feedback: %+v, %v", feedback, err)
	}
	if alerts, err := upgraded.StrategyAlertPage(ctx, 0, 2); err != nil || len(alerts) != 1 || alerts[0].AcknowledgedAt == nil || *alerts[0].AcknowledgedAt != stamp+22000 || alerts[0].Revision != 0 || alerts[0].ConditionState != "recovered" || alerts[0].ResolvedAt != nil || alerts[0].MutedUntil != nil {
		t.Fatalf("migration changed legacy alert state: %+v, %v", alerts, err)
	}
	if actions, err := upgraded.StrategyAlertActions(ctx, 1, 0, 10); err != nil || len(actions) != 1 || actions[0].Action != "ack" || actions[0].Revision != 0 || actions[0].OccurredAt == nil || *actions[0].OccurredAt != stamp+22000 {
		t.Fatalf("migration did not preserve legacy acknowledgement history: %+v, %v", actions, err)
	}
	if databaseSHA(t, path) != before {
		t.Fatal("migration changed the old database")
	}
	if opened, err := OpenCurrent(ctx, path); !errors.Is(err, ErrUpgradeRequired) {
		if opened != nil {
			opened.Close()
		}
		t.Fatalf("old schema should still require upgrade: %v", err)
	}
}

func TestStrategyTrackFreezesFirstExtremaAndCloseReversal(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	const minute = int64(60000)
	from := time.Now().Truncate(time.Minute).Add(-time.Hour).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(from)); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[5].Tree
	tree.ConfirmWindows = 1
	rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "观察路径", Tree: &tree}, from)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := strconv.ParseInt(rule.ID, 10, 64)
	rule, err = store.ChangeStrategy(ctx, id, RuleChange{Revision: rule.Revision, State: "observation"}, from)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", from, from+20000, minute, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
		t.Fatal(err)
	}
	var bars []market.Bar
	for index, values := range [][3]string{
		{"100", "100", "100"}, {"140", "50", "130"}, {"110", "96", "105"}, {"110", "95", "100"}, {"102", "95", "97"}, {"104", "96", "103"},
	} {
		stamp := from + (int64(index)-1)*minute
		bars = append(bars, market.Bar{OpenAt: stamp, AvailableAt: stamp + minute, Open: "100", High: values[0], Low: values[1], Close: values[2], BaseVolume: "10", QuoteVolume: "1000", Closed: true})
	}
	if err := store.SaveBars(ctx, 1, minute, bars); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.DueTracks(ctx, from+5*minute, 1)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks: %+v, %v", tasks, err)
	}
	task := tasks[0]
	if err := store.FinishTrack(ctx, task, task.Due+minute); err != nil {
		t.Fatal(err)
	}
	revision := bars[2]
	revision.High, revision.AvailableAt = "150", task.Due+2*minute
	if err := store.SaveBars(ctx, 1, minute, []market.Bar{revision}); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishTrack(ctx, task, revision.AvailableAt); err != nil {
		t.Fatal(err)
	}
	tracks, err := store.StrategyTracks(ctx, task.Signal)
	if err != nil || len(tracks) != 7 {
		t.Fatalf("tracks: %+v, %v", tracks, err)
	}
	result := tracks[0]
	if result.Status != "covered" || result.PathVersion != 1 || result.MFE != "0.100000000000" || result.MAE != "-0.050000000000" || result.MFEBar == nil || *result.MFEBar != from+minute || result.MAEBar == nil || *result.MAEBar != from+2*minute {
		t.Fatalf("first eligible bar and tied extrema: %+v", result)
	}
	if result.ReversalAt == nil || *result.ReversalAt != from+4*minute || result.ReversalDirection != "below" || result.MeasuredAt == nil || *result.MeasuredAt != task.Due+minute {
		t.Fatalf("reversal after neutral close, frozen against later revisions: %+v", result)
	}
}
