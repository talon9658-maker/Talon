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
	"talon/internal/strategy"
)

func TestStrategyTrackBackfillIsSeparateAndIdempotent(t *testing.T) {
	ctx := t.Context()
	database := filepath.Join(t.TempDir(), "talon.db")
	store, err := storage.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	minute := time.Minute.Milliseconds()
	cutoff := time.Now().Truncate(time.Minute).Add(-time.Hour).UnixMilli()
	due := cutoff + 5*minute
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(cutoff)); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[0].Tree
	rule, err := store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "历史补算隔离", Tree: &tree}, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	rule, err = store.ChangeStrategy(ctx, 1, storage.RuleChange{Revision: rule.Revision, State: "observation"}, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStrategyEvaluation(ctx, rule, "1", cutoff, cutoff+20000, minute, strategy.Evidence{Truth: strategy.True}, nil); err != nil {
		t.Fatal(err)
	}
	bar := func(open, available int64, close string) market.Bar {
		return market.Bar{OpenAt: open, AvailableAt: available, Closed: true, Open: "100", High: "130", Low: "90", Close: close, BaseVolume: "1", QuoteVolume: "100"}
	}
	if err := store.SaveBars(ctx, 1, minute, []market.Bar{bar(cutoff-minute, cutoff, "100"), bar(due-minute, due, "110"), bar(due-minute, due+2*minute, "120")}); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.DueTracksWithGrace(ctx, due+minute, 1)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("due track: %+v %v", tasks, err)
	}
	if err := store.FinishTrack(ctx, tasks[0], due+minute); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerStrategy(mux, store)
	call := func(method, path, body string, status int, output any) {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body)))
		if response.Code != status {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, response.Code, status, response.Body)
		}
		if output != nil {
			if err := json.Unmarshal(response.Body.Bytes(), output); err != nil {
				t.Fatal(err)
			}
		}
	}
	const path = "strategy-signals/1/track-backfills"
	input := func(asOf int64) string { return fmt.Sprintf(`{"horizon_ms":300000,"as_of":%d}`, asOf) }
	var created, replayed struct{ Data storage.TrackBackfill }
	call(http.MethodPost, path, input(due), 422, nil)
	call(http.MethodPost, path, input(due+minute), 201, &created)
	call(http.MethodPost, path, input(due+minute), 200, &replayed)
	if created.Data.ID == "" || created.Data.ID != replayed.Data.ID || replayed.Data.Result.Return != "0.100000000000" {
		t.Fatalf("same request must reuse result: %+v %+v", created, replayed)
	}
	call(http.MethodPost, path, input(due+3*minute), 201, &created)
	if created.Data.Result.Return != "0.200000000000" || created.Data.ID == replayed.Data.ID {
		t.Fatalf("late correction missing from later research: %+v", created)
	}
	var page struct {
		Data []storage.TrackBackfill `json:"data"`
		Next string                  `json:"next_cursor"`
	}
	call(http.MethodGet, path+"?limit=1", "", 200, &page)
	if len(page.Data) != 1 || page.Data[0].ID != created.Data.ID || page.Next != created.Data.ID {
		t.Fatalf("backfill history: %+v", page)
	}
	call(http.MethodGet, path+"?limit=1&cursor="+page.Next, "", 200, &page)
	if len(page.Data) != 1 || page.Data[0].ID != replayed.Data.ID || page.Next != "" {
		t.Fatalf("second backfill page: %+v", page)
	}
	var review struct {
		Data   []storage.StrategyReview `json:"data"`
		Origin string                   `json:"origin"`
	}
	call(http.MethodGet, "strategy-review?origin=backfill", "", 200, &review)
	if review.Origin != "backfill" || len(review.Data) != 1 || review.Data[0].Total != 1 || review.Data[0].ReturnCount != 1 || review.Data[0].AvgReturn == nil || *review.Data[0].AvgReturn != .2 {
		t.Fatalf("backfill review mixed attempts or origins: %+v", review)
	}
	call(http.MethodGet, fmt.Sprintf("strategy-review?origin=backfill&as_of=%d", replayed.Data.CreatedAt-1), "", 200, &review)
	if len(review.Data) != 0 {
		t.Fatalf("backfill result leaked before creation: %+v", review)
	}
	call(http.MethodGet, "strategy-review", "", 200, &review)
	if review.Origin != "live" || len(review.Data) != 7 || review.Data[0].AvgReturn == nil || *review.Data[0].AvgReturn != .1 {
		t.Fatalf("live review was rewritten: %+v", review)
	}
	if _, err := store.SetResearchPaused(ctx, true, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPost, path, input(due+4*minute), 503, nil)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.OpenCurrent(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	mux = http.NewServeMux()
	registerStrategy(mux, store)
	call(http.MethodGet, path, "", 200, &page)
	if len(page.Data) != 2 || page.Data[0].ID != created.Data.ID || page.Data[1].ID != replayed.Data.ID {
		t.Fatalf("backfill history after pause and restart: %+v", page)
	}
}
