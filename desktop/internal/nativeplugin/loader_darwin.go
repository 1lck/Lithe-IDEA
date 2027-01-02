//go:build darwin

package nativeplugin

import (
	"os"
	"time"
)

const (
	// macOS examines a library file it has not seen for 200 to 500 ms before it maps it, and a
	// copy is a new file even when its bytes are known. A copy stays on disk, so the next run
	// maps the file the system already knows, in a few milliseconds.
	retainMappedSnapshot = true
	reuseSnapshots       = true
	// snapshotStaleAge is how long a copy no run used is kept. Updating a plugin leaves the
	// copy of its last version behind.
	snapshotStaleAge = 30 * 24 * time.Hour
)

// snapshotRoots keeps the default temp directory; macOS has no noexec mount
// flag for dlopen to trip over.
func snapshotRoots() ([]string, error) { return []string{os.TempDir()}, nil }

func snapshotExecutable(string) error { return nil }
