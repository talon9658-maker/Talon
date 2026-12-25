package ingest

import (
	"context"
	"sync"

	"talon/internal/market"
)

type MarketControl struct {
	mu      sync.Mutex
	markets map[market.Kind]*marketRun
}

type marketRun struct {
	active context.Context
	stop   context.CancelFunc
	wake   chan struct{}
}

func NewMarketControl(online bool, settings map[market.Kind]bool) *MarketControl {
	control := &MarketControl{markets: make(map[market.Kind]*marketRun)}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		control.markets[kind] = &marketRun{wake: make(chan struct{})}
		control.Set(kind, online && settings[kind])
	}
	return control
}

func (control *MarketControl) Set(kind market.Kind, enabled bool) {
	control.mu.Lock()
	defer control.mu.Unlock()
	run := control.markets[kind]
	if enabled && run.active == nil {
		run.active, run.stop = context.WithCancel(context.Background())
		close(run.wake)
	} else if !enabled && run.active != nil {
		run.stop()
		run.active, run.stop = nil, nil
		run.wake = make(chan struct{})
	}
}

func (control *MarketControl) Enabled(kind market.Kind) bool {
	if control == nil {
		return true
	}
	control.mu.Lock()
	defer control.mu.Unlock()
	return control.markets[kind].active != nil
}

func (control *MarketControl) Session(ctx context.Context, kind market.Kind) (context.Context, context.CancelFunc, bool) {
	if control == nil {
		session, cancel := context.WithCancel(ctx)
		return session, cancel, true
	}
	control.mu.Lock()
	defer control.mu.Unlock()
	active := control.markets[kind].active
	if active == nil {
		return nil, nil, false
	}
	session, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(active, cancel)
	return session, func() { stop(); cancel() }, true
}

func (control *MarketControl) wait(ctx context.Context, kind market.Kind) bool {
	control.mu.Lock()
	wake := control.markets[kind].wake
	control.mu.Unlock()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
		return ctx.Err() == nil
	}
}
