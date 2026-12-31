//go:build windows

package pluginpkg

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isTransientLock reports Windows file-sharing errors raised while another
// goroutine (such as a background plugin catalog refresh) or antivirus scanner
// briefly holds a handle inside a plugin directory.
func isTransientLock(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

// isTransientRemoveAllLock adds ERROR_DIR_NOT_EMPTY for recursive deletions,
// where Windows can report a parent directory non-empty while a deleted child
// handle is still closing. Single-directory empty checks do not retry it,
// because a plugin directory with another installed version is legitimately non-empty.
func isTransientRemoveAllLock(err error) bool {
	return isTransientLock(err) || errors.Is(err, windows.ERROR_DIR_NOT_EMPTY)
}
