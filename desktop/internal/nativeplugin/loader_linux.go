//go:build linux

package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// The image outlives its file name, so load unlinks the snapshot at once.
	retainMappedSnapshot = false
	reuseSnapshots       = false
	// Another running client may be between writing and mapping its snapshot. That takes
	// seconds, so anything this old was left by a finished process.
	snapshotStaleAge = time.Hour
)

// snapshotRoots lists staging roots in preference order. Hardened Linux
// systems may mount the default temp directory noexec, so the per-user runtime
// and cache directories are fallbacks for the verified image.
func snapshotRoots() ([]string, error) {
	roots := []string{os.TempDir()}
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir != "" {
		roots = append(roots, runtimeDir)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		// log-exempt: 预期的缺失：without a cache directory the temp and runtime roots remain.
		return roots, nil
	}
	return append(roots, filepath.Join(cache, "lithe-native")), nil
}

func snapshotExecutable(dir string) error {
	var fs unix.Statfs_t
	if err := unix.Statfs(dir, &fs); err != nil {
		return err
	}
	if fs.Flags&unix.ST_NOEXEC != 0 {
		return errors.New("native snapshot directory is on a noexec filesystem")
	}
	return nil
}
