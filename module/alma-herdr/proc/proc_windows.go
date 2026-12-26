// Package proc asks about other processes, which every system answers its own way.
package proc

import (
	"errors"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// Alive reports whether the process runs.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(process)
	// The ID of an ended process stays while someone has it open.
	state, err := windows.WaitForSingleObject(process, 0)
	return err == nil && state == uint32(windows.WAIT_TIMEOUT)
}

// HideWindow keeps a console window from showing up for a command.
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// HoldsOpen reports whether another process has the file or folder open: then it
// cannot be opened for oneself alone. This process reads the files it asks about
// too, but never for long.
func HoldsOpen(path string) bool {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	for tries := 5; ; tries-- {
		file, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err == nil {
			_ = windows.CloseHandle(file)
			return false
		}
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return false
		}
		if tries == 0 {
			return true
		}
		time.Sleep(40 * time.Millisecond)
	}
}
