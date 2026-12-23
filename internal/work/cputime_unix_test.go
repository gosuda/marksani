//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly || android || ios

package work_test

import (
	"syscall"
	"time"
)

func processCPU() (time.Duration, bool) {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0, false
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano()), true
}
