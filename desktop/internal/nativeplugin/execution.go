package nativeplugin

import (
	"errors"
	"fmt"
)

// Mode is where a library runs. The caller decides it once for a library and all its
// surfaces; there is no default, and nothing here replaces one mode by the other.
type Mode uint8

const (
	// InProcess maps the library into the desktop, where a crash of it ends the desktop.
	InProcess Mode = iota + 1
	// Isolated runs the library in a helper process and never maps it into the desktop.
	Isolated
)

// Execution is the decision where a library runs.
type Execution struct {
	Mode Mode
	// Executable is the running desktop's own, which an Isolated library's process starts from.
	Executable string
}

// IsolableSurfaces lists the kinds of surfaces whose library this build can run in a process
// of its own. A terminal provider's settings page goes with its terminals.
func IsolableSurfaces() []string {
	if processSupported {
		return []string{"terminalProvider", "toolWindow", "customEditor", "settingRegion"}
	}
	return nil
}

// ErrIsolated reports a library that may only run in a process of its own, but was to be
// loaded by something that has none. It was not loaded.
var ErrIsolated = errors.New("nativeplugin: the library may only run in a process of its own")

// RestartedError reports a library that crashed or hung in its own process and runs again.
// What it shows goes on: a surface returns this once, for the log.
type RestartedError struct{ Err error }

func (e *RestartedError) Error() string {
	return "nativeplugin: restarted the plugin: " + e.Err.Error()
}
func (e *RestartedError) Unwrap() error { return e.Err }

// ErrCrashing reports a library whose process ended so often that it is not started again.
var ErrCrashing = errors.New("its process keeps ending")

// ProcessError is how the process of a library ended. It has nothing that the library wrote.
type ProcessError struct{ reason string }

func (e *ProcessError) Error() string { return "nativeplugin: the plugin's process " + e.reason }

var (
	errProcessStuck   = &ProcessError{"stopped answering"}
	errProcessMessage = &ProcessError{"sent an invalid message"}
)

// UnsupportedError reports a library that used a part of Viva which cannot be offered to it
// in a process of its own. It works in the desktop's.
type UnsupportedError struct{ Operation uint32 } // of capi/viva.h

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("nativeplugin: Viva operation %d is not available in a process of its own", e.Operation)
}

var errUndecided = errors.New("nativeplugin: undecided where the library runs")

// checkLoad is the last check before a library is mapped into this process.
func (e Execution) checkLoad() error {
	switch e.Mode {
	case InProcess:
		return nil
	case Isolated:
		return ErrIsolated
	}
	return errUndecided
}
