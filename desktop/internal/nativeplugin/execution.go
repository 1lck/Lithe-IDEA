package nativeplugin

import "errors"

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
