//go:build windows

package idearecentimport

import "os"

// openRecentFile opens the file read-only; Windows has no FIFOs to block on.
func openRecentFile(path string) (*os.File, error) {
	return os.Open(path)
}
