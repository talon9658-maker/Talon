package app

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"talon/internal/market"
)

func TestQuoteSubscriptionAndWatchRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	config := Config{Listen: "127.0.0.1:0", DataDir: filepath.Join(t.TempDir(), "data")}
	server, stop := startForTest(t, config)
	now := time.Now()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := server.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	server.quotes.Directory(market.Spot, []string{listing.Symbol})
	server.quotes.Apply(market.Spot, []market.Ticker{{Symbol: listing.Symbol, Last: "100", ObservedAt: now.UnixMilli()}}, now, true)

	url := "http://" + server.Addr()
	client := &http.Client{Timeout: 2 * time.Second}
	queryDirectory := func(address string) market.Instrument {
		t.Helper()
		response, err := client.Get(address + "/api/v1/instruments?kind=SPOT")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var payload struct {
			Data []market.Instrument `json:"data"`
		}
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil || response.StatusCode != 200 || len(payload.Data) != 1 {
			t.Fatalf("directory %v: %v", payload, err)
		}
		return payload.Data[0]
	}
	item := queryDirectory(url)
	cookie, token := openTestSession(t, server)
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, url+"/api/v1/watch/"+item.AssetID, strings.NewReader(`{"watched":true,"revision":0}`))
	if err != nil {
		t.Fatal(err)
	}
	request.AddCookie(cookie)
	request.Header.Set(csrfHeader, token)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("save watch: HTTP %d", response.StatusCode)
	}

	wsURL := "ws://" + server.Addr() + "/ws/v1"
	_, rejected, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://example.com"}}})
	if err == nil || rejected == nil || rejected.StatusCode != 403 {
		t.Fatalf("foreign Origin not rejected: %v", err)
	}
	wsRequest := &http.Request{Header: http.Header{"Origin": {url}}}
	wsRequest.AddCookie(cookie)
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: wsRequest.Header})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	var hello map[string]any
	if err := wsjson.Read(ctx, conn, &hello); err != nil || hello["op"] != "hello" {
		t.Fatalf("hello: %v %v", hello, err)
	}
	if err := wsjson.Write(ctx, conn, feedCommand{Op: "subscribe", Subscription: "spot", Topic: "quotes", Kind: market.Spot}); err != nil {
		t.Fatal(err)
	}
	var first quoteFeed
	if err := wsjson.Read(ctx, conn, &first); err != nil || first.Op != "snapshot" || first.Seq != 1 || len(first.Data) != 1 || first.Data[0].Last != "100" || !first.QuoteFresh || first.Source.QuoteAt != now.UnixMilli() {
		t.Fatalf("snapshot: %+v %v", first, err)
	}
	received := now.Add(time.Millisecond)
	server.quotes.Apply(market.Spot, []market.Ticker{{Symbol: listing.Symbol, Last: "105", ObservedAt: received.UnixMilli()}}, received, true)
	var second quoteFeed
	if err := wsjson.Read(ctx, conn, &second); err != nil || second.Op != "delta" || second.Epoch != first.Epoch || second.PrevSeq != first.Seq || second.Seq != 2 || len(second.Data) != 1 || second.Data[0].Last != "105" || !second.QuoteFresh || second.Source.QuoteAt != received.UnixMilli() {
		t.Fatalf("delta: %+v %v", second, err)
	}
	readSystem := func() systemStatus {
		t.Helper()
		response, err := client.Get(url + "/api/v1/system")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var metrics systemStatus
		if err := json.NewDecoder(response.Body).Decode(&metrics); err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("system metrics: %d %+v %v", response.StatusCode, metrics, err)
		}
		return metrics
	}
	metrics := readSystem()
	if metrics.WebSocket.Connections != 1 || metrics.WebSocket.Subscribed != 1 || metrics.QuotePipeline[market.Spot].LatencySamples != 2 || metrics.QuotePipeline[market.Perpetual].P99Millis != nil {
		t.Fatalf("active subscription and ticker metrics: %+v", metrics)
	}
	if err := wsjson.Write(ctx, conn, feedCommand{Op: "unsubscribe", Subscription: "spot"}); err != nil {
		t.Fatal(err)
	}
	if err := wsjson.Write(ctx, conn, feedCommand{Op: "ping"}); err != nil {
		t.Fatal(err)
	}
	var pong map[string]string
	if err := wsjson.Read(ctx, conn, &pong); err != nil || pong["op"] != "pong" {
		t.Fatalf("pong: %v %v", pong, err)
	}
	if metrics := readSystem(); metrics.WebSocket.Connections != 1 || metrics.WebSocket.Subscribed != 0 {
		t.Fatalf("unsubscribe should stop display work: %+v", metrics.WebSocket)
	}
	conn.CloseNow()
	stop()
	reopened, _ := startForTest(t, config)
	watch := queryDirectory("http://" + reopened.Addr())
	if !watch.Watched || watch.WatchRevision != 1 || watch.ID != item.ID {
		t.Fatalf("lost persisted watch: %+v", watch)
	}
}
