//go:build darwin || linux

package nativeplugin

import (
	"errors"
	"os"
	"runtime"
	"strings"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

var libraryExt = map[string]string{"darwin": ".dylib", "linux": ".so"}[runtime.GOOS]

// Resolve each component relative to a pinned directory. Even a symlink
// pointing back into the package is not a valid approved library path.
func openSource(root, name string) (*os.File, error) {
	const flags = unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
	fd, err := unix.Open(root, flags|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	for {
		part, rest, more := strings.Cut(name, "/")
		mode := flags
		if more {
			mode |= unix.O_DIRECTORY
		}
		next, err := unix.Openat(fd, part, mode, 0)
		closeErr := unix.Close(fd)
		if err != nil {
			return nil, errors.Join(err, closeErr)
		}
		if closeErr != nil {
			return nil, errors.Join(closeErr, unix.Close(next))
		}
		if !more {
			return os.NewFile(uintptr(next), part), nil
		}
		fd, name = next, rest
	}
}

func openLibrary(name string) (uintptr, error) {
	if err := keepPreemption(); err != nil {
		return 0, err
	}
	flags := purego.RTLD_NOW | purego.RTLD_LOCAL
	if runtime.GOOS == "darwin" {
		flags |= 0x100 // RTLD_FIRST: do not resolve entry points in dependencies.
	}
	return purego.Dlopen(name, flags)
}

func symbol(handle uintptr, name string) (uintptr, error) {
	return purego.Dlsym(handle, name)
}

// The image outlives its file name, so load unlinks the snapshot at once.
const retainMappedSnapshot = false

func removeSnapshot(name string) error { return os.Remove(name) }
