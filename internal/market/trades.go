package market

import (
	"errors"
	"math"
	"math/big"
	"slices"
	"time"
)

type Trade struct {
	Symbol     string
	ID         int64
	ObservedAt int64
	Price      string
	Quantity   string
	BuyerMaker bool
}

type PriceBin struct {
	Index  int64  `json:"index"`
	Amount string `json:"amount"`
}

type TradeMinute struct {
	Recovered        int64            `json:"recovered,omitempty"`
	Checkpoint       *TradeCheckpoint `json:"-"`
	OpenAt           int64            `json:"open_at"`
	AvailableAt      int64            `json:"available_at"`
	FirstID          int64            `json:"first_id"`
	LastID           int64            `json:"last_id"`
	Count            int64            `json:"count"`
	Status           string           `json:"status"`
	Buy              string           `json:"buy"`
	Sell             string           `json:"sell"`
	Net              string           `json:"net"`
	BaseVolume       string           `json:"base_volume"`
	LargeBuy         string           `json:"large_buy,omitempty"`
	LargeSell        string           `json:"large_sell,omitempty"`
	SmallBuy         string           `json:"small_buy,omitempty"`
	SmallSell        string           `json:"small_sell,omitempty"`
	Thresholds       []float64        `json:"thresholds,omitempty"`
	ThresholdVersion int              `json:"threshold_version,omitempty"`
	ThresholdHour    int64            `json:"threshold_hour,omitempty"`
	BinWidth         string           `json:"bin_width"`
	ProfileStatus    string           `json:"profile_status"`
	Bins             []PriceBin       `json:"bins"`
}

type minuteTrades struct {
	recovered                                                     int64
	amounts                                                       map[int]int64
	openAt, firstID, lastID, count                                int64
	complete                                                      bool
	buy, sell, quantity, largeBuy, largeSell, smallBuy, smallSell big.Rat
	bins                                                          map[int64]*big.Rat
	binOverflow                                                   bool
	thresholds                                                    []float64
}

type hourAmounts struct {
	start  int64
	full   bool
	counts map[int]int64
	count  int64
}

type TradeAccumulator struct {
	tick             string
	width            *big.Rat
	lastID, lastAt   int64
	current          *minuteTrades
	hours            []hourAmounts
	activeHour       hourAmounts
	closedAmountHour *TradeAmountHour
	thresholds       []float64
}

func NewTradeAccumulator(tick string) *TradeAccumulator { return &TradeAccumulator{tick: tick} }

func (accumulator *TradeAccumulator) LastTradeID() int64 { return accumulator.lastID }

func (accumulator *TradeAccumulator) RestoreSequence(lastID int64) {
	if accumulator.lastID == 0 && lastID > 0 {
		accumulator.lastID = lastID
	}
}

const minuteMS = int64(time.Minute / time.Millisecond)
const hourMS = 60 * minuteMS
const amountRatio = 1.02

func (accumulator *TradeAccumulator) PushRecovered(trade Trade, received int64) (*TradeMinute, error) {
	previous := accumulator.lastID
	row, err := accumulator.Push(trade, received)
	if err == nil && accumulator.lastID > previous {
		accumulator.current.recovered++
	}
	return row, err
}

func (accumulator *TradeAccumulator) Push(trade Trade, received int64) (*TradeMinute, error) {
	if trade.ID <= accumulator.lastID && accumulator.lastID != 0 {
		return nil, nil
	}
	if trade.ID <= 0 || trade.ObservedAt <= 0 || trade.ObservedAt > received || trade.ObservedAt < accumulator.lastAt {
		return nil, errors.New("invalid trade sequence or timestamp")
	}
	price, err := tradeDecimal(trade.Price)
	if err != nil {
		return nil, err
	}
	quantity, err := tradeDecimal(trade.Quantity)
	if err != nil {
		return nil, err
	}
	amount := new(big.Rat).Mul(price, quantity)
	open := trade.ObservedAt - trade.ObservedAt%minuteMS
	continuous := accumulator.lastID != 0 && trade.ID == accumulator.lastID+1
	var closed *TradeMinute
	minuteContinuous := continuous && accumulator.current != nil && open-accumulator.current.openAt <= minuteMS
	if !minuteContinuous && accumulator.lastID != 0 {
		if accumulator.current != nil {
			accumulator.current.complete = false
		}
		accumulator.activeHour.full = false
	}
	newHour := trade.ObservedAt - trade.ObservedAt%hourMS
	if accumulator.activeHour.start != newHour {
		accumulator.rollAmountHour(newHour, trade.ObservedAt, minuteContinuous)
	}
	if accumulator.width == nil {
		if err := accumulator.setBinWidth(price); err != nil {
			return nil, err
		}
	}
	if accumulator.current == nil || accumulator.current.openAt != open {
		if accumulator.current != nil {
			closed = accumulator.current.finish(accumulator.width, received)
		}
		accumulator.current = accumulator.newMinute(open, minuteContinuous)
	}
	accumulator.lastID, accumulator.lastAt = trade.ID, trade.ObservedAt
	active := accumulator.current
	if active.count == 0 {
		active.firstID = trade.ID
	}
	active.lastID = trade.ID
	active.count++
	active.quantity.Add(&active.quantity, quantity)
	amountFloat, _ := amount.Float64()
	hour := &accumulator.activeHour
	if hour.full {
		bin := amountHistogramBin(amountFloat)
		if hour.counts[bin] == 0 && len(hour.counts) >= maxTradeAmountBins {
			hour.full = false
			hour.counts = nil
		} else {
			hour.count++
			hour.counts[bin]++
			active.amounts[bin]++
		}
	}
	if trade.BuyerMaker {
		active.sell.Add(&active.sell, amount)
		if len(active.thresholds) > 0 && amountFloat >= active.thresholds[1] {
			active.largeSell.Add(&active.largeSell, amount)
		}
		if len(active.thresholds) > 0 && amountFloat < active.thresholds[0] {
			active.smallSell.Add(&active.smallSell, amount)
		}
	} else {
		active.buy.Add(&active.buy, amount)
		if len(active.thresholds) > 0 && amountFloat >= active.thresholds[1] {
			active.largeBuy.Add(&active.largeBuy, amount)
		}
		if len(active.thresholds) > 0 && amountFloat < active.thresholds[0] {
			active.smallBuy.Add(&active.smallBuy, amount)
		}
	}
	position := new(big.Rat).Quo(price, accumulator.width)
	bin := new(big.Int).Quo(position.Num(), position.Denom())
	if !bin.IsInt64() {
		active.binOverflow = true
	} else if total := active.bins[bin.Int64()]; total != nil {
		total.Add(total, quantity)
	} else if len(active.bins) >= 512 {
		active.binOverflow = true
	} else {
		active.bins[bin.Int64()] = new(big.Rat).Set(quantity)
	}
	return closed, nil
}

func (accumulator *TradeAccumulator) setBinWidth(price *big.Rat) error {
	tick, err := tradeDecimal(accumulator.tick)
	if err != nil {
		return err
	}
	unit := new(big.Rat).Quo(price, tick)
	unit.Quo(unit, big.NewRat(1000, 1))
	units := new(big.Int).Quo(unit.Num(), unit.Denom())
	if units.Sign() == 0 {
		units.SetInt64(1)
	}
	accumulator.width = new(big.Rat).Mul(tick, new(big.Rat).SetInt(units))
	return nil
}

func tradeDecimal(text string) (*big.Rat, error) {
	if !barDecimal.MatchString(text) {
		return nil, errors.New("invalid trade decimal")
	}
	value, _ := new(big.Rat).SetString(text)
	if value.Sign() <= 0 {
		return nil, errors.New("nonpositive trade decimal")
	}
	return value, nil
}

func exactDecimal(value *big.Rat) string {
	text := value.FloatString(48)
	end := len(text)
	for end > 0 && text[end-1] == '0' {
		end--
	}
	if text[end-1] == '.' {
		end--
	}
	return text[:end]
}

func (minute *minuteTrades) finish(width *big.Rat, at int64) *TradeMinute {
	result := &TradeMinute{OpenAt: minute.openAt, AvailableAt: at, FirstID: minute.firstID, LastID: minute.lastID, Count: minute.count, Status: "OK", Buy: exactDecimal(&minute.buy), Sell: exactDecimal(&minute.sell), Net: exactDecimal(new(big.Rat).Sub(&minute.buy, &minute.sell)), BaseVolume: exactDecimal(&minute.quantity), BinWidth: exactDecimal(width), ProfileStatus: "OK", Bins: []PriceBin{}}
	result.Recovered = minute.recovered
	if !minute.complete {
		result.Status = "GAP"
		result.ProfileStatus = "GAP"
		return result
	}
	result.Checkpoint = &TradeCheckpoint{Version: TradeAmountHistogramVersion, Bins: minute.amounts}
	if len(minute.thresholds) > 0 {
		result.Thresholds = minute.thresholds
		result.ThresholdVersion = TradeAmountHistogramVersion
		result.ThresholdHour = minute.openAt - minute.openAt%hourMS
		result.LargeBuy, result.LargeSell = exactDecimal(&minute.largeBuy), exactDecimal(&minute.largeSell)
		result.SmallBuy, result.SmallSell = exactDecimal(&minute.smallBuy), exactDecimal(&minute.smallSell)
	}
	if minute.binOverflow {
		result.ProfileStatus = "BUDGET"
		return result
	}
	keys := make([]int64, 0, len(minute.bins))
	for key := range minute.bins {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		result.Bins = append(result.Bins, PriceBin{key, exactDecimal(minute.bins[key])})
	}
	return result
}

func tradeThresholds(hours []hourAmounts) []float64 {
	if len(hours) != 24 {
		return nil
	}
	counts := map[int]int64{}
	var count int64
	for _, hour := range hours {
		if !hour.full {
			return nil
		}
		count += hour.count
		for bin, qty := range hour.counts {
			counts[bin] += qty
		}
	}
	keys := make([]int, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if count < 200 {
		return nil
	}
	floors := []float64{0, 100, 500, 1000}
	result := make([]float64, 0, 4)
	for index, percentile := range []float64{0.80, 0.95, 0.99, 0.999} {
		if float64(count)*(1-percentile) < 9.999999 {
			break
		}
		rank := int64(math.Ceil(float64(count) * percentile))
		var seen int64
		for _, key := range keys {
			seen += counts[key]
			if seen >= rank {
				result = append(result, max(floors[index], math.Pow(amountRatio, float64(key+1))))
				break
			}
		}
	}
	if len(result) < 2 {
		return nil
	}
	return result
}
