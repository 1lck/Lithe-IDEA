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
	queue, err := unix.Kqueue()
	checkTerminal(t, err)
	var exit unix.Kevent_t
	unix.SetKevent(&exit, pid, unix.EVFILT_PROC, unix.EV_ADD)
	exit.Fflags = unix.NOTE_EXIT
	_, err = unix.Kevent(queue, []unix.Kevent_t{exit}, nil, nil)
	checkTerminal(t, err)
	ended := make(chan struct{})
	go func() {
		_, err := unix.Kevent(queue, nil, []unix.Kevent_t{exit}, nil)
		for errors.Is(err, unix.EINTR) {
			_, err = unix.Kevent(queue, nil, []unix.Kevent_t{exit}, nil)
		}
		if err := errors.Join(err, unix.Close(queue)); err != nil {
			t.Error(err)
		}
		close(ended)
	}()
	return ended
}
