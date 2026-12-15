package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestBarBackfillJobPersistsCursorAndReportsMissingBuckets(t *testing.T) {
	ctx := t.Context()
	database := filepath.Join(t.TempDir(), "talon.db")
	store, err := storage.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now()
	const step int64 = 60000
	from := now.Truncate(time.Minute).Add(-12 * time.Hour).UnixMilli()
	to := from + 501*step
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(from)); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerBarBackfillJobs(mux, store, true)
	call := func(method, path, body, key string, status int) storage.BarBackfillJob {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Idempotency-Key", key)
		mux.ServeHTTP(recorder, request)
		if recorder.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, recorder.Code, status, recorder.Body)
		}
		var payload struct{ Data storage.BarBackfillJob }
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Data
	}
	jobBody := func(end int64) string {
		return fmt.Sprintf(`{"kind":"bar_backfill","instrument_id":"1","interval":"1m","from":%d,"to":%d}`, from, end)
	}
	job := call(http.MethodPost, "/api/v1/jobs", jobBody(to), "backfill:first", 202)
	if job.State != "queued" || job.Next != from || job.ID == "" {
		t.Fatalf("new job: %+v", job)
	}
	if retry := call(http.MethodPost, "/api/v1/jobs", jobBody(to), "backfill:first", 202); retry.ID != job.ID {
		t.Fatalf("replay enqueued another job: %+v", retry)
	}
	call(http.MethodPost, "/api/v1/jobs", jobBody(to-step), "backfill:first", 409)
	call(http.MethodPost, "/api/v1/jobs", jobBody(to), "", 400)
	call(http.MethodPost, "/api/v1/jobs", jobBody(now.Truncate(time.Minute).Add(time.Minute).UnixMilli()), "future", 422)
	path := "/api/v1/jobs/" + job.ID
	upstreamCalls := 0
	client := &http.Client{Transport: barTestTransport(func(r *http.Request) (*http.Response, error) {
		upstreamCalls++
		query := r.URL.Query()
		if r.URL.Hostname() != "data-api.binance.vision" || query.Get("symbol") != "BTCUSDT" || query.Get("interval") != "1m" {
			t.Fatalf("unexpected upstream: %s", r.URL)
		}
		start, _ := strconv.ParseInt(query.Get("startTime"), 10, 64)
		limit, _ := strconv.Atoi(query.Get("limit"))
		rows := []json.RawMessage{}
		switch upstreamCalls {
		case 1:
			if start != from || limit != 500 || query.Get("endTime") != strconv.FormatInt(from+500*step-1, 10) {
				t.Fatalf("invalid first page: %s", r.URL)
			}
			for offset := range 499 {
				openAt := start + int64(offset)*step
				rows = append(rows, json.RawMessage(fmt.Sprintf(`[%d,"10","12","9","11","2",%d,"22"]`, openAt, openAt+step-1)))
			}
		case 2:
			if start != from+500*step || limit != 1 {
				t.Fatalf("resume refetched a committed page: %s", r.URL)
			}
			rows = append(rows, json.RawMessage(fmt.Sprintf(`[%d,"10","12","9","11","2",%d,"22"]`, start, start+step-1)))
		default:
			t.Fatalf("unexpected call %d", upstreamCalls)
		}
		body, err := json.Marshal(rows)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, err
	})}
	allow := func(context.Context) (bool, error) { return true, nil }
	deny := func(context.Context) (bool, error) { return false, nil }
	if err := processBarBackfillJob(ctx, store, client, now, deny); err != nil {
		t.Fatal(err)
	}
	if held := call(http.MethodGet, path, "", "", 200); held.State != "queued" || held.ErrorCode != "history_paused" || held.Failures != 0 || upstreamCalls != 0 {
		t.Fatalf("paused job fetched upstream or used retry allowance: %+v", held)
	}
	if err := processBarBackfillJob(ctx, store, client, now.Add(time.Minute), allow); err != nil {
		t.Fatal(err)
	}
	if page := call(http.MethodGet, path, "", "", 200); page.Next != from+500*step || page.State != "queued" || page.Missing != 1 {
		t.Fatalf("job failed to checkpoint partial page: %+v", page)
	}
	if _, err := store.ClaimBarBackfill(ctx, now.Add(2*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.OpenCurrent(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecoverBarBackfills(ctx); err != nil {
		t.Fatal(err)
	}
	mux = http.NewServeMux()
	registerBarBackfillJobs(mux, store, true)
	if err := processBarBackfillJob(ctx, store, client, now.Add(3*time.Minute), allow); err != nil {
		t.Fatal(err)
	}
	if final := call(http.MethodGet, path, "", "", 200); final.State != "partial" || final.Missing != 1 || final.Next != to || upstreamCalls != 2 {
		t.Fatalf("resumed job reported inaccurate coverage: %+v", final)
	}
	cancel := call(http.MethodPost, "/api/v1/jobs", jobBody(to), "cancel", 202)
	if canceled := call(http.MethodPost, "/api/v1/jobs/"+cancel.ID+"/cancel", "", "", 200); canceled.State != "canceled" {
		t.Fatalf("cancel status: %+v", canceled)
	}
	gapFrom := from + 499*step
	inFlight := call(http.MethodPost, "/api/v1/jobs", fmt.Sprintf(`{"kind":"bar_backfill","instrument_id":"1","interval":"1m","from":%d,"to":%d}`, gapFrom, gapFrom+step), "cancel-inflight", 202)
	lateResponse := &http.Client{Transport: barTestTransport(func(*http.Request) (*http.Response, error) {
		call(http.MethodPost, "/api/v1/jobs/"+inFlight.ID+"/cancel", "", "", 200)
		body := fmt.Sprintf(`[[%d,"10","12","9","11","2",%d,"22"]]`, gapFrom, gapFrom+step-1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	if err := processBarBackfillJob(ctx, store, lateResponse, now.Add(4*time.Minute), allow); err != nil {
		t.Fatal(err)
	}
	if rows, err := store.Bars(ctx, 1, step, gapFrom, gapFrom+step); err != nil || len(rows) != 0 {
		t.Fatalf("canceled in-flight request wrote bars: %+v %v", rows, err)
	}
	limited := call(http.MethodPost, "/api/v1/jobs", jobBody(to), "limited", 202)
	limitClient := &http.Client{Transport: barTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"120"}}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	attemptAt := time.Now()
	if err := processBarBackfillJob(ctx, store, limitClient, attemptAt, allow); err != nil {
		t.Fatal(err)
	}
	if deferred := call(http.MethodGet, "/api/v1/jobs/"+limited.ID, "", "", 200); deferred.State != "queued" || deferred.Failures != 1 || deferred.RetryAt < attemptAt.Add(2*time.Minute).UnixMilli() || deferred.Next != from {
		t.Fatalf("job ignored upstream backoff: %+v", deferred)
	}
	call(http.MethodPost, "/api/v1/jobs", jobBody(to), "another-spot-job", 202)
	if _, err := store.ClaimBarBackfill(ctx, attemptAt.Add(time.Minute).UnixMilli()); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("a queued job bypassed the market-wide source delay: %v", err)
	}
	call(http.MethodGet, "/api/v1/jobs/999", "", "", 404)
}
