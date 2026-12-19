package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"talon/internal/market"
	"talon/internal/storage"
	"testing"
	"time"
)

func TestSpotScoreHourlyRetention(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "scores.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().Truncate(time.Hour)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{-43200, -60, -55, -58, 0} {
		value := float64(-offset)
		scores := map[int64]*market.SpotRadar{1: {PreviewOpportunity: market.RadarScore{Value: &value}}}
		if err := store.SaveSpotScores(ctx, now.Add(time.Duration(offset)*time.Minute).UnixMilli(), scores); err != nil {
			t.Fatal(err)
		}
	}
	items, err := store.SpotScoreHistory(ctx, 1, now.UnixMilli())
	if err != nil || len(items) != 2 || items[0].PreviewOpportunity == nil || *items[0].PreviewOpportunity != 55 || items[1].Opportunity != nil || items[1].PreviewOpportunity == nil || *items[1].PreviewOpportunity != 0 {
		t.Fatalf("unexpected history: %+v %v", items, err)
	}
}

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
	day := 24 * hour
	days := make([]market.Bar, 30)
	for i := range days {
		days[i] = bars[0]
		days[i].OpenAt = end - end%day - int64(30-i)*day
		days[i].AvailableAt = days[i].OpenAt + day
	}
	if err := store.SaveBars(ctx, 1, day, days); err != nil {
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
		spot := view.Rows[0].Spot
		if spot == nil || spot.Days != 30 || spot.Opportunity.Coverage != 0.25 || spot.Opportunity.Value != nil || spot.Risk.Value != nil {
			t.Fatalf("price position should be independent of trade history: %+v", spot)
		}
		if (spot.PreviewOpportunity.Value != nil) != (sample.asOf < end+hour) {
			t.Fatalf("preview requires latest visible closed hour: %+v", spot)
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

func TestRankedRadarUsesExactFlowAndSnapshotCursor(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	mux := http.NewServeMux()
	var queries []string
	registerRadarQueries(mux, func(_ context.Context, now time.Time, scope string) (radarView, error) {
		queries = append(queries, scope)
		return radarView{AsOf: now.UnixMilli(), Rows: []radarRow{
			{Symbol: "ALPHA", Market: market.Spot, FundingFlow: "9007199254740992.01"},
			{Symbol: "BETA", Market: market.Spot, FundingFlow: "9007199254740992.02"},
			{Symbol: "MISSING", Market: market.Spot},
			{Symbol: "GAMMA", Market: market.Perpetual, FundingFlow: "8"},
		}}, nil
	}, func() time.Time { return now })
	get := func(path string, status int) rankedRadarPage {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/radars/"+path, nil))
		if response.Code != status {
			t.Fatalf("%s got %d, want %d: %s", path, response.Code, status, response.Body)
		}
		var result rankedRadarPage
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := get("flow?scope=SPOT&limit=1&window=5m", 200)
	if first.Monitored != 3 || first.Ranked != 2 || len(first.Rows) != 1 || first.Rows[0].Symbol != "BETA" || first.NextCursor == "" || first.Window != "5m" {
		t.Fatalf("unexpected first page: %+v", first)
	}
	perpetual := get("flow?scope=USDT_PERP", 200)
	if perpetual.Monitored != 1 || len(perpetual.Rows) != 1 || perpetual.Rows[0].Symbol != "GAMMA" || len(queries) != 2 || queries[1] != "USDT_PERP" {
		t.Fatalf("market scope did not get its own snapshot: %+v %v", perpetual, queries)
	}
	query := fmt.Sprintf("flow?scope=SPOT&limit=1&as_of=%d&cursor=%s", first.AsOf, url.QueryEscape(first.NextCursor))
	get("oi?scope=SPOT&limit=1&cursor="+url.QueryEscape(first.NextCursor), 409)
	if second := get(query, 200); len(second.Rows) != 1 || second.Rows[0].Symbol != "ALPHA" || second.AsOf != first.AsOf || second.NextCursor != "" || len(queries) != 2 {
		t.Fatalf("second page did not retain snapshot: %+v %v", second, queries)
	}
	get("flow?window=1h", 400)
	get("unknown", 400)
	now = now.Add(time.Minute)
	get(query, 409)
}

func TestOpportunityAndRiskRanksKeepIndependentCoverage(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	value := func(score float64) *float64 { return &score }
	mux := http.NewServeMux()
	registerRadarQueries(mux, func(_ context.Context, now time.Time, _ string) (radarView, error) {
		return radarView{AsOf: now.UnixMilli(), Rows: []radarRow{
			{Symbol: "ALPHA", Market: market.Spot, Opportunity: market.RadarScore{Value: value(88), Coverage: .9}, Risk: market.RadarScore{Value: value(91), Coverage: 1}},
			{Symbol: "BETA", Market: market.Spot, Opportunity: market.RadarScore{Value: nil, Coverage: .7, Missing: []string{"large_flow"}}, Risk: market.RadarScore{Value: value(96), Coverage: .8}},
		}}, nil
	}, func() time.Time { return now })
	get := func(kind string) rankedRadarPage {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/radars/"+kind+"?scope=SPOT", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s", kind, response.Code, response.Body)
		}
		var result rankedRadarPage
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	opportunity := get("opportunity")
	if opportunity.Monitored != 2 || opportunity.Ranked != 1 || len(opportunity.Rows) != 1 || opportunity.Rows[0].Symbol != "ALPHA" || opportunity.Rows[0].Opportunity.Value == nil || *opportunity.Rows[0].Opportunity.Value != 88 {
		t.Fatalf("opportunity ranking must retain the monitored denominator and omit missing required score: %+v", opportunity)
	}
	risk := get("risk")
	if risk.Monitored != 2 || risk.Ranked != 2 || len(risk.Rows) != 2 || risk.Rows[0].Symbol != "BETA" || risk.Rows[0].Risk.Value == nil || *risk.Rows[0].Risk.Value != 96 || risk.Rows[1].Risk.Value == nil || *risk.Rows[1].Risk.Value != 91 {
		t.Fatalf("risk ranking must remain independent from opportunity evidence: %+v", risk)
	}
}

func TestPerpetualRadarUsesPerpetualTradesForPairedAsset(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().Truncate(time.Minute)
	const minute int64 = 60000
	end := now.UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, []market.Listing{listing}, now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetMonitorLock(ctx, 1, 3, end); err != nil {
		t.Fatal(err)
	}
	for index := int64(1); index <= 5; index++ {
		row := market.TradeMinute{OpenAt: end - index*minute, AvailableAt: end - (index-1)*minute, Status: "OK", Buy: "30", Sell: "10", BaseVolume: "10"}
		if err := store.SaveTradeMinute(ctx, 1, row); err != nil {
			t.Fatal(err)
		}
		row.Buy, row.Sell = "10", "50"
		if err := store.SaveTradeMinute(ctx, 2, row); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	registerRadar(mux, store, market.NewDepthCache())
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/radars/flow?scope=USDT_PERP", nil))
	var view rankedRadarPage
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil || response.Code != 200 || view.Monitored != 1 || len(view.Rows) != 1 || view.Rows[0].InstrumentID != "2" || view.Rows[0].FundingFlow != "-200" {
		t.Fatalf("wrong perpetual ranking data: %d %+v %v", response.Code, view, err)
	}
}
