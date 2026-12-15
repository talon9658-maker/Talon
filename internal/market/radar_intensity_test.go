package market

import (
	"slices"
	"testing"
)

func TestRadarIntensityRequiresHourlyCoverageAndBothMarketFactors(t *testing.T) {
	end := 300000 * RadarHour
	bars := make([]Bar, radarMinHours+2)
	for index := range bars {
		open := end - int64(len(bars)-index)*RadarHour
		bars[index] = Bar{OpenAt: open, AvailableAt: open + RadarHour, Closed: true, Close: "100", QuoteVolume: "1000"}
	}
	for _, test := range []struct {
		name    string
		bars    []Bar
		ready   bool
		samples int
	}{
		{"at coverage threshold without OI", bars, true, 648},
		{"one historical return short", bars[1:], false, 647},
		{"cannot bridge newest hourly gap", append(slices.Clone(bars[:len(bars)-2]), bars[len(bars)-1]), false, 647},
		{"must not reuse last hour when latest is missing", bars[:len(bars)-1], false, 648},
	} {
		t.Run(test.name, func(t *testing.T) {
			view := MeasureRadarIntensity(test.bars, nil, end, end)
			if (view.Value != nil) != test.ready || view.Factors[0].Samples != test.samples || view.Factors[2].Rank != nil {
				t.Fatalf("intensity: %+v", view)
			}
			if test.ready && (*view.Value != 50 || !slices.Equal(view.Winners, []string{"absolute_return", "quote_volume"})) {
				t.Fatalf("tied rank: %+v", view)
			}
		})
	}
}
