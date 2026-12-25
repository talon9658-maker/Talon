package market

import "strconv"

type ReplayedTradeHour struct {
	OpenAt               int64
	LargeNet, Width, POC *float64
	BinWidth             string
}

// TradeReplay takes a complete UTC archive day. The archive establishes both
// day boundaries; inside the day the live accumulator still verifies IDs.
type TradeReplay struct {
	accumulator *TradeAccumulator
	from, to    int64
	minutes     []TradeMinute
	hours       []ReplayedTradeHour
	histograms  []TradeAmountHour
}

func NewTradeReplay(tick string, from, to int64, previous []TradeAmountHour) *TradeReplay {
	a := NewTradeAccumulator(tick)
	a.RestoreAmountHours(previous)
	return &TradeReplay{accumulator: a, from: from, to: to}
}

func (replay *TradeReplay) Push(trade Trade) error {
	a := replay.accumulator
	if a.current == nil {
		price, err := tradeDecimal(trade.Price)
		if err != nil {
			return err
		}
		if err := a.setBinWidth(price); err != nil {
			return err
		}
		a.lastAt, a.lastID = replay.from, trade.ID-1
		a.freezeThresholds(replay.from)
		a.current = a.newMinute(replay.from, true)
		a.activeHour = hourAmounts{start: replay.from, full: true, counts: make(map[int]int64)}
		// An archive can start at ID 1, so close its empty prefix using the
		// verified date boundary before the normal sequence check takes over.
		if a.lastID == 0 {
			replay.closeThrough(trade.ObservedAt - trade.ObservedAt%minuteMS)
		}
	}
	if err := a.FillSilentMinutes(trade, replay.to, func(row *TradeMinute) error { replay.collect(row); return nil }); err != nil {
		return err
	}
	row, err := a.Push(trade, replay.to)
	if err == nil && row != nil {
		replay.collect(row)
	}
	return err
}

func (replay *TradeReplay) closeThrough(to int64) {
	a := replay.accumulator
	for a.current.openAt < to {
		next := a.current.openAt + minuteMS
		closed := a.current.finish(a.width, replay.to)
		if next%hourMS == 0 {
			a.lastAt = a.current.openAt
			a.rollAmountHour(next, next, true)
		}
		a.lastAt = next
		a.current = a.newMinute(next, true)
		replay.collect(closed)
	}
}

func (replay *TradeReplay) collect(row *TradeMinute) {
	if hour := replay.accumulator.TakeAmountHour(); hour != nil {
		replay.histograms = append(replay.histograms, *hour)
	}
	if len(replay.minutes) != 0 && replay.minutes[0].OpenAt/hourMS != row.OpenAt/hourMS {
		replay.minutes = replay.minutes[:0]
	}
	replay.minutes = append(replay.minutes, *row)
	end := row.OpenAt + minuteMS
	if end%hourMS != 0 {
		return
	}
	window := SummarizeTrades(replay.minutes, end-hourMS, end)
	replay.minutes = replay.minutes[:0]
	if window.Status != "OK" {
		return
	}
	var net *float64
	if value, err := strconv.ParseFloat(window.LargeNet, 64); err == nil {
		net = &value
	}
	if net != nil || window.W70 != nil {
		replay.hours = append(replay.hours, ReplayedTradeHour{end - hourMS, net, window.W70, window.POC, window.BinWidth})
	}
}

func (replay *TradeReplay) Finish() ([]ReplayedTradeHour, []TradeAmountHour) {
	if replay.accumulator.current != nil {
		replay.closeThrough(replay.to)
	}
	return replay.hours, replay.histograms
}
