//go:build cgo

package nativeplugin

import (
	"errors"
	"testing"

	"golang.org/x/sys/unix"
)

// watchExit tells when a process that is not a child, and runs now, has ended.
func watchExit(t *testing.T, pid int) <-chan struct{} {
	t.Helper()
	process, err := unix.PidfdOpen(pid, 0)
	checkTerminal(t, err)
	ended := make(chan struct{})
	go func() {
		wait := []unix.PollFd{{Fd: int32(process), Events: unix.POLLIN}}
		_, err := unix.Poll(wait, -1)
		for errors.Is(err, unix.EINTR) {
			_, err = unix.Poll(wait, -1)
		}
		if err := errors.Join(err, unix.Close(process)); err != nil {
			t.Error(err)
		}
		close(ended)
	}()
	return ended
}
