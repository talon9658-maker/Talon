package market

import (
	"math"
	"math/big"
	"slices"
)

type ValueArea struct {
	Low      float64 `json:"low"`
	High     float64 `json:"high"`
	Coverage float64 `json:"coverage"`
}

type TradeWindow struct {
	Status        string     `json:"status"`
	Expected      int        `json:"expected"`
	Complete      int        `json:"complete"`
	Buy           string     `json:"buy,omitempty"`
	Sell          string     `json:"sell,omitempty"`
	Net           string     `json:"net,omitempty"`
	BuyShare      *float64   `json:"buy_share,omitempty"`
	LargeShare    *float64   `json:"large_share,omitempty"`
	LargeNet      string     `json:"large_net,omitempty"`
	SmallNet      string     `json:"small_net,omitempty"`
	Diverges      bool       `json:"diverges"`
	ProfileStatus string     `json:"profile_status"`
	BinWidth      string     `json:"bin_width,omitempty"`
	VWAP          *float64   `json:"vwap,omitempty"`
	POC           *float64   `json:"poc,omitempty"`
	VA70          *ValueArea `json:"va70,omitempty"`
	VA90          *ValueArea `json:"va90,omitempty"`
	W70           *float64   `json:"w70,omitempty"`
	Bins          []PriceBin `json:"bins,omitempty"`
}

type ProfileMigration struct {
	Status           string   `json:"status"`
	Version          int      `json:"version"`
	From             int64    `json:"from"`
	To               int64    `json:"to"`
	PreviousComplete *int     `json:"previous_complete,omitempty"`
	PreviousExpected *int     `json:"previous_expected,omitempty"`
	PreviousStatus   string   `json:"previous_status,omitempty"`
	PreviousBinWidth string   `json:"previous_bin_width,omitempty"`
	PreviousPOC      *float64 `json:"previous_poc,omitempty"`
	Rate             *float64 `json:"rate"`
}

func CompareTradeProfiles(current, previous TradeWindow, from, to int64) ProfileMigration {
	result := ProfileMigration{Status: "CURRENT_UNAVAILABLE", Version: 1, From: from, To: to}
	if current.ProfileStatus != "OK" || current.POC == nil || current.BinWidth == "" {
		return result
	}
	result.Status = "PREVIOUS_UNAVAILABLE"
	result.PreviousComplete, result.PreviousExpected = &previous.Complete, &previous.Expected
	result.PreviousStatus = previous.ProfileStatus
	if previous.ProfileStatus != "OK" || previous.POC == nil || previous.BinWidth == "" {
		return result
	}
	result.PreviousBinWidth, result.PreviousPOC = previous.BinWidth, previous.POC
	if current.BinWidth != previous.BinWidth {
		result.Status = "INCOMPATIBLE_BINS"
		return result
	}
	shift := (*current.POC - *previous.POC) / *previous.POC
	if *previous.POC <= 0 || *current.POC <= 0 || math.IsNaN(shift) || math.IsInf(shift, 0) {
		return result
	}
	result.Status, result.Rate = "OK", &shift
	return result
}

func SummarizeTrades(rows []TradeMinute, from, to int64) TradeWindow {
	result := TradeWindow{Status: "GAP", Expected: int((to - from) / minuteMS), ProfileStatus: "GAP"}
	var buy, sell, quantity, largeBuy, largeSell, smallBuy, smallSell big.Rat
	bins := make(map[int64]*big.Rat)
	graded, profileOK := true, true
	var width string
	expectedStart := from
	for _, row := range rows {
		if row.OpenAt < from || row.OpenAt >= to || row.Status != "OK" {
			continue
		}
		if row.OpenAt != expectedStart {
			expectedStart = -minuteMS
		} else {
			expectedStart += minuteMS
		}
		result.Complete++
		addDecimal(&buy, row.Buy)
		addDecimal(&sell, row.Sell)
		addDecimal(&quantity, row.BaseVolume)
		if len(row.Thresholds) < 2 {
			graded = false
		} else {
			addDecimal(&largeBuy, row.LargeBuy)
			addDecimal(&largeSell, row.LargeSell)
			addDecimal(&smallBuy, row.SmallBuy)
			addDecimal(&smallSell, row.SmallSell)
		}
		if width == "" {
			width = row.BinWidth
		}
		if row.ProfileStatus != "OK" || row.BinWidth != width {
			profileOK = false
		}
		if profileOK {
			for _, bin := range row.Bins {
				if bins[bin.Index] == nil {
					if len(bins) >= 8192 {
						profileOK = false
						break
					}
					bins[bin.Index] = new(big.Rat)
				}
				addDecimal(bins[bin.Index], bin.Amount)
			}
		}
	}
	if result.Expected <= 0 || result.Complete != result.Expected || expectedStart != to {
		return result
	}
	result.Status = "OK"
	result.Buy, result.Sell, result.Net = exactDecimal(&buy), exactDecimal(&sell), exactDecimal(new(big.Rat).Sub(&buy, &sell))
	amount := new(big.Rat).Add(&buy, &sell)
	if amount.Sign() <= 0 || quantity.Sign() <= 0 {
		if graded && amount.Sign() == 0 && quantity.Sign() == 0 {
			result.LargeNet, result.SmallNet = "0", "0"
		}
		return result
	}
	share, _ := new(big.Rat).Quo(&buy, amount).Float64()
	result.BuyShare = &share
	vwap, _ := new(big.Rat).Quo(amount, &quantity).Float64()
	result.VWAP = &vwap
	if graded {
		share, _ := new(big.Rat).Quo(new(big.Rat).Add(&largeBuy, &largeSell), amount).Float64()
		result.LargeShare = &share
		large, small := new(big.Rat).Sub(&largeBuy, &largeSell), new(big.Rat).Sub(&smallBuy, &smallSell)
		result.LargeNet, result.SmallNet = exactDecimal(large), exactDecimal(small)
		largeFloat, _ := large.Float64()
		smallFloat, _ := small.Float64()
		result.Diverges = large.Sign()*small.Sign() < 0 && math.Abs(largeFloat) >= 100 && math.Abs(smallFloat) >= 100
	}
	if !profileOK || len(bins) == 0 {
		result.ProfileStatus = "INCOMPATIBLE"
		return result
	}
	unit, err := tradeDecimal(width)
	if err != nil {
		return result
	}
	step, _ := unit.Float64()
	keys := make([]int64, 0, len(bins))
	for key := range bins {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if keys[len(keys)-1]-keys[0] > 16384 {
		result.ProfileStatus = "BUDGET"
		return result
	}
	total := new(big.Rat)
	for _, value := range bins {
		total.Add(total, value)
	}
	if total.Cmp(&quantity) != 0 {
		result.ProfileStatus = "INCOMPATIBLE"
		return result
	}
	peak := keys[0]
	for _, key := range keys {
		cmp := bins[key].Cmp(bins[peak])
		if cmp > 0 || cmp == 0 && math.Abs((float64(key)+0.5)*step-vwap) < math.Abs((float64(peak)+0.5)*step-vwap) {
			peak = key
		}
		result.Bins = append(result.Bins, PriceBin{key, exactDecimal(bins[key])})
	}
	result.ProfileStatus, result.BinWidth = "OK", width
	poc := (float64(peak) + 0.5) * step
	result.POC = &poc
	result.VA70 = valueArea(bins, keys[0], keys[len(keys)-1], peak, step, total, 70)
	result.VA90 = valueArea(bins, keys[0], keys[len(keys)-1], peak, step, total, 90)
	widthRatio := 2 * (result.VA70.High - result.VA70.Low) / (result.VA70.High + result.VA70.Low)
	result.W70 = &widthRatio
	return result
}

func addDecimal(sum *big.Rat, value string) {
	if parsed, ok := new(big.Rat).SetString(value); ok {
		sum.Add(sum, parsed)
	}
}

func SessionCVD(rows []TradeMinute, from, to int64) (string, bool) {
	if to <= from || int64(len(rows)) != (to-from)/minuteMS {
		return "", false
	}
	var total big.Rat
	for index, row := range rows {
		if row.Status != "OK" || row.OpenAt != from+int64(index)*minuteMS {
			return "", false
		}
		addDecimal(&total, row.Net)
	}
	return exactDecimal(&total), true
}

func valueArea(bins map[int64]*big.Rat, minKey, maxKey, peak int64, step float64, total *big.Rat, percent int64) *ValueArea {
	left, right := peak, peak
	goal := new(big.Rat).Mul(total, big.NewRat(percent, 100))
	collected := new(big.Rat).Set(bins[peak])
	zero := new(big.Rat)
	for collected.Cmp(goal) < 0 && (left > minKey || right < maxKey) {
		below, above := bins[left-1], bins[right+1]
		if below == nil {
			below = zero
		}
		if above == nil {
			above = zero
		}
		if right == maxKey || left > minKey && below.Cmp(above) >= 0 {
			left--
			collected.Add(collected, below)
		} else {
			right++
			collected.Add(collected, above)
		}
	}
	fraction, _ := new(big.Rat).Quo(collected, total).Float64()
	return &ValueArea{Low: float64(left) * step, High: float64(right+1) * step, Coverage: fraction}
}
