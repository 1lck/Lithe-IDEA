//go:build !windows

package pluginservice

import (
	"os"
	"syscall"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeroot"
)

// openKeymapImportFile opens a regular source file relative to rootHandle
// without following symlinks at any segment or blocking on a FIFO replacement
// before fstat verifies its mode.
func openKeymapImportFile(rootHandle *nativeroot.Root, rel string) (*os.File, error) {
	return rootHandle.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
