package market

import "math/big"

// Only storage serializes the per-minute histogram.
type TradeCheckpoint struct {
	Version int           `json:"version"`
	Bins    map[int]int64 `json:"bins"`
}

func (a *TradeAccumulator) newMinute(open int64, complete bool) *minuteTrades {
	return &minuteTrades{openAt: open, lastID: a.lastID, complete: complete, bins: make(map[int64]*big.Rat), amounts: make(map[int]int64), thresholds: a.thresholds}
}

// An incomplete prefix can establish continuity for subsequent minutes,
// but cannot qualify the hour for the rolling baseline.
func (a *TradeAccumulator) ResumeMinutes(rows []TradeMinute) {
	if len(rows) == 0 || a.lastID != 0 {
		return
	}
	last := rows[len(rows)-1]
	a.RestoreSequence(last.LastID)
	width, err := tradeDecimal(last.BinWidth)
	if last.LastID <= 0 || err != nil || last.Checkpoint == nil || last.Checkpoint.Version != TradeAmountHistogramVersion || last.Status != "OK" {
		return
	}
	next := last.OpenAt + minuteMS
	start := next - next%hourMS
	a.width = width
	a.lastAt = next
	a.freezeThresholds(start)
	a.current = a.newMinute(next, true)
	a.activeHour = hourAmounts{start: start, counts: make(map[int]int64)}
	hour := &a.activeHour
	if start == next {
		hour.full = true
		return
	}
	for i, row := range rows {
		if row.OpenAt != start+int64(i)*minuteMS || row.Status != "OK" || row.Checkpoint == nil || row.Checkpoint.Version != TradeAmountHistogramVersion || row.BinWidth != last.BinWidth {
			return
		}
		if i > 0 && (row.LastID != rows[i-1].LastID+row.Count || row.Count > 0 && row.FirstID != rows[i-1].LastID+1) {
			return
		}
		part := TradeAmountHour{OpenAt: start, Count: row.Count, Bins: row.Checkpoint.Bins}
		if part.Validate() != nil {
			return
		}
		for bin, n := range part.Bins {
			hour.counts[bin] += n
		}
		hour.count += row.Count
	}
	hour.full = len(hour.counts) <= maxTradeAmountBins
}

// Only consecutive aggregate IDs on both sides prove silence.
func (a *TradeAccumulator) FillSilentMinutes(trade Trade, received int64, save func(*TradeMinute) error) error {
	if a.current == nil || trade.ID != a.lastID+1 || trade.ObservedAt > received || trade.ObservedAt-a.current.openAt > 24*hourMS {
		return nil
	}
	open := trade.ObservedAt - trade.ObservedAt%minuteMS
	for a.current.openAt+minuteMS < open {
		next := a.current.openAt + minuteMS
		closed := a.current.finish(a.width, received)
		if next%hourMS == 0 {
			a.rollAmountHour(next, next, true)
		}
		a.lastAt = next
		a.current = a.newMinute(next, true)
		if err := save(closed); err != nil {
			return err
		}
	}
	return nil
}
