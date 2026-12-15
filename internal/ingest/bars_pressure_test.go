package ingest

import (
	"context"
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

func TestWatchedBarStreamKeepsClosedBarsWhenBackfillPausedOrRestricted(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		allowed bool
		calls   int32
	}{{"disk protection", false, 0}, {"history source restricted", true, 1}} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			const symbol = "BTCUSDT"
			listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: symbol, Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
			if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.Now()); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			base := time.Now().Add(-5 * time.Minute).Truncate(time.Minute).UnixMilli()
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				switch request.URL.Path {
				case "/klines":
					calls.Add(1)
					writer.Header().Set("Retry-After", "120")
					writer.WriteHeader(http.StatusForbidden)
				case "/stream":
					conn, err := websocket.Accept(writer, request, nil)
					if err != nil {
						return
					}
					defer conn.CloseNow()
					for _, open := range []int64{base, base + 2*realtimeBarStep} {
						kline := map[string]any{"s": symbol, "i": "1m", "t": open, "T": open + realtimeBarStep - 1, "o": "100", "h": "101", "l": "99", "c": "100", "v": "1", "q": "100", "x": true}
						if err := wsjson.Write(ctx, conn, map[string]any{"data": map[string]any{"e": "kline", "E": open + realtimeBarStep, "s": symbol, "k": kline}}); err != nil {
							return
						}
					}
					<-ctx.Done()
				default:
					http.NotFound(writer, request)
				}
			}))
			defer server.Close()
			client := binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL, Combined: "ws" + strings.TrimPrefix(server.URL, "http") + "/stream"}}
			done := make(chan struct{})
			go func() {
				defer close(done)
				collectBars(ctx, market.Spot, client, store, slog.New(slog.NewTextHandler(io.Discard, nil)), []storage.BarTarget{{ID: 1, Symbol: symbol}}, func(context.Context) (bool, error) { return scenario.allowed, nil })
			}()
			defer func() { cancel(); <-done }()
			await(t, ctx, func() bool {
				rows, err := store.Bars(ctx, 1, realtimeBarStep, base, base+3*realtimeBarStep)
				return err == nil && len(rows) == 2 && rows[0].Closed && rows[1].Closed && len(market.MissingBars(rows, base, base+3*realtimeBarStep, realtimeBarStep, time.Now().UnixMilli())) == 1
			})
			if calls.Load() != scenario.calls {
				t.Fatalf("historical requests during live stream: got %d want %d", calls.Load(), scenario.calls)
			}
		})
	}
}
