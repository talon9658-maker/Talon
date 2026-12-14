package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
)

func TestBarsKeepCoverageAndIgnoreRetransmission(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.Now()); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 14, 23, 58, 0, 0, time.UTC).UnixMilli()
	const step = 60000
	ready := market.Bar{OpenAt: start, Open: "10", High: "12", Low: "9", Close: "11", BaseVolume: "2", QuoteVolume: "22", Closed: true, AvailableAt: start + step}
	preview := ready
	preview.OpenAt = start + 2*step
	preview.AvailableAt = preview.OpenAt + 2
	preview.Closed = false
	save := func(input ...market.Bar) {
		t.Helper()
		if err := store.SaveBars(ctx, 1, step, input); err != nil {
			t.Fatal(err)
		}
	}
	save(ready, preview)
	preview.Closed = true
	preview.AvailableAt = start + 3*step
	save(preview)
	preview.AvailableAt++
	save(ready, preview)
	preview.Closed = false
	preview.Close = "10"
	save(preview)
	rows, err := store.Bars(ctx, 1, step, start, start+3*step)
	if err != nil || len(rows) != 2 || rows[0].QuoteVolume != "22" || !rows[1].Closed || rows[1].Close != "11" || rows[1].AvailableAt != start+3*step {
		t.Fatalf("rows: %+v %v", rows, err)
	}
	gaps := market.MissingBars(rows, start, start+4*step, step, start+3*step)
	if len(gaps) != 1 || gaps[0] != (market.Gap{From: start + step, To: start + 2*step}) {
		t.Fatalf("gaps: %+v", gaps)
	}
	revision := ready
	revision.Close = "12"
	revision.AvailableAt = start + 4*step
	save(revision)
	for _, expected := range []struct {
		at    int64
		close string
	}{{start + 3*step, "11"}, {start + 4*step, "12"}} {
		rows, err := store.BarsAsOf(ctx, 1, step, start, start+step, expected.at)
		if err != nil || len(rows) != 1 || rows[0].Close != expected.close {
			t.Fatalf("point-in-time view: %+v %v", rows, err)
		}
	}
}
