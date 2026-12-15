package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"talon/internal/market"
	"talon/internal/storage"
	"testing"
	"time"
)

func TestRadarIntensityUsesClosedVisibleHistory(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hour := time.Hour.Milliseconds()
	end := time.Now().Truncate(time.Hour).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, []market.Listing{listing}, time.UnixMilli(end)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetMonitorLock(ctx, 1, 3, end); err != nil {
		t.Fatal(err)
	}
	bars := make([]market.Bar, 651)
	points := make([]market.OIPoint, 651)
	for index := range bars {
		opened := end - int64(len(bars)-index)*hour
		bars[index] = market.Bar{OpenAt: opened, Open: "100", High: "110", Low: "90", Close: "100", BaseVolume: "1", QuoteVolume: "100", Closed: true, AvailableAt: opened + hour}
		points[index] = market.OIPoint{ObservedAt: opened + hour, AvailableAt: opened + hour, Quantity: "100"}
	}
	if err := store.SaveBars(ctx, 1, hour, bars); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveOIHistory(ctx, 2, points, 0); err != nil {
		t.Fatal(err)
	}
	last := bars[len(bars)-1]
	last.Close, last.AvailableAt = "90", end+2000
	if err := store.SaveBars(ctx, 1, hour, []market.Bar{last}); err != nil {
		t.Fatal(err)
	}
	oilast := market.OIPoint{ObservedAt: end, AvailableAt: end + 3000, Quantity: "90"}
	if err := store.SaveOIHistory(ctx, 2, []market.OIPoint{oilast}, 0); err != nil {
		t.Fatal(err)
	}
	depth := market.NewDepthCache()
	for _, sample := range []struct {
		asOf    int64
		value   string
		winners string
	}{
		{end + 1000, `"value":50`, `"winners":["absolute_return","quote_volume","absolute_oi_change"]`},
		{end + 2000, `"value":100`, `"winners":["absolute_return"]`},
		{end + 3000, `"value":100`, `"winners":["absolute_return","absolute_oi_change"]`},
		{end + hour, `"value":null`, `"winners":[]`},
	} {
		view, err := computeRadar(ctx, store, depth, time.UnixMilli(sample.asOf))
		if err != nil || len(view.Rows) != 1 {
			t.Fatalf("radar at %d: %+v, %v", sample.asOf, view, err)
		}
		recorder := httptest.NewRecorder()
		writeJSON(recorder, http.StatusOK, view)
		body := recorder.Body.String()
		if !strings.Contains(body, `"intensity":{`+sample.value+`,`) || !strings.Contains(body, sample.winners) {
			t.Fatalf("radar at %d: %s", sample.asOf, body)
		}
		coverage := `"intensity_coverage":1`
		if sample.asOf == end+hour {
			coverage = `"intensity_coverage":0`
		}
		if !strings.Contains(body, coverage) {
			t.Fatalf("coverage at %d: %s", sample.asOf, body)
		}
	}
}
