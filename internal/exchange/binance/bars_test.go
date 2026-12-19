package binance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"talon/internal/market"
)

func TestKlineTimestampsAndClose(t *testing.T) {
	start := time.Date(2026, 12, 14, 23, 59, 0, 0, time.UTC).UnixMilli()
	for _, scale := range []int64{1, 1000} {
		var row []json.RawMessage
		if err := json.Unmarshal(fmt.Appendf(nil, `[%d,"100","120","90","105","2",%d,"210"]`, start*scale, (start+60000)*scale-1), &row); err != nil {
			t.Fatal(err)
		}
		for _, age := range []int64{59999, 60000} {
			bar, err := decodeBar(row, 60000, start+age)
			if err != nil || bar.OpenAt != start || bar.Closed != (age == 60000) || bar.Close != "105" {
				t.Fatalf("scale %d age %d: %+v %v", scale, age, bar, err)
			}
		}
	}
}

func TestLiveWeekStartsOnMondayUTC(t *testing.T) {
	const week = 7 * 24 * time.Hour
	monday := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	for _, start := range []time.Time{monday, monday.Add(72 * time.Hour)} {
		bar := market.Bar{OpenAt: start.UnixMilli(), AvailableAt: start.Add(time.Second).UnixMilli(),
			Open: "10", High: "12", Low: "9", Close: "11", BaseVolume: "1", QuoteVolume: "10"}
		if err := bar.Validate(week.Milliseconds()); (err == nil) != start.Equal(monday) {
			t.Fatalf("week opening at %s: %v", start, err)
		}
	}
}

func TestCombinedKlineStreamDropsOutOfOrderFrames(t *testing.T) {
	end := time.Now().Truncate(time.Minute).UnixMilli()
	start := end - 60000
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Query().Get("streams") != "btcusdt@kline_1m" {
			http.Error(writer, "unexpected stream", http.StatusBadRequest)
			return
		}
		conn, err := websocket.Accept(writer, request, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for _, event := range []struct {
			at     int64
			closed bool
			close  string
		}{{end - 10, false, "11"}, {end - 100, false, "9"}, {end, true, "12"}} {
			frame := fmt.Appendf(nil, `{"stream":"btcusdt@kline_1m","data":{"e":"kline","E":%d,"s":"BTCUSDT","k":{"s":"BTCUSDT","i":"1m","t":%d,"T":%d,"f":41,"L":42,"o":"10","h":"12","l":"9","c":%q,"v":"1","q":"10","x":%t,"V":"0.4","Q":"4"}}}`, event.at, start, end-1, event.close, event.closed)
			if err := conn.Write(request.Context(), websocket.MessageText, frame); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	client := Client{HTTP: server.Client(), Endpoint: Endpoint{Combined: "ws" + strings.TrimPrefix(server.URL, "http")}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var bars []market.Bar
	done := errors.New("received the closed bucket")
	err := client.BarStream(ctx, []string{"BTCUSDT"}, "1m", func(symbol string, bar market.Bar) error {
		if symbol != "BTCUSDT" {
			t.Errorf("unexpected symbol %q", symbol)
		}
		if bar.Low != "9" || bar.BaseVolume != "1" || bar.QuoteVolume != "10" {
			t.Errorf("incorrect low or total volumes: %+v", bar)
		}
		bars = append(bars, bar)
		if bar.Closed {
			return done
		}
		return nil
	})
	if !errors.Is(err, done) || len(bars) != 2 || bars[0].Close != "11" || bars[1].Close != "12" || !bars[1].Closed {
		t.Fatalf("stream bars: %+v, %v", bars, err)
	}
}
