package market

import (
	"errors"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type DepthLevel [2]string

type DepthSnapshot struct {
	Last int64        `json:"lastUpdateId"`
	Bids []DepthLevel `json:"bids"`
	Asks []DepthLevel `json:"asks"`
}

type DepthUpdate struct {
	Symbol   string       `json:"s"`
	First    int64        `json:"U"`
	Last     int64        `json:"u"`
	Previous int64        `json:"pu"`
	At       int64        `json:"E"`
	Bids     []DepthLevel `json:"b"`
	Asks     []DepthLevel `json:"a"`
}

var ErrDepthGap = errors.New("depth sequence gap")

type DepthBook struct {
	kind                  Kind
	tick                  *big.Rat
	scale                 float64
	last                  int64
	bridged               bool
	lastAt                int64
	lowestBid, highestAsk int64
	bids, asks            map[int64]float64
}

func NewDepthBook(kind Kind, tick string, snapshot DepthSnapshot) (*DepthBook, error) {
	unit, err := tradeDecimal(tick)
	if err != nil {
		return nil, err
	}
	limit := 1000
	if kind == Spot {
		limit = 5000
	}
	if snapshot.Last <= 0 || len(snapshot.Bids) == 0 || len(snapshot.Asks) == 0 || len(snapshot.Bids) > limit || len(snapshot.Asks) > limit {
		return nil, errors.New("invalid depth snapshot")
	}
	if kind == Spot {
		// Resting orders may predate a tick increase. Keep their exact price
		// keys for subsequent updates and cancellations.
		precision := priceDecimals(tick)
		for _, levels := range [][]DepthLevel{snapshot.Bids, snapshot.Asks} {
			for _, level := range levels {
				precision = max(precision, priceDecimals(level[0]))
			}
		}
		if precision > 24 {
			return nil, errors.New("invalid depth price precision")
		}
		denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(precision)), nil)
		unit.SetFrac(big.NewInt(1), denominator)
	}
	scale, _ := unit.Float64()
	book := &DepthBook{kind: kind, tick: unit, scale: scale, last: snapshot.Last, lowestBid: math.MaxInt64, bids: map[int64]float64{}, asks: map[int64]float64{}}
	for _, side := range []struct {
		bid    bool
		levels []DepthLevel
		values map[int64]float64
	}{{true, snapshot.Bids, book.bids}, {false, snapshot.Asks, book.asks}} {
		for _, level := range side.levels {
			price, qty, err := book.level(level)
			if err != nil || qty <= 0 || side.values[price] != 0 {
				return nil, errors.New("invalid depth level in snapshot")
			}
			side.values[price] = qty
			if side.bid {
				book.lowestBid = min(book.lowestBid, price)
			} else {
				book.highestAsk = max(book.highestAsk, price)
			}
		}
	}
	if _, _, err := book.top(); err != nil {
		return nil, err
	}
	return book, nil
}

func priceDecimals(price string) int {
	_, fraction, _ := strings.Cut(price, ".")
	return len(strings.TrimRight(fraction, "0"))
}

func (book *DepthBook) level(level DepthLevel) (int64, float64, error) {
	price, err := tradeDecimal(level[0])
	if err != nil || !barDecimal.MatchString(level[1]) {
		return 0, 0, errors.New("invalid depth decimal")
	}
	price.Quo(price, book.tick)
	if !price.IsInt() || !price.Num().IsInt64() {
		return 0, 0, errors.New("depth price is off tick")
	}
	amount, err := strconv.ParseFloat(level[1], 64)
	return price.Num().Int64(), amount, err
}

func (book *DepthBook) Apply(update DepthUpdate) (bool, error) {
	if update.First <= 0 || update.Last < update.First || update.At <= 0 {
		return false, ErrDepthGap
	}
	if book.bridged || book.kind == Spot {
		if update.Last <= book.last {
			return false, nil
		}
	} else if update.Last < book.last {
		return false, nil
	}
	if book.bridged && update.At < book.lastAt {
		return false, ErrDepthGap
	}
	if book.kind == Spot {
		if update.First > book.last+1 || update.Last < book.last+1 {
			return false, ErrDepthGap
		}
	} else if book.bridged {
		if update.Previous != book.last {
			return false, ErrDepthGap
		}
	} else if update.First > book.last || update.Last < book.last {
		return false, ErrDepthGap
	}
	for _, side := range []struct {
		bid    bool
		levels []DepthLevel
		values map[int64]float64
	}{{true, update.Bids, book.bids}, {false, update.Asks, book.asks}} {
		for _, level := range side.levels {
			price, qty, err := book.level(level)
			if err != nil {
				return false, err
			}
			if side.bid && price < book.lowestBid || !side.bid && price > book.highestAsk {
				continue
			}
			if qty == 0 {
				delete(side.values, price)
			} else {
				side.values[price] = qty
			}
		}
		if len(side.values) > 6500 || book.kind != Spot && len(side.values) > 1500 {
			return false, ErrDepthGap
		}
	}
	if _, _, err := book.top(); err != nil {
		return false, err
	}
	book.last, book.bridged, book.lastAt = update.Last, true, update.At
	return true, nil
}

func (book *DepthBook) top() (int64, int64, error) {
	var bid int64
	ask := int64(math.MaxInt64)
	for price := range book.bids {
		bid = max(bid, price)
	}
	for price := range book.asks {
		ask = min(ask, price)
	}
	if bid <= 0 || ask == math.MaxInt64 || bid >= ask {
		return 0, 0, errors.New("empty or crossed order book")
	}
	return bid, ask, nil
}

type DepthBand struct {
	BasisPoints int      `json:"basis_points"`
	Covered     bool     `json:"covered"`
	Bid         *float64 `json:"bid,omitempty"`
	Ask         *float64 `json:"ask,omitempty"`
	Imbalance   *float64 `json:"imbalance,omitempty"`
	BidDrop5m   *float64 `json:"bid_drop_5m,omitempty"`
}

type BookLevel struct {
	Price    float64 `json:"price"`
	Quantity float64 `json:"quantity"`
}

func (book *DepthBook) nearest(levels map[int64]float64, bid bool) []BookLevel {
	prices := make([]int64, 0, len(levels))
	for price := range levels {
		prices = append(prices, price)
	}
	slices.Sort(prices)
	if bid {
		slices.Reverse(prices)
	}
	result := make([]BookLevel, min(20, len(prices)))
	for i := range result {
		result[i] = BookLevel{Price: float64(prices[i]) * book.scale, Quantity: levels[prices[i]]}
	}
	return result
}

type DepthView struct {
	Bids            []BookLevel `json:"bids,omitempty"`
	Asks            []BookLevel `json:"asks,omitempty"`
	Status          string      `json:"status"`
	ObservedAt      int64       `json:"observed_at,omitempty"`
	AvailableAt     int64       `json:"available_at,omitempty"`
	Last            int64       `json:"sequence,omitempty"`
	Bid             float64     `json:"bid,omitempty"`
	Ask             float64     `json:"ask,omitempty"`
	Mid             float64     `json:"mid,omitempty"`
	Spread          float64     `json:"spread,omitempty"`
	LowestBid       float64     `json:"lowest_bid,omitempty"`
	HighestAsk      float64     `json:"highest_ask,omitempty"`
	ContinuousSince int64       `json:"continuous_since,omitempty"`
	Bands           []DepthBand `json:"bands"`
}

func (book *DepthBook) CoversOnePercent() bool {
	bid, ask, err := book.top()
	mid := (float64(bid) + float64(ask)) / 2
	return err == nil && mid*0.99 >= float64(book.lowestBid) && mid*1.01 <= float64(book.highestAsk)
}

func (book *DepthBook) View(received int64) DepthView {
	if !book.bridged {
		return DepthView{Status: "WARMUP"}
	}
	bid, ask, err := book.top()
	if err != nil {
		return DepthView{Status: "GAP"}
	}
	mid := (float64(bid) + float64(ask)) / 2
	view := DepthView{Status: "OK", ObservedAt: book.lastAt, AvailableAt: received, Last: book.last, Bid: float64(bid) * book.scale, Ask: float64(ask) * book.scale, Mid: mid * book.scale, Spread: float64(ask-bid) / mid, LowestBid: float64(book.lowestBid) * book.scale, HighestAsk: float64(book.highestAsk) * book.scale}
	view.Bids = book.nearest(book.bids, true)
	view.Asks = book.nearest(book.asks, false)
	for _, points := range []int{10, 50, 100, 200, 500, 1000} {
		fraction := float64(points) / 10000
		left, right := math.Ceil(mid*(1-fraction)), math.Floor(mid*(1+fraction))
		band := DepthBand{BasisPoints: points, Covered: left >= float64(book.lowestBid) && right <= float64(book.highestAsk)}
		if band.Covered {
			var buy, sell float64
			for price, qty := range book.bids {
				if float64(price) >= left {
					buy += float64(price) * book.scale * qty
				}
			}
			for price, qty := range book.asks {
				if float64(price) <= right {
					sell += float64(price) * book.scale * qty
				}
			}
			band.Bid, band.Ask = &buy, &sell
			if buy+sell > 0 {
				value := (buy - sell) / (buy + sell)
				band.Imbalance = &value
			}
		}
		view.Bands = append(view.Bands, band)
	}
	return view
}

type DepthCache struct {
	mu    sync.RWMutex
	views map[int64]DepthView
}

func FreshDepth(view DepthView, asOf int64) bool {
	return view.Status == "OK" && freshTimestamp(view.AvailableAt, asOf, 15*time.Second) && freshTimestamp(view.ObservedAt, asOf, 20*time.Second)
}

func NewDepthCache() *DepthCache { return &DepthCache{views: map[int64]DepthView{}} }
func (cache *DepthCache) Set(id int64, view DepthView) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.views[id] = view
}
func (cache *DepthCache) Delete(id int64) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	delete(cache.views, id)
}
func (cache *DepthCache) Get(id, now int64) DepthView {
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	view, ok := cache.views[id]
	if !ok {
		return DepthView{Status: "WARMUP"}
	}
	if view.Status == "OK" && !FreshDepth(view, now) {
		return DepthView{Status: "STALE", ObservedAt: view.ObservedAt, AvailableAt: view.AvailableAt}
	}
	return view
}
