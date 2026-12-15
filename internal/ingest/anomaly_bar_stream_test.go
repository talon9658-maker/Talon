package ingest

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

func TestSpotClosedKlineStreamProducesStationAlertAndRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const symbol = "BTCUSDT"
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: symbol, Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	base := time.Now().Truncate(time.Minute).Add(-4 * time.Minute)
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, base); err != nil {
		t.Fatal(err)
	}
	history := market.Bar{OpenAt: base.UnixMilli(), AvailableAt: base.Add(time.Minute).UnixMilli(), Open: "100", High: "100", Low: "100", Close: "100", BaseVolume: "1", QuoteVolume: "100", Closed: true}
	first := history
	first.OpenAt += realtimeBarStep
	first.AvailableAt += realtimeBarStep
	first.High, first.Close = "104", "104"
	seed := []market.Bar{history, first}
	if err := store.SaveBars(ctx, 1, realtimeBarStep, seed); err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyAnomalies(ctx, 1, market.BarAnomalies(seed, first.AvailableAt)); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stream" {
			w.WriteHeader(502)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for index, closeValue := range []string{"108", "108"} {
			open := base.UnixMilli() + int64(index+2)*realtimeBarStep
			kline := map[string]any{"s": symbol, "i": "1m", "t": open, "T": open + realtimeBarStep - 1, "o": "100", "h": "110", "l": "99", "c": closeValue, "v": "1", "q": "100", "x": true}
			if err := wsjson.Write(ctx, conn, map[string]any{"data": map[string]any{"e": "kline", "E": open + realtimeBarStep, "s": symbol, "k": kline}}); err != nil {
				return
			}
		}
		<-ctx.Done()
	}))
	defer server.Close()
	client := binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL, Combined: "ws" + strings.TrimPrefix(server.URL, "http") + "/stream"}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		collectBars(ctx, market.Spot, client, store, slog.New(slog.NewTextHandler(io.Discard, nil)), []storage.BarTarget{{ID: 1, Symbol: symbol}}, func(context.Context) (bool, error) { return false, nil })
	}()
	defer func() { cancel(); <-done }()
	await(t, ctx, func() bool {
		rows, err := store.AnomalyAlertPage(ctx, 0, 10)
		return err == nil && len(rows) == 1 && rows[0].Condition == "recovered" && rows[0].Severity == "P2" && rows[0].Kind == "price_up" && rows[0].Market == market.Spot
	})
}
