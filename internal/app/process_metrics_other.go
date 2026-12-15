//go:build !windows && !linux

package app

import "time"

func nativeProcessMetrics() (processMetrics, *time.Duration) { return processMetrics{}, nil }
