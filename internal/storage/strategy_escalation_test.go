package storage

import (
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/notify"
	"talon/internal/strategy"
)

func TestStrategyEscalationDeliveryAndEvidence(t *testing.T) {
	for _, scenario := range []struct {
		name        string
		state       string
		firstStrong bool
		mute        bool
		batchP1     bool
	}{
		{name: "upgrade", state: "enabled"},
		{name: "initial P1", state: "enabled", firstStrong: true},
		{name: "P1 before P2 delivery", state: "enabled", batchP1: true},
		{name: "muted upgrade", state: "enabled", mute: true},
		{name: "observation", state: "observation"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "talon.db")
			store, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = store.Close() }()
			const minute = int64(60000)
			stamp := time.Now().Add(-time.Hour).Truncate(time.Minute).UnixMilli()
			listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
			if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(stamp)); err != nil {
				t.Fatal(err)
			}
			targets := []ExternalTarget{{Channel: "webhook", Profile: "fixture"}}
			store.ConfigureExternalTargets(targets)
			tree := strategy.Tree{Schema: 1, Scope: "spot", Clock: "close:1m", Mode: "strict", ConfirmWindows: 1, Root: strategy.Node{Indicator: "I01.return", Market: "spot", Window: "1m", Unit: "ratio", Compare: "gte", Value: "0.05"}}
			stronger := tree.Root
			stronger.Value = "0.10"
			tree.Escalation = &stronger
			rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "severity", Tree: &tree}, stamp)
			if err != nil {
				t.Fatal(err)
			}
			rule, err = store.ChangeStrategy(ctx, 1, RuleChange{Revision: rule.Revision, State: scenario.state}, stamp)
			if err != nil {
				t.Fatal(err)
			}
			record := func(offset int64, root, escalation strategy.Truth) {
				t.Helper()
				at := stamp + offset*minute
				if err := store.RecordStrategyEvaluationWithEscalation(ctx, rule, "1", at, at+20000, minute, strategy.Evidence{Truth: root}, nil, &strategy.Evidence{Truth: escalation, Node: "stronger"}); err != nil {
					t.Fatal(err)
				}
			}
			first := strategy.False
			if scenario.firstStrong {
				first = strategy.True
			}
			record(0, strategy.True, first)
			initialDispatchAt := stamp + 21000
			if scenario.batchP1 {
				record(1, strategy.True, strategy.True)
				initialDispatchAt = stamp + minute + 21000
			}
			if err := store.DeliverStrategyAlerts(ctx, initialDispatchAt); err != nil {
				t.Fatal(err)
			}
			if scenario.state == "enabled" {
				job, err := store.ClaimExternal(ctx, initialDispatchAt, targets)
				want := "P2"
				if scenario.firstStrong || scenario.batchP1 {
					want = "P1"
				}
				if err != nil || job.ID == 0 || job.Message.Severity != want {
					t.Fatalf("initial delivery: %+v %v", job, err)
				}
				if err := store.FinishExternal(ctx, job, notify.Result{Status: "delivered"}, time.UnixMilli(initialDispatchAt+1000)); err != nil {
					t.Fatal(err)
				}
				if err := store.AcknowledgeStrategyAlert(ctx, 1, initialDispatchAt+2000); err != nil {
					t.Fatal(err)
				}
				if scenario.mute {
					if _, err := store.ApplyStrategyAlertAction(ctx, 1, StrategyAlertAction{Action: "mute", Revision: 1, Until: stamp + 8*minute}, initialDispatchAt+3000); err != nil {
						t.Fatal(err)
					}
				}
			}
			// Unknown data and the first window following a gap cannot escalate an active signal.
			record(1, strategy.Unknown, strategy.True)
			record(2, strategy.True, strategy.True)
			before, err := store.StrategySignal(ctx, 1, stamp+3*minute)
			if err != nil || (before.Escalation != nil) != (scenario.firstStrong || scenario.batchP1) {
				t.Fatalf("unexpected gap escalation: %+v %v", before, err)
			}
			record(3, strategy.True, strategy.True)
			record(3, strategy.True, strategy.True)
			record(4, strategy.True, strategy.True)
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			store, err = OpenCurrent(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			store.ConfigureExternalTargets(targets)
			if err := store.DeliverStrategyAlerts(ctx, stamp+5*minute); err != nil {
				t.Fatal(err)
			}
			signals, err := store.StrategySignals(ctx, stamp+5*minute)
			wantCutoff := stamp + 3*minute
			if scenario.firstStrong {
				wantCutoff = stamp
			} else if scenario.batchP1 {
				wantCutoff = stamp + minute
			}
			if err != nil || len(signals) != 1 || signals[0].Severity != "P1" || signals[0].Escalation == nil || signals[0].Escalation.CutoffAt != wantCutoff {
				t.Fatalf("escalation evidence: %+v %v", signals, err)
			}
			past, err := store.StrategySignalAsOf(ctx, 1, stamp+25000)
			if err != nil || (past.Escalation != nil) != scenario.firstStrong {
				t.Fatalf("historical escalation leaked: %+v %v", past, err)
			}
			tracks, err := store.StrategyTracks(ctx, 1)
			if err != nil || len(tracks) != 7 {
				t.Fatalf("escalation duplicated tracking: %+v %v", tracks, err)
			}
			alerts, err := store.StrategyAlertPage(ctx, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			deliveries, err := store.ExternalStatuses(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			if scenario.state == "observation" {
				if len(alerts) != 0 || len(deliveries) != 0 {
					t.Fatalf("observation notified: %+v %+v", alerts, deliveries)
				}
				return
			}
			wantSeverity, wantDelivery, wantCount := "P1", "delivered", 2
			if scenario.firstStrong || scenario.batchP1 {
				wantCount = 1
			}
			if scenario.batchP1 {
				wantCount = 2
			}
			if scenario.mute {
				wantSeverity, wantDelivery = "P2", "muted"
			}
			if len(alerts) != 1 || alerts[0].Severity != wantSeverity || alerts[0].AcknowledgedAt == nil || signals[0].SeverityDelivery != wantDelivery || len(deliveries) != wantCount {
				t.Fatalf("notification state: %+v %+v %+v", alerts, deliveries, signals)
			}
			if !scenario.firstStrong && !scenario.mute && !scenario.batchP1 {
				job, err := store.ClaimExternal(ctx, stamp+5*minute, targets)
				if err != nil || job.Message.Severity != "P1" || job.Message.CutoffAt != wantCutoff || alerts[0].UpgradedAt == nil || alerts[0].Revision != 2 {
					t.Fatalf("upgrade delivery: %+v %+v %v", job, alerts, err)
				}
				actions, err := store.StrategyAlertActions(ctx, 1, 0, 10)
				if err != nil || len(actions) != 2 || actions[0].Action != "escalate" || actions[0].Revision != 2 || actions[0].OccurredAt == nil || *actions[0].OccurredAt != *alerts[0].UpgradedAt || actions[1].Action != "ack" {
					t.Fatalf("severity escalation was not recorded in alert history: %+v %v", actions, err)
				}
			} else if scenario.batchP1 {
				actions, err := store.StrategyAlertActions(ctx, 1, 0, 10)
				if err != nil || len(actions) != 1 || actions[0].Action != "ack" || alerts[0].UpgradedAt != nil || alerts[0].Revision != 1 || len(deliveries) != 2 || deliveries[0].Severity != "P2" || deliveries[0].Status != "muted" || deliveries[1].Severity != "P1" || deliveries[1].Status != "delivered" {
					t.Fatalf("queued initial P1 was recorded as a P2-to-P1 upgrade: actions=%+v alert=%+v deliveries=%+v err=%v", actions, alerts, deliveries, err)
				}
			} else if job, err := store.ClaimExternal(ctx, stamp+9*minute, targets); err != nil || job.ID != 0 {
				t.Fatalf("unexpected delivery after mute/initial P1: %+v %v", job, err)
			}
		})
	}
}
