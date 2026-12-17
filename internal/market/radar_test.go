package market

import "testing"

func TestOpportunityAndRiskCannotCancelEachOther(t *testing.T) {
	value := 90.0
	opportunity := ScoreRadar([]Factor{{Key: "technical", Score: &value, Weight: 20, Required: true}, {Key: "flow", Score: &value, Weight: 35, Required: true}, {Key: "distribution", Score: &value, Weight: 25, Required: true}, {Key: "oi", Weight: 10}, {Key: "news", Weight: 10}})
	risk := ScoreRadar([]Factor{{Key: "sale", Score: &value, Weight: 30, Required: true}, {Key: "depth", Score: &value, Weight: 30, Required: true}, {Key: "funding", Score: &value, Weight: 20}, {Key: "news", Weight: 20}})
	if opportunity.Value == nil || risk.Value == nil || *opportunity.Value != 90 || *risk.Value != 90 {
		t.Fatalf("scores: %+v %+v", opportunity, risk)
	}
	risk.Factors[1].Score = nil
	if score := ScoreRadar(risk.Factors); score.Value != nil || len(score.Missing) != 2 {
		t.Fatalf("missing factor: %+v", score)
	}
}

func TestRadarScoreReportsCoverageAndRequiresCoreFactors(t *testing.T) {
	technical, flow, distribution, oi, positiveNews := 80.0, 90.0, 70.0, 50.0, 100.0
	opportunity := ScoreRadar([]Factor{
		{Key: "technical", Score: &technical, Weight: 20, Required: true},
		{Key: "flow", Score: &flow, Weight: 35, Required: true},
		{Key: "distribution", Score: &distribution, Weight: 25, Required: true},
		{Key: "oi", Score: &oi, Weight: 10},
		{Key: "positive_news", Score: &positiveNews, Weight: 10},
	})
	if opportunity.Value == nil || *opportunity.Value != 80 || opportunity.Coverage != 1 || len(opportunity.Missing) != 0 {
		t.Fatalf("complete opportunity score: %+v", opportunity)
	}

	positiveNews = 0
	partial := ScoreRadar([]Factor{
		{Key: "technical", Score: &technical, Weight: 20, Required: true},
		{Key: "flow", Score: &flow, Weight: 35, Required: true},
		{Key: "distribution", Score: &distribution, Weight: 25, Required: true},
		{Key: "oi", Weight: 10},
		{Key: "positive_news", Score: nil, Weight: 10},
	})
	if partial.Value == nil || partial.Coverage != .8 || len(partial.Missing) != 2 || partial.Missing[0] != "oi" || partial.Missing[1] != "positive_news" {
		t.Fatalf("optional evidence should preserve a partial score and expose gaps: %+v", partial)
	}

	missingCore := ScoreRadar([]Factor{
		{Key: "technical", Score: nil, Weight: 20, Required: true},
		{Key: "flow", Score: &flow, Weight: 35, Required: true},
		{Key: "distribution", Score: &distribution, Weight: 25, Required: true},
		{Key: "oi", Score: &oi, Weight: 10},
		{Key: "positive_news", Score: &positiveNews, Weight: 10},
	})
	if missingCore.Value != nil || missingCore.Coverage != .8 || len(missingCore.Missing) != 1 || missingCore.Missing[0] != "technical" {
		t.Fatalf("missing required evidence must suppress the score: %+v", missingCore)
	}

	lowCoverage := ScoreRadar([]Factor{
		{Key: "sale", Score: &flow, Weight: 30, Required: true},
		{Key: "depth", Score: &distribution, Weight: 30, Required: true},
		{Key: "funding", Weight: 20},
		{Key: "negative_news", Weight: 20},
	})
	if lowCoverage.Value != nil || lowCoverage.Coverage != .6 {
		t.Fatalf("coverage below threshold must suppress the score: %+v", lowCoverage)
	}
}

func TestBehaviorEvidenceUsesCompatibleWindows(t *testing.T) {
	low, high := 85., 10.
	seven := make([]Bar, 7)
	for index := range seven {
		seven[index] = Bar{OpenAt: int64(index+1) * 86400000, High: "105", Low: "100", Closed: true}
	}
	width, narrow, oldPOC, newPOC := .06, .03, 104., 103.
	quantile, volume, positive, sell, ratio := 100., 200., 50., -50., 2.5
	current := BehaviorHour{Width: &narrow, LargeNet: &sell, POC: &newPOC, VolumeRatio: &ratio, BinWidth: "1"}
	previous := BehaviorHour{Width: &width, LargeNet: &sell, POC: &oldPOC, BinWidth: "1"}
	result := BehaviorSignals(&low, seven, &quantile, &positive, &volume, current, previous)
	if result.Accumulation == nil || !*result.Accumulation || result.Distribution == nil || *result.Distribution {
		t.Fatalf("accumulation %+v", result)
	}
	result = BehaviorSignals(&high, seven, &quantile, &positive, &volume, current, previous)
	if result.Distribution == nil || !*result.Distribution {
		t.Fatalf("distribution %+v", result)
	}
	previous.BinWidth = "2"
	result = BehaviorSignals(&high, seven, &quantile, &positive, &volume, current, previous)
	if result.Distribution != nil || result.Accumulation != nil {
		t.Fatalf("incompatible bins evaluated signals: %+v", result)
	}
}
