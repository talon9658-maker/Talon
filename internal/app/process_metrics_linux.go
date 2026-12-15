package app

import (
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func nativeProcessMetrics() (processMetrics, *time.Duration) {
	var metrics processMetrics
	if raw, err := os.ReadFile("/proc/self/statm"); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) >= 2 {
			if pages, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				resident := pages * uint64(os.Getpagesize())
				metrics.WorkingSetBytes = &resident
			}
		}
	}
	var usage unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &usage); err != nil {
		return metrics, nil
	}
	cpu := time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
	return metrics, &cpu
}
