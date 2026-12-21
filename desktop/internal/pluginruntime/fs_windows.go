//go:build windows

package pluginruntime

import (
	"errors"

	"golang.org/x/sys/windows"
)

func isTransientRenameLock(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func isTransientRemoveLock(err error) bool {
	return isTransientRenameLock(err) || errors.Is(err, windows.ERROR_DIR_NOT_EMPTY)
}
