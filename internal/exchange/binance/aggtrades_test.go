package binance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAggregateTradesValidatesAndParsesBoundedPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v3/aggTrades" || request.URL.Query().Get("symbol") != "BTCUSDT" || request.URL.Query().Get("fromId") != "41" || request.URL.Query().Get("limit") != "1000" {
			t.Fatalf("unexpected aggregate trade request: %s", request.URL.String())
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`[{"a":41,"p":"100.25","q":"2","f":51,"l":52,"T":1000,"m":false,"M":true},{"a":42,"p":"101","q":"1.5","f":53,"l":53,"T":2000,"m":true,"M":false}]`))
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), Endpoint: Endpoint{REST: server.URL + "/api/v3"}}
	trades, err := client.AggregateTrades(context.Background(), "BTCUSDT", 41)
	if err != nil || len(trades) != 2 || trades[0].ID != 41 || trades[0].Symbol != "BTCUSDT" || trades[0].BuyerMaker || trades[1].ID != 42 || !trades[1].BuyerMaker {
		t.Fatalf("parsed aggregate trade page: %+v, %v", trades, err)
	}
	if _, err := client.AggregateTrades(context.Background(), "BTC/USDT", 1); err == nil {
		t.Fatal("invalid symbol was accepted")
	}
	if _, err := client.AggregateTrades(context.Background(), "BTCUSDT", 0); err == nil {
		t.Fatal("invalid starting ID was accepted")
	}
}

func TestAggregateTradesRejectsNoncontiguousResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(`[{"a":42,"p":"100","q":"1","f":42,"l":42,"T":1000,"m":false}]`))
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), Endpoint: Endpoint{REST: server.URL}}
	if _, err := client.AggregateTrades(context.Background(), "BTCUSDT", 41); err == nil {
		t.Fatal("noncontiguous aggregate trade response was accepted")
	}
}
