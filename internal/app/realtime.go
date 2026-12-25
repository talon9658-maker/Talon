package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"talon/internal/exchange/binance"
	"talon/internal/ingest"
	"talon/internal/market"
	"talon/internal/storage"
)

type quoteFeed struct {
	Op           string             `json:"op"`
	Subscription string             `json:"subscription"`
	Epoch        string             `json:"epoch"`
	PrevSeq      uint64             `json:"prev_seq"`
	Seq          uint64             `json:"seq"`
	SentAt       int64              `json:"sent_at"`
	Data         []market.Quote     `json:"data"`
	Removed      []string           `json:"removed,omitempty"`
	Source       market.SourceState `json:"source"`
	QuoteFresh   bool               `json:"quote_fresh"`
}

type feedCommand struct {
	Op           string      `json:"op"`
	Subscription string      `json:"subscription"`
	Topic        string      `json:"topic"`
	Kind         market.Kind `json:"kind"`
}

const feedConnectionLimit = 8

type feedCounters struct {
	connections atomic.Int64
	subscribed  atomic.Int64
	rejected    atomic.Uint64
}

type feedMetrics struct {
	Connections int64  `json:"connections"`
	Subscribed  int64  `json:"subscribed"`
	Limit       int    `json:"limit"`
	Rejected    uint64 `json:"rejected_at_capacity"`
}

func (feed *feedCounters) snapshot() feedMetrics {
	subscribed := feed.subscribed.Load()
	connections := feed.connections.Load()
	return feedMetrics{Connections: connections, Subscribed: min(subscribed, connections), Limit: feedConnectionLimit, Rejected: feed.rejected.Load()}
}

func registerQuotes(mux *http.ServeMux, store *storage.Store, quotes *market.Quotes, counters *feedCounters, marketEnabled bool, controls ...*ingest.MarketControl) {
	control := optionalMarketControl(controls)
	available := make(chan struct{}, feedConnectionLimit)
	mux.Handle("GET /api/v1/quotes", newQuotePageHandler(store, quotes, time.Now))
	mux.HandleFunc("GET /ws/v1", func(writer http.ResponseWriter, request *http.Request) {
		select {
		case available <- struct{}{}:
			defer func() { <-available }()
		default:
			counters.rejected.Add(1)
			apiError(writer, 429, "too_many_connections", "实时连接数已达上限")
			return
		}
		conn, err := websocket.Accept(writer, request, nil)
		if err != nil {
			return
		}
		counters.connections.Add(1)
		defer counters.connections.Add(-1)
		defer conn.CloseNow()
		conn.SetReadLimit(4096)
		if request.URL.Query().Get("topic") == "bars" {
			if !marketEnabled {
				conn.Close(websocket.StatusPolicyViolation, "market paused")
				return
			}
			streamChart(request, conn, store, counters, control)
			return
		}
		ctx, cancel := context.WithCancel(request.Context())
		defer cancel()
		commands := make(chan feedCommand, 4)
		go func() {
			defer cancel()
			for {
				var command feedCommand
				if err := wsjson.Read(ctx, conn, &command); err != nil {
					return
				}
				select {
				case commands <- command:
				case <-ctx.Done():
					return
				}
			}
		}()
		var epochBytes [12]byte
		rand.Read(epochBytes[:])
		epoch := hex.EncodeToString(epochBytes[:])
		if writeFeed(ctx, conn, map[string]any{"op": "hello", "schema": 1, "epoch": epoch, "interval_ms": 1000}) != nil {
			return
		}
		var ticker *time.Ticker
		var ticks <-chan time.Time
		stopPublishing := func() {
			if ticker != nil {
				ticker.Stop()
				ticker, ticks = nil, nil
				counters.subscribed.Add(-1)
			}
		}
		defer stopPublishing()
		var active feedCommand
		var sequence uint64
		var instruments []market.Instrument
		var directoryAt int64 = -1
		previous := map[string]market.Quote{}
		var previousSource market.SourceState
		var previousFresh bool
		publish := func(snapshot bool) error {
			source := quotes.Sources()[active.Kind]
			if snapshot || directoryAt != source.CatalogAt {
				var err error
				instruments, err = store.Instruments(ctx, active.Kind, 0, 10001)
				if err != nil {
					return err
				}
				if len(instruments) > 10000 {
					return fmt.Errorf("market directory exceeds subscription capacity")
				}
				directoryAt = source.CatalogAt
			}
			now := time.Now()
			current := quotes.Snapshot(active.Kind, instruments, now)
			next := make(map[string]market.Quote, len(current))
			changed := make([]market.Quote, 0, len(current))
			for _, value := range current {
				next[value.InstrumentID] = value
				if snapshot || previous[value.InstrumentID] != value {
					changed = append(changed, value)
				}
			}
			var removed []string
			for id := range previous {
				if _, exists := next[id]; !exists {
					removed = append(removed, id)
				}
			}
			fresh := market.FreshQuote(source, now.UnixMilli())
			if !snapshot && len(changed) == 0 && len(removed) == 0 && source == previousSource && fresh == previousFresh {
				return nil
			}
			op := "delta"
			if snapshot {
				op = "snapshot"
			}
			if err := writeFeed(ctx, conn, quoteFeed{op, active.Subscription, epoch, sequence, sequence + 1, now.UnixMilli(), changed, removed, source, fresh}); err != nil {
				return err
			}
			sequence++
			previous, previousSource, previousFresh = next, source, fresh
			return nil
		}
		for {
			select {
			case <-ctx.Done():
				return
			case command := <-commands:
				switch {
				case command.Op == "subscribe" && command.Topic == "quotes" && validKind(command.Kind) && len(command.Subscription) > 0 && len(command.Subscription) <= 64:
					active, sequence = command, 0
					clear(previous)
					if publish(true) != nil {
						return
					}
					if ticker == nil {
						ticker = time.NewTicker(time.Second)
						ticks = ticker.C
						counters.subscribed.Add(1)
					}
				case command.Op == "unsubscribe" && command.Subscription == active.Subscription:
					stopPublishing()
					active = feedCommand{}
					instruments = nil
					clear(previous)
				case command.Op == "ping":
					if writeFeed(ctx, conn, map[string]string{"op": "pong"}) != nil {
						return
					}
				default:
					if writeFeed(ctx, conn, map[string]string{"op": "error", "code": "invalid_subscription"}) != nil {
						return
					}
				}
			case <-ticks:
				if active.Subscription != "" && publish(false) != nil {
					return
				}
			}
		}
	})
}

// Each chart socket carries complete exchange snapshots for one spot interval.
// Closing the chart cancels the upstream subscription, including a pending dial.
func streamChart(request *http.Request, conn *websocket.Conn, store *storage.Store, counters *feedCounters, control *ingest.MarketControl) {
	params := request.URL.Query()
	id, err := strconv.ParseInt(params.Get("instrument_id"), 10, 64)
	interval := params.Get("interval")
	if err != nil || id <= 0 || (market.Interval(interval) == 0 && interval != "1w") {
		conn.Close(websocket.StatusPolicyViolation, "invalid bar subscription")
		return
	}
	ctx := conn.CloseRead(request.Context())
	kind, symbol, err := store.InstrumentTarget(ctx, id)
	if err != nil || kind != market.Spot {
		conn.Close(websocket.StatusPolicyViolation, "spot instrument required")
		return
	}
	operation, stop, enabled := control.Session(ctx, kind)
	if !enabled {
		conn.Close(websocket.StatusTryAgainLater, "market paused")
		return
	}
	defer stop()
	counters.subscribed.Add(1)
	defer counters.subscribed.Add(-1)
	client := binance.Client{HTTP: http.DefaultClient, Endpoint: binance.PublicEndpoint(kind)}
	err = client.BarStream(operation, []string{symbol}, interval, func(_ string, bar market.Bar) error {
		return writeFeed(operation, conn, bar)
	})
	if err != nil && ctx.Err() == nil {
		conn.Close(websocket.StatusTryAgainLater, "bar stream unavailable")
	}
}

func validKind(kind market.Kind) bool { return kind == market.Spot || kind == market.Perpetual }

func writeFeed(ctx context.Context, conn *websocket.Conn, message any) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, message)
}
