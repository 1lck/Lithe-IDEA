//go:build darwin || linux

package editorview

import (
	"time"

	"golang.org/x/sys/unix"
)

// threadCPU is how long the calling thread has run on a processor. Time it waited for one, or
// slept, is not in it.
func threadCPU() (time.Duration, bool) {
	var spec unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_THREAD_CPUTIME_ID, &spec); err != nil {
		return 0, false
	}
	return time.Duration(spec.Nano()), true
}
