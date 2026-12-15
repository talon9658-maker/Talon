package app

import (
	"context"
	"strconv"
	"talon/internal/market"
	"talon/internal/strategy"
	"testing"
	"time"
)

func TestS015UsesVisibleHistoryAndExactThreshold(t *testing.T) {
	instance, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	ctx := context.Background()
	cutoff := time.Now().Add(-time.Hour).Truncate(15 * time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := instance.store.SaveCatalog(ctx, "binance", market.Perpetual, []market.Listing{listing}, time.UnixMilli(cutoff)); err != nil {
		t.Fatal(err)
	}
	const instrument = 1
	point := market.OIPoint{ObservedAt: cutoff, AvailableAt: cutoff + 2000, Quantity: "106"}
	base := market.OIPoint{ObservedAt: cutoff - market.OIStep, AvailableAt: cutoff - 1000, Quantity: "100"}
	if err := instance.store.SaveOIHistory(ctx, instrument, []market.OIPoint{base, point}, 0); err != nil {
		t.Fatal(err)
	}
	template := strategy.Templates()[4]
	if template.ID != "S015" {
		t.Fatal(template.ID)
	}
	evaluate := func(asOf int64, want strategy.Truth) {
		t.Helper()
		rows, err := previewStrategy(ctx, instance.store, template.Tree, []string{strconv.Itoa(instrument)}, asOf)
		if err != nil || len(rows) != 1 || rows[0].Evidence.Truth != want {
			t.Fatalf("asOf %d expected %s: %+v %v", asOf, want, rows, err)
		}
	}
	evaluate(cutoff+1000, strategy.Unknown)
	evaluate(cutoff+2000, strategy.Unknown)
	seed := make([]market.OIPoint, 0, market.OIBaseline)
	for index := int64(2); index <= int64(market.OIBaseline+1); index++ {
		seed = append(seed, market.OIPoint{ObservedAt: cutoff - index*market.OIStep, AvailableAt: cutoff + 3000, Quantity: "100"})
	}
	if err := instance.store.SaveOIHistory(ctx, instrument, seed, 0); err != nil {
		t.Fatal(err)
	}
	evaluate(cutoff+2000, strategy.Unknown)
	evaluate(cutoff+3000, strategy.True)
	point.AvailableAt, point.Quantity = cutoff+4000, "105"
	if err := instance.store.SaveOIHistory(ctx, instrument, []market.OIPoint{point}, 0); err != nil {
		t.Fatal(err)
	}
	evaluate(cutoff+3000, strategy.True)
	evaluate(cutoff+4000, strategy.False)
}
