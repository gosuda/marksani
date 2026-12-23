//go:build !windows && !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !android && !ios

package work_test

import "time"

func processCPU() (time.Duration, bool) {
	return 0, false
}
