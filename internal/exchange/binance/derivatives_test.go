package binance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDerivativeSampleKeepsUnitsAndSampleTimes(t *testing.T) {
	now := time.Now().UnixMilli()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Query().Get("symbol") != "BTCUSDT" {
			http.NotFound(writer, request)
			return
		}
		switch request.URL.Path {
		case "/openInterest":
			fmt.Fprintf(writer, `{"symbol":"BTCUSDT","time":%d,"openInterest":"1201.00500"}`, now-2000)
		case "/premiumIndex":
			fmt.Fprintf(writer, `{"symbol":"BTCUSDT","time":%d,"lastFundingRate":"-0.0001000","nextFundingTime":%d}`, now-1000, now+60000)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), Endpoint: Endpoint{REST: server.URL}}
	sample, err := client.Derivatives(context.Background(), "BTCUSDT")
	if err != nil || sample.OpenInterest != "1201.005" || sample.FundingRate != "-0.0001" || sample.ObservedAt != now-2000 || sample.FundingObservedAt != now-1000 || sample.AvailableAt < now {
		t.Fatalf("sample: %+v %v", sample, err)
	}
}
