//go:build windows

package work_test

import (
	"syscall"
	"time"
	"unsafe"
)

type fileTime struct {
	low  uint32
	high uint32
}

var getProcessTimes = syscall.NewLazyDLL("kernel32.dll").NewProc("GetProcessTimes")

func processCPU() (time.Duration, bool) {
	handle, handleErr := syscall.GetCurrentProcess()
	if handleErr != nil {
		return 0, false
	}
	var creation, exit, kernelTime, userTime fileTime
	result, _, _ := getProcessTimes.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&creation)),
		uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kernelTime)),
		uintptr(unsafe.Pointer(&userTime)),
	)
	if result == 0 {
		return 0, false
	}
	return fileDuration(kernelTime) + fileDuration(userTime), true
}

func fileDuration(mark fileTime) time.Duration {
	ticks := uint64(mark.high)<<32 | uint64(mark.low)
	return time.Duration(ticks * 100)
}
