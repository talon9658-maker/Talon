package app

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

func TestContractAnalysisKeepsHistoryAlignmentAndPartialCoverage(t *testing.T) {
	ctx := t.Context()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	const minute int64 = 60000
	end := time.Now().Truncate(time.Minute).Add(-time.Hour).UnixMilli()
	asOf := end + 1000
	spot := market.Listing{AssetKey: "binance:ALT", Ticker: "ALT", Symbol: "ALTUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	perpetual := spot
	perpetual.Multiplier = "10"
	for _, item := range []struct {
		kind    market.Kind
		listing market.Listing
	}{{market.Spot, spot}, {market.Perpetual, perpetual}} {
		if err := store.SaveCatalog(ctx, "binance", item.kind, []market.Listing{item.listing}, time.UnixMilli(end-10*minute)); err != nil {
			t.Fatal(err)
		}
	}
	for offset := int64(1); offset <= 5; offset++ {
		row := market.TradeMinute{OpenAt: end - offset*minute, AvailableAt: end - (offset-1)*minute, Status: "OK", Buy: "900", Sell: "100", BaseVolume: "10"}
		if err := store.SaveTradeMinute(ctx, 1, row); err != nil {
			t.Fatal(err)
		}
		row.Buy, row.Sell = "100", "900"
		if offset == 1 {
			row.AvailableAt = asOf + 1
		}
		if err := store.SaveTradeMinute(ctx, 2, row); err != nil {
			t.Fatal(err)
		}
	}
	for _, observed := range []int64{end - 5*minute, end} {
		row := market.DerivativeSample{OpenInterest: "255.01", FundingRate: "0.0002", ObservedAt: observed, FundingObservedAt: observed, AvailableAt: observed, NextFundingAt: end + 7*60*minute}
		if err := store.SaveDerivative(ctx, 2, row, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveRatios(ctx, 2, []market.PositionRatio{
		{Kind: "top_account", Value: "2", ObservedAt: end, AvailableAt: end},
		{Kind: "global_account", Value: "1", ObservedAt: end - 5*minute, AvailableAt: end - 5*minute},
	}); err != nil {
		t.Fatal(err)
	}
	depth := market.NewDepthCache()
	real := time.Now().UnixMilli()
	depth.Set(1, market.DepthView{Status: "OK", Mid: 100, ObservedAt: real - 500, AvailableAt: real})
	depth.Set(2, market.DepthView{Status: "OK", Mid: 1100, ObservedAt: real - 500, AvailableAt: real})
	mux := http.NewServeMux()
	registerMarketAnalysis(mux, store, depth)
	get := func(query string, status int) market.ContractView {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/contract-analysis?instrument_id=1"+query, nil))
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", query, response.Code, status, response.Body)
		}
		var result struct{ Data market.ContractView }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	if live := get("", 200); live.Basis == nil || math.Abs(*live.Basis-.1) > 1e-12 {
		t.Fatalf("live basis ignored contract multiplier: %+v", live)
	}
	perpetual.Status = "DELISTED"
	if err := store.SaveCatalog(ctx, "binance", market.Perpetual, []market.Listing{perpetual}, time.UnixMilli(end+minute)); err != nil {
		t.Fatal(err)
	}
	if latest := get("", 200); latest.PerpetualInstrumentID != "" || latest.Basis != nil {
		t.Fatalf("delisted instrument appeared in live pair: %+v", latest)
	}
	early := get(fmt.Sprintf("&as_of=%d", asOf), 200)
	if early.ContractMultiplier != "10" || early.PerpetualInstrumentID != "2" || early.Spot.Status != "HISTORICAL_UNAVAILABLE" || early.Basis != nil || early.OIChange == nil || *early.OIChange != 0 || early.FundingQuality != "OK" || early.RatioDisagreement != nil || early.LatestDerivative == nil || early.LatestDerivative.OpenInterest != "255.01" || early.SpotFlowCoverage != 5 || early.PerpetualFlowCoverage != 4 || early.Divergence != nil {
		t.Fatalf("historical alignment or partial coverage lost: %+v", early)
	}
	later := get(fmt.Sprintf("&as_of=%d", asOf+1), 200)
	if later.PerpetualFlowCoverage != 5 || later.Divergence == nil || !*later.Divergence || later.FlowFrom != end-5*minute || later.FlowTo != end {
		t.Fatalf("completed same-window data missing: %+v", later)
	}
	get(fmt.Sprintf("&as_of=%d", end-11*minute), 404)
}
