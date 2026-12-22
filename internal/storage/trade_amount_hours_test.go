package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
)

func TestTradeAmountCheckpointIsAtomicVisibleAndRetainedAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	end := time.Now().Truncate(time.Hour).UnixMilli()
	const hour = int64(3600000)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, []market.Listing{listing}, time.UnixMilli(end-30*hour)); err != nil {
			t.Fatal(err)
		}
	}
	for offset := int64(30); offset > 0; offset-- {
		item := market.TradeAmountHour{OpenAt: end - offset*hour, Count: 300, Bins: map[int]int64{30: 300}}
		row := market.TradeMinute{OpenAt: item.OpenAt + hour - 60000, AvailableAt: item.OpenAt + hour + 1, Status: "OK"}
		if err := store.SaveTradeProgress(ctx, 1, row, &item); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	older, err := store.TradeAmountHistory(ctx, 1, end, end)
	if err != nil || len(older) != 23 {
		t.Fatalf("future publication leaked: %d, %v", len(older), err)
	}
	ready, err := store.TradeAmountHistory(ctx, 1, end, end+1)
	if err != nil || len(ready) != 24 || ready[0].OpenAt != end-24*hour || ready[23].Bins[30] != 300 {
		t.Fatalf("checkpoint read: %+v, %v", ready, err)
	}
	other, err := store.TradeAmountHistory(ctx, 2, end, end+1)
	if err != nil || len(other) != 0 {
		t.Fatalf("market data crossed instruments: %+v, %v", other, err)
	}
	bad := market.TradeAmountHour{OpenAt: end, Count: 300, Bins: map[int]int64{30: 301}}
	closing := market.TradeMinute{OpenAt: end + hour - 60000, AvailableAt: end + hour, Status: "OK"}
	if err := store.SaveTradeProgress(ctx, 1, closing, &bad); err == nil {
		t.Fatal("committed invalid checkpoint")
	}
	if rows, err := store.TradeMinutes(ctx, 1, closing.OpenAt, closing.OpenAt+60000, closing.AvailableAt); err != nil || len(rows) != 0 {
		t.Fatalf("failed checkpoint transaction kept minute: %+v, %v", rows, err)
	}
	var earliest int64
	if err := store.PruneTradeAmountHistory(ctx, time.UnixMilli(end)); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT MIN(open_at) FROM trade_amount_hour`).Scan(&earliest); err != nil || earliest != end-27*hour {
		t.Fatalf("checkpoint expiry %d, %v", earliest, err)
	}
}

func TestSamplingProgressExplainsMissingBaselineAndResetsSnapshot(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "sampling.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	end := time.Now().Truncate(time.Hour).UnixMilli()
	const hour = int64(3600000)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(end)); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int64{5, 3, 2, 1} {
		item := market.TradeAmountHour{OpenAt: end - offset*hour, Count: 300, Bins: map[int]int64{30: 300}}
		minute := market.TradeMinute{OpenAt: item.OpenAt + hour - 60000, AvailableAt: item.OpenAt + hour + 1, Status: "OK"}
		if err := store.SaveTradeProgress(ctx, 1, minute, &item); err != nil {
			t.Fatal(err)
		}
	}
	var spot market.SpotRadar
	for range 2 {
		if err := store.SamplingProgress(ctx, 1, end+1, &spot); err != nil {
			t.Fatal(err)
		}
		if spot.BaselineHours != 3 || spot.BaselineWindowHours != 4 || spot.BaselineGapHour != end-4*hour || spot.BaselineTrades != 900 {
			t.Fatalf("incorrect sampling diagnosis: %+v", spot)
		}
	}
	if err := store.SamplingProgress(ctx, 1, end, &spot); err != nil {
		t.Fatal(err)
	}
	if spot.BaselineHours != 0 || spot.BaselineGapHour != end-hour {
		t.Fatalf("unpublished hour counted: %+v", spot)
	}
}
