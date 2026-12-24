//go:build !windows

package pluginservice

import (
	"os"
	"syscall"
)

// openKeymapImportFile opens a regular source file without following leaf
// symlinks or blocking on a FIFO replacement before fstat verifies its mode.
func openKeymapImportFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
