//go:build !darwin

package editorperf

// InteractiveThread gives the calling thread the scheduling class of a window's main thread
// where the system has one to give, and reports whether it did. It does nothing on this system.
func InteractiveThread() bool { return false }
