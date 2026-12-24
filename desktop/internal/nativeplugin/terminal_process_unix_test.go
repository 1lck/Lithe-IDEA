//go:build cgo && (darwin || linux)

package nativeplugin

import "syscall"

// How the end of a process is reported after each crash of the fixture.
var (
	segfaultEnd = "signal: " + syscall.SIGSEGV.String()
	abortEnd    = "signal: " + syscall.SIGABRT.String()
	overflowEnd = segfaultEnd
)

func pauseProcess(pid int) error    { return syscall.Kill(pid, syscall.SIGSTOP) }
func continueProcess(pid int) error { return syscall.Kill(pid, syscall.SIGCONT) }
