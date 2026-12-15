package app

import (
	"runtime"
	"sync"
	"time"
)

type processMetrics struct {
	WorkingSetBytes *uint64  `json:"working_set_bytes"`
	PrivateBytes    *uint64  `json:"private_bytes"`
	CPUPercent      *float64 `json:"cpu_percent_of_host_capacity"`
	CPUWindowMs     *int64   `json:"cpu_window_ms"`
}

type processSampler struct {
	mu       sync.Mutex
	previous time.Time
	priorCPU time.Duration
	cached   processMetrics
}

func (sampler *processSampler) sample() processMetrics {
	sampler.mu.Lock()
	defer sampler.mu.Unlock()
	if !sampler.previous.IsZero() && time.Since(sampler.previous) < time.Second {
		return sampler.cached
	}
	resource, cpu := nativeProcessMetrics()
	now := time.Now()
	if cpu != nil {
		if !sampler.previous.IsZero() && *cpu >= sampler.priorCPU {
			window := now.Sub(sampler.previous)
			percent := 100 * float64(*cpu-sampler.priorCPU) / (float64(window) * float64(runtime.NumCPU()))
			windowMs := window.Milliseconds()
			resource.CPUPercent, resource.CPUWindowMs = &percent, &windowMs
		}
		sampler.previous, sampler.priorCPU = now, *cpu
	} else {
		sampler.previous = time.Time{}
	}
	sampler.cached = resource
	return resource
}
