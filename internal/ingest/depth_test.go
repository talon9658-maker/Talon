package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
	"testing"
	"time"
)

func TestDepthWorkerClearsInvalidBookDuringResync(t *testing.T) {
	now := time.Now().UnixMilli()
	allowGap := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/depth":
			if request.URL.Query().Get("limit") != "500" {
				http.Error(writer, "unexpected snapshot limit", 400)
				return
			}
			json.NewEncoder(writer).Encode(market.DepthSnapshot{Last: 100, Bids: []market.DepthLevel{{"99", "1"}, {"95", "1"}}, Asks: []market.DepthLevel{{"101", "1"}, {"105", "1"}}})
		case "/stream":
			conn, err := websocket.Accept(writer, request, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			send := func(sequence int64) error {
				return wsjson.Write(request.Context(), conn, map[string]any{"data": map[string]any{"e": "depthUpdate", "s": "BTCUSDT", "U": sequence, "u": sequence, "E": now, "b": [][]string{}, "a": [][]string{}}})
			}
			if err := send(101); err != nil {
				return
			}
			select {
			case <-allowGap:
				_ = send(103)
			case <-request.Context().Done():
			}
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cache := market.NewDepthCache()
	client := binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL, Combined: "ws" + strings.TrimPrefix(server.URL, "http") + "/stream"}}
	stop := startDepth(ctx, market.Spot, client, storage.BarTarget{ID: 1, Symbol: "BTCUSDT", Tick: "1"}, cache, nil, &snapshotSchedule{}, slog.Default())
	defer stop()
	await(t, ctx, func() bool { return cache.Get(1, time.Now().UnixMilli()).Status == "OK" })
	close(allowGap)
	await(t, ctx, func() bool {
		view := cache.Get(1, time.Now().UnixMilli())
		return view.Status == "GAP" && view.Mid == 0 && len(view.Bands) == 0
	})
}

func TestDepthResyncRateLimitWaitIsCancellable(t *testing.T) {
	schedule := snapshotSchedule{until: time.Now().Add(time.Hour)}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if _, err := schedule.snapshot(ctx, binance.Client{}, "BTCUSDT"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancellable backoff: %v", err)
	}
}
