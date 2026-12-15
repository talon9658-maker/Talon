package storage

import (
	"context"
	"path/filepath"
	"strconv"
	"talon/internal/market"
	"talon/internal/notify"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestExternalDeliveryRetryAndCrashDoNotRedirectJob(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().Truncate(time.Minute)
	stamp := now.UnixMilli()
	asset := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{asset}, now); err != nil {
		t.Fatal(err)
	}
	first := []ExternalTarget{{"webhook", "original"}, {"feishu", "feishu"}}
	store.ConfigureExternalTargets(first)
	tree := strategy.Templates()[5].Tree
	rule, err := store.ChangeStrategy(ctx, 0, RuleChange{Name: "external case", Tree: &tree}, stamp)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := strconv.ParseInt(rule.ID, 10, 64)
	rule, err = store.ChangeStrategy(ctx, id, RuleChange{State: "enabled", Revision: rule.Revision}, stamp)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", stamp, stamp, 60000, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
		t.Fatal(err)
	}
	if queues, err := store.QueueStatus(ctx, now); err != nil || queues != (QueueStatus{StationPending: 1, ExternalPending: 2}) {
		t.Fatalf("initial queue counts: %+v %v", queues, err)
	}
	job, err := store.ClaimExternal(ctx, stamp, first)
	if err != nil || job.Profile != "original" || job.Attempts != 1 || job.Message.ID == "" {
		t.Fatalf("claim %+v %v", job, err)
	}
	if queues, err := store.QueueStatus(ctx, now.Add(6*time.Minute)); err != nil || queues != (QueueStatus{StationPending: 1, ExternalPending: 1, ExternalSending: 1, TrackingDue: 1}) {
		t.Fatalf("queue counts with a claimed job and due tracking: %+v %v", queues, err)
	}
	if err := store.FinishExternal(ctx, job, notify.Result{Status: "retry", Reason: "rate_limited", RetryAt: now.Add(time.Minute)}, now); err != nil {
		t.Fatal(err)
	}
	second, err := store.ClaimExternal(ctx, stamp, first)
	if err != nil || second.Profile != "feishu" {
		t.Fatalf("retry skipped other channel: %+v %v", second, err)
	}
	if err := store.RecoverExternal(ctx); err != nil {
		t.Fatal(err)
	}
	result, err := store.ClaimExternal(ctx, stamp+60000, []ExternalTarget{{"webhook", "different"}, {"feishu", "feishu"}})
	if err != nil || result.ID != 0 {
		t.Fatalf("redirected existing job %+v %v", result, err)
	}
	rows, err := store.ExternalStatuses(ctx, job.SignalID)
	if err != nil || len(rows) != 2 || rows[0].Status != "uncertain" || rows[1].Status != "unconfigured" {
		t.Fatalf("delivery history %+v %v", rows, err)
	}
	if queues, err := store.QueueStatus(ctx, now.Add(time.Hour)); err != nil || queues != (QueueStatus{TrackingDue: 2}) {
		t.Fatalf("expired and terminal notifications should not count: %+v %v", queues, err)
	}
}
