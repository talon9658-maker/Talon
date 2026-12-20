package ingest

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"talon/internal/exchange/binance"
	"talon/internal/market"
	"talon/internal/storage"
)

func TestTradeResumeWithVerifiedSilence(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Now().Truncate(time.Hour).Add(-time.Hour)
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, base); err != nil {
		t.Fatal(err)
	}
	a := market.NewTradeAccumulator(listing.Tick)
	save := func(row *market.TradeMinute) error {
		if row == nil {
			return nil
		}
		return store.SaveTradeProgress(ctx, 1, *row, a.TakeAmountHour())
	}
	push := func(id, offset int64) {
		at := base.UnixMilli() + offset*60000
		trade := market.Trade{ID: id, ObservedAt: at, Price: "100", Quantity: "2"}
		if err := a.FillSilentMinutes(trade, at, save); err != nil {
			t.Fatal(err)
		}
		row, err := a.Push(trade, at)
		if err != nil {
			t.Fatal(err)
		}
		if err := save(row); err != nil {
			t.Fatal(err)
		}
	}
	push(1, -1)
	push(2, 0)
	push(3, 30)
	end := base.Add(time.Hour).UnixMilli()
	a, err = store.ResumeTrades(ctx, 1, listing.Tick, end, end)
	if err != nil {
		t.Fatal(err)
	}
	push(3, 30)
	push(4, 60)
	samples, err := store.TradeAmountHistory(ctx, 1, end, end)
	if err != nil || len(samples) != 1 || samples[0].Count != 2 {
		t.Fatalf("resumed histogram %+v %v", samples, err)
	}
	rows, err := store.TradeMinutes(ctx, 1, base.UnixMilli(), end, end)
	if err != nil || len(rows) != 60 || rows[1].Count != 0 || rows[1].Status != "OK" {
		t.Fatalf("minutes %d %v", len(rows), err)
	}
	push(6, 66)
	rows, err = store.TradeMinutes(ctx, 1, end, end+3600000, end+3600000)
	if err != nil || len(rows) != 1 || rows[0].Status != "GAP" {
		t.Fatalf("lost ID marked as silence: %+v %v", rows, err)
	}
}

func TestTradeCollectorRestoresCheckpointFromSQLiteOnFirstFrame(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Now().Truncate(time.Hour).Add(-time.Hour).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(base)); err != nil {
		t.Fatal(err)
	}
	const hour, minute = int64(3600000), int64(60000)
	for offset := int64(24); offset > 0; offset-- {
		sample := market.TradeAmountHour{OpenAt: base - offset*hour, Count: 300, Bins: map[int]int64{30: 300}}
		row := market.TradeMinute{OpenAt: sample.OpenAt + hour - minute, AvailableAt: sample.OpenAt + hour + 1, Status: "OK"}
		if offset == 1 {
			row.FirstID, row.LastID = 9, 9
		}
		if err := store.SaveTradeProgress(ctx, 1, row, &sample); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conn, err := websocket.Accept(writer, request, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for index := int64(0); index < 3; index++ {
			stamp := base + index*minute + 1000
			frame := fmt.Appendf(nil, `{"data":{"e":"aggTrade","E":%d,"s":"BTCUSDT","a":%d,"T":%d,"p":"100","q":"2","m":false,"M":true}}`, stamp+10, index+10, stamp)
			if err := conn.Write(ctx, websocket.MessageText, frame); err != nil {
				return
			}
		}
		<-ctx.Done()
	}))
	defer server.Close()
	target := storage.BarTarget{ID: 1, Symbol: "BTCUSDT", Tick: "0.01"}
	client := binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{Combined: "ws" + strings.TrimPrefix(server.URL, "http")}}
	stop := startTradeCollector(ctx, market.Spot, client, store, slog.New(slog.NewTextHandler(io.Discard, nil)), []storage.BarTarget{target}, map[string]*tradeCollectorState{target.Symbol: {target: target}})
	defer func() { cancel(); stop() }()
	for ctx.Err() == nil {
		rows, err := store.TradeMinutes(ctx, 1, base, base+2*minute, time.Now().UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 2 {
			if rows[0].Status != "GAP" || rows[1].Status != "OK" || rows[1].LargeBuy != "200" || rows[1].ThresholdVersion != 1 {
				t.Fatalf("resumed classification: %+v", rows)
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("no resumed trade minutes")
}

func TestTradeGapBackfillsAggregateTradesBeforeClassifyingGap(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	base := time.Now().Truncate(time.Minute).UnixMilli()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, time.UnixMilli(base)); err != nil {
		t.Fatal(err)
	}
	allowClose := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/api/v3/aggTrades" {
			if request.URL.Query().Get("symbol") != "BTCUSDT" || request.URL.Query().Get("fromId") != "11" {
				t.Errorf("unexpected gap recovery request: %s", request.URL.String())
			}
			_, _ = writer.Write([]byte(`[{"a":11,"p":"100","q":"2","f":11,"l":11,"T":` + strconv.FormatInt(base-119500, 10) + `,"m":false}]`))
			return
		}
		conn, err := websocket.Accept(writer, request, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		send := func(id, stamp int64) error {
			data := map[string]any{"e": "aggTrade", "s": "BTCUSDT", "a": id, "T": stamp, "p": "100", "q": "2", "m": false}
			return wsjson.Write(ctx, conn, map[string]any{"data": data})
		}
		if send(9, base-180000) != nil || send(10, base-120000) != nil || send(12, base-119000) != nil || send(13, base-60000) != nil || send(13, base-60000) != nil {
			return
		}
		select {
		case <-allowClose:
			_ = send(14, min(time.Now().UnixMilli(), base+59999))
		case <-ctx.Done():
			return
		}
		<-ctx.Done()
	}))
	defer server.Close()
	target := storage.BarTarget{ID: 1, Symbol: "BTCUSDT", Tick: "0.01"}
	client := binance.Client{HTTP: server.Client(), Endpoint: binance.Endpoint{REST: server.URL + "/api/v3", Combined: "ws" + strings.TrimPrefix(server.URL, "http")}}
	stop := startTradeCollector(ctx, market.Spot, client, store, slog.Default(), []storage.BarTarget{target}, map[string]*tradeCollectorState{target.Symbol: {target: target}})
	defer func() { cancel(); stop() }()
	await(t, ctx, func() bool {
		rows, err := store.QuoteQualityIncidents(ctx)
		minutes, minuteErr := store.TradeMinutes(ctx, 1, base-120000, base, time.Now().UnixMilli())
		return err == nil && minuteErr == nil && len(rows) == 0 && len(minutes) == 1 && minutes[0].Status == "OK" && minutes[0].Count == 3 && minutes[0].Recovered == 1
	})
	close(allowClose)
	await(t, ctx, func() bool {
		rows, err := store.QuoteQualityIncidents(ctx)
		minutes, minuteErr := store.TradeMinutes(ctx, 1, base-120000, base, time.Now().UnixMilli())
		return err == nil && minuteErr == nil && len(rows) == 0 && len(minutes) == 2 && minutes[1].Status == "OK"
	})
}
