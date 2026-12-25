package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

const testDepthHeader = "venue,market,symbol,observed_at_ms,covered,bid_1pct_usdt\n"

func TestDepthHistoryImportFillsOnlyMissingClosedHours(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	now := time.Now()
	hour := now.Truncate(time.Hour).Add(-3 * time.Hour)
	listing := market.Listing{AssetKey: "binance:HOME", Ticker: "HOME", Symbol: "HOMEUSDT", Status: "TRADING", Tick: "0.0001", Step: "1", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, []market.Listing{listing}, now); err != nil {
			t.Fatal(err)
		}
	}
	live := 0.9
	if err := store.SaveRadarStats(ctx, 1, hour.UnixMilli(), storage.RadarStats{BidDrop: &live}); err != nil {
		t.Fatal(err)
	}
	var csv strings.Builder
	csv.WriteString("\uFEFF" + testDepthHeader)
	for _, start := range []time.Time{hour, hour.Add(time.Hour)} {
		for offset := time.Duration(0); offset <= 5*time.Minute; offset += 15 * time.Second {
			amount := 100
			if offset >= 285*time.Second {
				amount = 75
			}
			fmt.Fprintf(&csv, "binance,SPOT,HOMEUSDT,%d,true,%d\n", start.Add(offset).UnixMilli(), amount)
		}
	}
	mux := http.NewServeMux()
	registerDepthHistory(mux, store)
	call := func(id, body string, want int) map[string]int {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/depth/history/import?instrument_id="+id+"&source=historical-export", strings.NewReader(body))
		r.Header.Set("Content-Type", "text/csv; charset=utf-8")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status %d, want %d: %s", w.Code, want, w.Body.String())
		}
		result := map[string]int{}
		if want == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	call("2", csv.String(), http.StatusNotFound)
	call("1", csv.String()+"binance,USDT_PERP,HOMEUSDT,1,true,100\n", http.StatusBadRequest)
	before := time.Now().Add(-time.Millisecond).UnixMilli()
	result := call("1", csv.String(), http.StatusOK)
	if result["valid_hours"] != 2 || result["added_hours"] != 1 || result["covered_hours"] != 2 || result["minimum_hours"] != 648 {
		t.Fatalf("unexpected import result %v", result)
	}
	if result := call("1", csv.String(), http.StatusOK); result["added_hours"] != 0 || result["covered_hours"] != 2 {
		t.Fatalf("repeat import changed coverage: %v", result)
	}
	old, err := store.RadarStats(ctx, 1, before)
	if err != nil || len(old["bid_drop"]) != 1 || old["bid_drop"][0] != live {
		t.Fatalf("historical as-of mismatch: %+v %v", old, err)
	}
	current, err := store.RadarStats(ctx, 1, time.Now().UnixMilli())
	if err != nil || len(current["bid_drop"]) != 2 || current["bid_drop"][0] != 0.25 || current["bid_drop"][1] != live {
		t.Fatalf("imported statistic mismatch: %+v %v", current, err)
	}
}

func TestDepthHistoryDoesNotBridgeGapsOrUncoveredSamples(t *testing.T) {
	now := time.Date(2026, time.December, 25, 14, 0, 0, 0, time.UTC)
	start := now.Add(-time.Hour)
	for _, breakCoverage := range []bool{false, true} {
		var csv strings.Builder
		csv.WriteString(testDepthHeader)
		for offset := time.Duration(0); offset <= 8*time.Minute; offset += 10 * time.Second {
			if offset == 4*time.Minute {
				if breakCoverage {
					fmt.Fprintf(&csv, "binance,SPOT,HOMEUSDT,%d,false,\n", start.Add(offset).UnixMilli())
				}
				continue
			}
			fmt.Fprintf(&csv, "binance,SPOT,HOMEUSDT,%d,true,100\n", start.Add(offset).UnixMilli())
		}
		if rows, err := readDepthHistory(strings.NewReader(csv.String()), "HOMEUSDT", now); err != nil || len(rows) != 0 {
			t.Fatalf("accepted discontinuous window: %+v %v", rows, err)
		}
	}
}
