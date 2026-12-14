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
