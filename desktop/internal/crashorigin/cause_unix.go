//go:build darwin || linux

package crashorigin

import (
	"cmp"
	"strconv"

	"golang.org/x/sys/unix"
)

// CauseName is the name developers know the cause by, such as SIGSEGV.
func (c Crash) CauseName() string {
	return cmp.Or(unix.SignalName(unix.Signal(c.Cause)), strconv.FormatUint(uint64(c.Cause), 10))
}
