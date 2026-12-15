package app

import (
	"testing"
	"time"
)

func TestWindowsProcessSamplerUsesNativeCounters(t *testing.T) {
	var sampler processSampler
	first := sampler.sample()
	if first.CPUPercent != nil || first.CPUWindowMs != nil {
		t.Fatalf("first sample falsely reports aggregate CPU: %+v", first)
	}
	if first.WorkingSetBytes == nil || *first.WorkingSetBytes == 0 || first.PrivateBytes == nil || *first.PrivateBytes == 0 {
		t.Fatalf("native memory counters not returned: %+v", first)
	}
	sampler.previous = sampler.previous.Add(-2 * time.Second)
	second := sampler.sample()
	if second.CPUPercent == nil || *second.CPUPercent < 0 || second.CPUWindowMs == nil || *second.CPUWindowMs < 2000 {
		t.Fatalf("CPU rate unavailable after the sample window: %+v", second)
	}
}
