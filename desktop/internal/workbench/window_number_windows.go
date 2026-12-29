//go:build windows

package workbench

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

// workspaceNumberLimit bounds the search for a free stable workspace number. In practice a
// desktop session runs only a handful of windows; the limit turns a leaked or hostile named
// object into a reported allocation failure instead of an unbounded loop.
const workspaceNumberLimit = 4096

// allocateWorkspaceNumber gives a window the lowest workspace number not held by another
// running Lithe window using the same user data directory. The number is a session-local named
// mutex, so closing the handle, closing the window or losing the process makes the number
// available again without leaving a file to clean up. The returned release function is
// idempotent from the caller's side (the caller takes the function once).
func allocateWorkspaceNumber(dataDir string) (int, func() error, error) {
	// Windows paths are case-insensitive, so the same data directory with different casing
	// must still name the same workspace number pool.
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dataDir))))
	prefix := `Local\Lithe.Workspace.` + hex.EncodeToString(sum[:8]) + `.`
	for n := 1; n <= workspaceNumberLimit; n++ {
		name, err := windows.UTF16PtrFromString(prefix + strconv.Itoa(n))
		if err != nil {
			return 0, nil, fmt.Errorf("name workspace number %d: %w", n, err)
		}
		handle, err := windows.CreateMutex(nil, false, name)
		if handle == 0 {
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				// Another window in the same session with a higher privilege level owns this
				// workspace number; keep probing for the next free number.
				continue
			}
			if err == nil {
				err = errors.New("CreateMutex returned no handle")
			}
			return 0, nil, fmt.Errorf("create workspace number %d: %w", n, err)
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			if closeErr := windows.CloseHandle(handle); closeErr != nil {
				return 0, nil, fmt.Errorf("close probe for workspace number %d: %w", n, closeErr)
			}
			continue
		}
		if err != nil {
			if closeErr := windows.CloseHandle(handle); closeErr != nil {
				return 0, nil, fmt.Errorf("create workspace number %d: %w (closing failed: %v)", n, err, closeErr)
			}
			return 0, nil, fmt.Errorf("create workspace number %d: %w", n, err)
		}
		var once sync.Once
		var releaseErr error
		return n, func() error {
			once.Do(func() { releaseErr = windows.CloseHandle(handle) })
			return releaseErr
		}, nil
	}
	return 0, nil, fmt.Errorf("no free workspace number among %d", workspaceNumberLimit)
}
