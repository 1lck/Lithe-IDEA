//go:build !windows

package idearecentimport

import (
	"os"
	"syscall"
)

// openRecentFile opens the file nonblocking so a replacement with a FIFO cannot hang
// the read before the regular-file check, like the keymap import's source open.
func openRecentFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
