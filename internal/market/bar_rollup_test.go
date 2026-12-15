package market

import "testing"

func TestBarRollupRejectsGapsAndUsesExactVolume(t *testing.T) {
	const minute = 60000
	const from = 30000000
	var rows []Bar
	for offset := int64(0); offset < 5; offset++ {
		rows = append(rows, Bar{OpenAt: from + offset*minute, AvailableAt: from + (offset+1)*minute, Closed: true, Open: "10", High: "12", Low: "9", Close: "11", BaseVolume: "0.100000000000000000000001", QuoteVolume: "1.20"})
	}
	rows[1].High = "19"
	rows[3].Low = "5"
	rows[4].Close = "12"
	end := int64(from + 5*minute)
	bar, ok := RollupBars(rows, from, minute, 5*minute, end)
	if !ok || bar.High != "19" || bar.Low != "5" || bar.Open != "10" || bar.Close != "12" || bar.BaseVolume != "0.500000000000000000000005" || bar.QuoteVolume != "6" || bar.AvailableAt != end {
		t.Fatalf("rollup: %+v %v", bar, ok)
	}
	if _, ok := RollupBars(rows, from, minute, 5*minute, end-1); ok {
		t.Fatal("future minute was used")
	}
	rows[2].OpenAt++
	if _, ok := RollupBars(rows, from, minute, 5*minute, end); ok {
		t.Fatal("misaligned or missing minute was used")
	}
}
