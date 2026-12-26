//go:build cgo

package nativeplugin

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// How the end of a process is reported after each crash of the fixture. What abort
// does depends on the C library the fixture was built with.
const (
	segfaultEnd = "exit status 0xc0000005"
	abortEnd    = ""
	overflowEnd = "exit status 0xc00000fd"
)

var (
	suspendProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtSuspendProcess")
	resumeProcess  = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")
)

func pauseProcess(pid int) error    { return callProcess(suspendProcess, pid) }
func continueProcess(pid int) error { return callProcess(resumeProcess, pid) }

func callProcess(proc *windows.LazyProc, pid int) error {
	process, err := windows.OpenProcess(windows.PROCESS_SUSPEND_RESUME, false, uint32(pid))
	if err != nil {
		return err
	}
	if status, _, _ := proc.Call(uintptr(process)); status != 0 {
		err = windows.NTStatus(status)
	}
	return errors.Join(err, windows.CloseHandle(process))
}

// watchExit tells when a process that is not a child, and runs now, has ended.
func watchExit(t *testing.T, pid int) <-chan struct{} {
	t.Helper()
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	checkTerminal(t, err)
	ended := make(chan struct{})
	go func() {
		_, err := windows.WaitForSingleObject(process, windows.INFINITE)
		if err := errors.Join(err, windows.CloseHandle(process)); err != nil {
			t.Error(err)
		}
		close(ended)
	}()
	return ended
}

// Windows can still hold an image section after the last child's process
// handle is signalled. File access itself is the only observable release
// notification. Only retry sharing violations from that boundary.
func changeReleasedSnapshot(t testing.TB, change func() error) {
	t.Helper()
	err := change()
	if err == nil {
		return
	}
	limit := time.NewTimer(3 * time.Second)
	defer limit.Stop()
	retry := time.NewTicker(20 * time.Millisecond)
	defer retry.Stop()
	for errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		select {
		case <-limit.C:
			t.Fatalf("DLL still locked after process exit: %v", err)
		case <-retry.C:
			err = change()
		}
	}
	checkTerminal(t, err)
}
