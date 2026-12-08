//go:build !darwin && !windows

package fileclipboard

// Revision is unavailable without a native clipboard write counter. Cut remains
// private on these platforms, rather than guessing ownership from equal file names.
func Revision() (uint64, bool) { return 0, false }
