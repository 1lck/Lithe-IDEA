//go:build cgo && (darwin || linux)

package nativeplugin

import (
	"syscall"
	"testing"
)

// How the end of a process is reported after each crash of the fixture.
var (
	segfaultEnd = "signal: " + syscall.SIGSEGV.String()
	abortEnd    = "signal: " + syscall.SIGABRT.String()
	overflowEnd = segfaultEnd
)

func pauseProcess(pid int) error    { return syscall.Kill(pid, syscall.SIGSTOP) }
func continueProcess(pid int) error { return syscall.Kill(pid, syscall.SIGCONT) }

// Unlinked images can remain mapped without preventing changes to their paths.
func changeReleasedSnapshot(t testing.TB, change func() error) {
	t.Helper()
	checkTerminal(t, change())
}
