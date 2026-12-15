package app

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var processMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

type windowsMemoryCounters struct {
	Size, PageFaultCount                 uint32
	PeakWorkingSet, WorkingSet           uintptr
	PeakPagedPool, PagedPool             uintptr
	PeakNonPagedPool, NonPagedPool       uintptr
	Pagefile, PeakPagefile, PrivateUsage uintptr
}

func nativeProcessMetrics() (processMetrics, *time.Duration) {
	handle := windows.CurrentProcess()
	var metrics processMetrics
	var memory windowsMemoryCounters
	memory.Size = uint32(unsafe.Sizeof(memory))
	if err := processMemoryInfo.Find(); err == nil {
		if success, _, _ := processMemoryInfo.Call(uintptr(handle), uintptr(unsafe.Pointer(&memory)), uintptr(memory.Size)); success != 0 {
			workingSet, private := uint64(memory.WorkingSet), uint64(memory.PrivateUsage)
			metrics.WorkingSetBytes, metrics.PrivateBytes = &workingSet, &private
		}
	}
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil {
		return metrics, nil
	}
	ticks := func(value windows.Filetime) uint64 { return uint64(value.HighDateTime)<<32 | uint64(value.LowDateTime) }
	cpu := time.Duration(ticks(kernel)+ticks(user)) * 100 * time.Nanosecond
	return metrics, &cpu
}
