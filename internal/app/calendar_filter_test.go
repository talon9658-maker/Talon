package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/news"
	"talon/internal/storage"
)

func TestCalendarFiltersOnlyTheVisibleRevision(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().UTC().Truncate(time.Minute)
	known := now.Add(-time.Hour).UnixMilli()
	changed := now.Add(-30 * time.Minute).UnixMilli()
	due := now.Add(time.Hour).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	entry := news.CalendarEntry{Key: "fixture", Title: "事件", Category: "macro", TimeZone: "UTC", LocalDate: time.UnixMilli(due).UTC().Format("2006-01-02"), ScheduledAt: due, Importance: 2, AssetID: "1"}
	if _, err := store.SaveCalendarManual(ctx, entry, 0, known); err != nil {
		t.Fatal(err)
	}
	entry.ScheduledAt += int64(time.Hour / time.Millisecond)
	entry.LocalDate = time.UnixMilli(entry.ScheduledAt).UTC().Format("2006-01-02")
	if _, err := store.SaveCalendarManual(ctx, entry, 1, changed); err != nil {
		t.Fatal(err)
	}
	entry.Key, entry.ScheduledAt = "date-only", 0
	if _, err := store.SaveCalendarManual(ctx, entry, 0, known); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerCalendar(mux, store)
	get := func(query string, status int) []storage.CalendarVersion {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/calendar?"+query, nil))
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", query, response.Code, status, response.Body)
		}
		var result struct{ Data []storage.CalendarVersion }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	window := fmt.Sprintf("asset_id=1&category=macro&from=%d&to=%d", due, due+1)
	if rows := get(fmt.Sprintf("%s&as_of=%d", window, known), 200); len(rows) != 1 || rows[0].Revision != 1 || rows[0].ScheduledAt != due {
		t.Fatalf("visible earlier schedule was not returned: %+v", rows)
	}
	if rows := get(fmt.Sprintf("%s&as_of=%d", window, changed), 200); len(rows) != 0 {
		t.Fatalf("old revision or date-only event leaked into window: %+v", rows)
	}
	if rows := get("asset_id=1&category=macro", 200); len(rows) != 2 {
		t.Fatalf("default calendar should retain date-only event: %+v", rows)
	}
	getDetail := func(path string, status int) storage.CalendarVersion {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/calendar/"+path, nil))
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", path, response.Code, status, response.Body)
		}
		var result struct {
			Data storage.CalendarVersion `json:"data"`
		}
		if status == http.StatusOK {
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result.Data
	}
	if detail := getDetail(fmt.Sprintf("manual/fixture?as_of=%d", known), 200); detail.Revision != 1 || detail.ScheduledAt != due {
		t.Fatalf("single-event lookup did not return the visible historical revision: %+v", detail)
	}
	if detail := getDetail(fmt.Sprintf("manual/fixture?as_of=%d", changed), 200); detail.Revision != 2 || detail.ScheduledAt != due+int64(time.Hour/time.Millisecond) {
		t.Fatalf("single-event lookup did not return the corrected revision: %+v", detail)
	}
	getDetail("unknown/fixture", 400)
	getDetail("manual/missing", 404)
	getDetail("manual/fixture?as_of=invalid", 400)
	get("from=100&to=100", 400)
	get("category=invalid", 400)
	get("asset_id=0", 400)
}
