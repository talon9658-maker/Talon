package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

func TestIngestionReconnectsAndKeepsOtherMarket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	quotes := market.NewQuotes()
	now := time.Now()
	var connections atomic.Int32
	allowSecond := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/spot/exchangeInfo":
			io.WriteString(writer, `{"symbols":[{"symbol":"BTCUSDT","baseAsset":"BTC","quoteAsset":"USDT","status":"TRADING","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01"},{"filterType":"LOT_SIZE","stepSize":"0.001"}]}]}`)
		case "/future/exchangeInfo":
			writer.WriteHeader(http.StatusUnavailableForLegalReasons)
		case "/spot/ticker/24hr":
			fmt.Fprintf(writer, `[{"symbol":"BTCUSDT","lastPrice":"99","priceChangePercent":"2.5","quoteVolume":"1000","closeTime":%d}]`, now.Add(-time.Second).UnixMilli())
		case "/spot/ws":
			conn, err := websocket.Accept(writer, request, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			attempt := connections.Add(1)
			if attempt > 1 {
				select {
				case <-allowSecond:
				case <-ctx.Done():
					return
				}
			}
			price, stamp := "100", now.UnixMilli()
			if attempt > 1 {
				price, stamp = "105", now.Add(time.Second).UnixMilli()
			}
			batch := []map[string]any{{"e": "24hrTicker", "s": "BTCUSDT", "c": price, "P": "2.5", "q": "1000", "E": stamp},
				{"e": "24hrTicker", "s": "BTCUSDT", "c": "1", "P": "0", "q": "1", "E": now.Add(-500 * time.Millisecond).UnixMilli()}}
			if err := wsjson.Write(ctx, conn, batch); err != nil {
				return
			}
			if attempt > 1 {
				<-ctx.Done()
			}
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	finished := make(chan struct{}, 2)
	go func() {
		runMarket(ctx, market.Spot, binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL + "/spot", Stream: "ws" + strings.TrimPrefix(server.URL, "http") + "/spot/ws"}}, store, quotes, logger)
		finished <- struct{}{}
	}()
	go func() {
		runMarket(ctx, market.Perpetual, binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL + "/future"}}, store, quotes, logger)
		finished <- struct{}{}
	}()
	defer func() { cancel(); <-finished; <-finished }()
	await(t, ctx, func() bool {
		rows, _ := store.Instruments(ctx, market.Spot, 0, 10)
		snapshot := quotes.Snapshot(market.Spot, rows, time.Now())
		return len(snapshot) == 1 && snapshot[0].Last == "100" && snapshot[0].Quality == "STALE" && quotes.Sources()[market.Perpetual].Catalog == "restricted"
	})
	close(allowSecond)
	await(t, ctx, func() bool {
		rows, _ := store.Instruments(ctx, market.Spot, 0, 10)
		snapshot := quotes.Snapshot(market.Spot, rows, time.Now())
		return len(snapshot) == 1 && snapshot[0].Last == "105" && snapshot[0].Quality == "OK"
	})
	metrics := quotes.StreamMetrics(time.Now())
	spot, futures := metrics[market.Spot], metrics[market.Perpetual]
	if spot.Applied != 2 || spot.Stale != 2 || spot.Interruptions != 1 || spot.P99Millis == nil || spot.LatencySamples != 2 || futures.LatencySamples != 0 || futures.P99Millis != nil {
		t.Fatalf("unexpected metrics after simulated disconnect and recovery: %+v", metrics)
	}
	await(t, ctx, func() bool {
		rows, err := store.QuoteQualityIncidents(ctx)
		if err != nil || len(rows) != 2 {
			return false
		}
		return rows[0].Market == market.Perpetual && rows[0].HTTPStatus == 451 && rows[0].EndedAt == nil && rows[1].Market == market.Spot && rows[1].Component == "stream" && rows[1].EndState == "recovered"
	})
}

func await(t *testing.T, ctx context.Context, predicate func() bool) {
	t.Helper()
	timer := time.NewTicker(20 * time.Millisecond)
	defer timer.Stop()
	for !predicate() {
		select {
		case <-ctx.Done():
			t.Fatal("state did not converge")
		case <-timer.C:
		}
	}
}

func TestCatalogBackoff(t *testing.T) {
	var retry catalogBackoff
	timeout := fmt.Errorf("read exchangeInfo: %w", context.DeadlineExceeded)
	for attempt, seconds := range []time.Duration{15, 30, 60, 120, 240, 300, 300} {
		if got := retry.next(market.Spot, timeout); got != seconds*time.Second {
			t.Fatalf("timeout %d: got %v, want %ds", attempt+1, got, seconds)
		}
	}
	for _, test := range []struct {
		kind market.Kind
		err  error
		want time.Duration
	}{
		{market.Spot, nil, 5 * time.Minute},
		{market.Spot, io.ErrUnexpectedEOF, 15 * time.Second},
		{market.Spot, io.EOF, 30 * time.Second},
		{market.Spot, &json.SyntaxError{}, 5 * time.Minute},
		{market.Spot, timeout, 15 * time.Second},
		{market.Perpetual, timeout, 5 * time.Minute},
		{market.Perpetual, &binance.HTTPError{Status: 451}, 15 * time.Minute},
	} {
		if got := retry.next(test.kind, test.err); got != test.want {
			t.Fatalf("%s %T: got %v, want %v", test.kind, test.err, got, test.want)
		}
	}
	limited := &binance.HTTPError{Status: 429, RetryAt: time.Now().Add(10 * time.Minute)}
	if got := retry.next(market.Spot, limited); got < 10*time.Minute-time.Second {
		t.Fatalf("catalog ignored Retry-After: %v", got)
	}
}

func TestRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
		json.NewEncoder(w).Encode(map[string]int{"code": 429})
	}))
	defer server.Close()
	client := binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL}}
	_, err := client.Snapshot(context.Background())
	if failureStatus(err) != "rate_limited" || retryDelay(err, time.Second) < 119*time.Second {
		t.Fatalf("retry-after lost: %v", err)
	}
}
