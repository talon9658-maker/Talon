package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talon/internal/exchange/binance"
	"talon/internal/ingest"
	"talon/internal/market"
	"talon/internal/storage"
)

func TestTradeReplayUsesVerifiedArchivesAndPersistsProgress(t *testing.T) {
	ctx := t.Context()
	database, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	now := time.Now()
	from, to := replayRange(now)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := database.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	control := ingest.NewMarketControl(true, map[market.Kind]bool{market.Spot: true, market.Perpetual: true})
	mux := http.NewServeMux()
	registerTradeReplayJobs(mux, database, true, control)
	call := func(method, endpoint, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(method, endpoint, strings.NewReader(body)))
		if response.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, endpoint, response.Code, status, response.Body.String())
		}
		return response
	}
	request := fmt.Sprintf(`{"instrument_id":"1","to":%d}`, to)
	control.Set(market.Spot, false)
	call(http.MethodPost, "/api/v1/jobs/trade-replay", request, 503)
	control.Set(market.Spot, true)
	first := call(http.MethodPost, "/api/v1/jobs/trade-replay", request, 202)
	second := call(http.MethodPost, "/api/v1/jobs/trade-replay", request, 202)
	if first.Body.String() != second.Body.String() {
		t.Fatal("duplicate request created another job")
	}

	archives := map[string][]byte{}
	for index, date := range []int64{from - storage.TradeReplayDay, from, from + storage.TradeReplayDay} {
		name := "BTCUSDT-aggTrades-" + time.UnixMilli(date).UTC().Format(time.DateOnly)
		archives[name+".zip"] = replayZIP(t, name, date, int64(index)*240, index == 2)
	}
	var downloads []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(r.URL.Path)
		zipName := strings.TrimSuffix(name, ".CHECKSUM")
		archive, ok := archives[zipName]
		if !ok {
			w.WriteHeader(404)
			return
		}
		if zipName != name {
			fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(archive), zipName)
			return
		}
		downloads = append(downloads, name)
		_, _ = w.Write(archive)
	}))
	defer server.Close()
	source := binance.TradeArchive{HTTP: server.Client(), BaseURL: server.URL}
	for range 3 {
		if err := processTradeReplayDay(ctx, database, control, source); err != nil {
			t.Fatal(err)
		}
	}
	response := call(http.MethodGet, "/api/v1/jobs", "", 200)
	var results struct{ Trades []storage.TradeReplayJob }
	if err := json.Unmarshal(response.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results.Trades) != 1 || len(downloads) != 3 {
		t.Fatalf("wrong job list or archive downloads: %+v, %v", results.Trades, downloads)
	}
	job := results.Trades[0]
	if job.Symbol != "BTCUSDT" || job.Next != from+3*storage.TradeReplayDay || job.Profile != 47 || job.Flow != 47 || job.Missing != 25 || job.ErrorCode != "archive_missing" {
		t.Fatalf("unexpected replay progress: %+v", job)
	}
	rows, err := database.RadarHours(ctx, 1, from, from+storage.TradeReplayDay, time.Now().UnixMilli())
	if err != nil || len(rows) != 24 || rows[0].LargeNet == nil || rows[23].Width == nil {
		t.Fatalf("replay was not visible to radar: %v %v", len(rows), err)
	}
	rows, err = database.RadarHours(ctx, 1, from, from+storage.TradeReplayDay, from+storage.TradeReplayDay)
	if err != nil || len(rows) != 0 {
		t.Fatalf("replay leaked into historical as-of: %v %v", len(rows), err)
	}
	call(http.MethodPost, "/api/v1/jobs/trade-replay/"+job.ID+"/cancel", "", 200)
}

func replayZIP(t *testing.T, name string, from, offset int64, gap bool) []byte {
	t.Helper()
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	member, err := archive.Create(name + ".csv")
	if err != nil {
		t.Fatal(err)
	}
	for index := range int64(240) {
		if gap && index == 233 {
			continue
		}
		id := 1000 + offset + index
		stamp := (from + index*6*60000) * 1000
		_, err := fmt.Fprintf(member, "%d,%d,2,%d,%d,%d,%t,true\n", id, 100+index%10, id, id, stamp, index%2 == 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}
