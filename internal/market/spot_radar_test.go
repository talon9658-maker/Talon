package market

import "testing"

func TestSpotScoresAndPreviewAreIndependent(t *testing.T) {
	end := 100 * RadarHour
	bars := make([]Bar, 25)
	for i := range bars {
		start := end - int64(25-i)*RadarHour
		bars[i] = Bar{OpenAt: start, AvailableAt: start + RadarHour, Closed: true, Open: "10", Close: "11", High: "12", Low: "9", QuoteVolume: "100"}
	}
	var spot SpotRadar
	spot.Score(bars[1:], end, end, nil, nil, nil, nil, nil)
	if spot.PreviewSamples != 23 || spot.PreviewOpportunity.Value != nil || spot.PreviewRisk.Value != nil {
		t.Fatalf("too few samples: %+v", spot)
	}
	spot.Score(bars, end, end, nil, nil, nil, nil, nil)
	if spot.PreviewOpportunity.Value == nil || spot.PreviewRisk.Value == nil || spot.Opportunity.Value != nil || spot.Risk.Value != nil {
		t.Fatalf("preview leaked into full scores: %+v", spot)
	}
	bars[24].AvailableAt++
	score := 50.0
	spot.Score(bars, end, end, &score, &score, &score, &score, &score)
	if spot.PreviewRisk.Value != nil || spot.PreviewOpportunity.Value != nil || spot.Opportunity.Value == nil || *spot.Opportunity.Value != 50 || spot.Risk.Value == nil || *spot.Risk.Value != 50 {
		t.Fatalf("expected full spot scores without derivatives or news: %+v", spot)
	}
}
