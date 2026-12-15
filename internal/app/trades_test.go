package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"talon/internal/market"
	"talon/internal/storage"
	"testing"
	"time"
)

func TestTradeFlowShiftComparesAdjacentVisibleProfiles(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	minute := time.Minute.Milliseconds()
	end := time.Now().Add(-time.Hour).Truncate(time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(end)); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerTrades(mux, store)
	type responseBody struct {
		Data struct {
			POC float64 `json:"poc"`
		} `json:"data"`
		Migration struct {
			Status      string   `json:"status"`
			PreviousPOC *float64 `json:"previous_poc"`
			Rate        *float64 `json:"rate"`
			From        int64    `json:"from"`
			To          int64    `json:"to"`
		} `json:"profile_migration"`
	}
	invoke := func(at int64) responseBody {
		t.Helper()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/api/v1/trade-flow?instrument_id=1&window=1h&compare=previous&as_of="+strconv.FormatInt(at, 10), nil)
		mux.ServeHTTP(recorder, request)
		var response responseBody
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); recorder.Code != http.StatusOK || err != nil {
			t.Fatalf("trade flow HTTP %d: %s, %v", recorder.Code, recorder.Body, err)
		}
		return response
	}
	write := func(offset, stamp, bin int64, width, amount string) {
		t.Helper()
		row := market.TradeMinute{OpenAt: end + offset*minute, AvailableAt: stamp, Status: "OK", Buy: amount, Sell: "0", Net: amount, BaseVolume: "1", BinWidth: width, ProfileStatus: "OK", Bins: []market.PriceBin{{Index: bin, Amount: "1"}}}
		if err := store.SaveTradeMinute(ctx, 1, row); err != nil {
			t.Fatal(err)
		}
	}
	for offset := int64(-120); offset < 0; offset++ {
		bin, amount, available := int64(10), "105", end+(offset+1)*minute
		if offset >= -60 {
			bin, amount = 11, "115"
		}
		if offset == -61 {
			available = end + 2000
		}
		write(offset, available, bin, "10", amount)
	}
	if early := invoke(end + 1000); early.Data.POC != 115 || early.Migration.Status != "PREVIOUS_UNAVAILABLE" || early.Migration.Rate != nil {
		t.Fatalf("prior profile must not borrow late data: %+v", early)
	}
	current := invoke(end + 2000)
	if value := current.Migration; value.Status != "OK" || value.Rate == nil || *value.Rate != 2.0/21 || value.PreviousPOC == nil || *value.PreviousPOC != 105 || value.From != end-120*minute || value.To != end-60*minute {
		t.Fatalf("wrong comparison window or rate: %+v", current)
	}
	if next := invoke(end + minute); next.Migration.Status != "CURRENT_UNAVAILABLE" || next.Migration.Rate != nil {
		t.Fatalf("missing newest minute cannot reuse older result: %+v", next)
	}
}
