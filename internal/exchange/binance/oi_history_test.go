package binance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"talon/internal/market"
	"testing"
	"time"
)

func TestOpenInterestHistoryRequestsQuantityAndValidatesBuckets(t *testing.T) {
	end := time.Now().Add(-time.Hour).Truncate(15 * time.Minute).UnixMilli()
	start := end - market.OIStep
	for _, fixture := range []struct {
		symbol   string
		observed int64
		invalid  bool
	}{{"BTCUSDT", end, false}, {"ETHUSDT", end, true}, {"BTCUSDT", end + 1, true}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/futures/data/openInterestHist" || r.URL.Query().Get("symbol") != "BTCUSDT" || r.URL.Query().Get("period") != "15m" {
				t.Errorf("invalid request %v", r.URL)
			}
			fmt.Fprintf(w, `[{"symbol":%q,"sumOpenInterest":"1234.12500","sumOpenInterestValue":"888888","timestamp":%d}]`, fixture.symbol, fixture.observed)
		}))
		client := Client{Endpoint: Endpoint{REST: server.URL + "/fapi/v1"}, HTTP: server.Client()}
		rows, err := client.OpenInterestHistory(context.Background(), "BTCUSDT", start, end)
		server.Close()
		if fixture.invalid {
			if err == nil {
				t.Fatalf("accepted invalid row: %+v", fixture)
			}
			continue
		}
		if err != nil || len(rows) != 1 || rows[0].Quantity != "1234.125" || rows[0].AvailableAt < end {
			t.Fatalf("observations %+v %v", rows, err)
		}
	}
}
