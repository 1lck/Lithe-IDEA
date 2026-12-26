//go:build darwin || linux

package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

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

// A staged file name needs no further spelling rules on Unix. The system
// loader matches the path or install name recorded in the image, and every
// staged dependency lives in a directory private to one image.
func dependencyName(string) error { return nil }

// Staging cannot tell whether this process already maps a library of that name
// on Unix, so the answer is always false. It does not have to: the loader
// matches a recorded path or install name rather than a bare file name. An
// undeclared import is a different matter: ld.so resolves a dependency without
// a path from its search path and reuses a library another plugin already
// loaded by name or SONAME, and an absolute macOS install name bypasses the
// staged directory altogether.
func moduleLoaded(string) bool { return false }

func symbol(handle uintptr, name string) (uintptr, error) {
	return purego.Dlsym(handle, name)
}

// dlsym on Linux also searches dependencies. dladdr identifies each mapping
// even after the loader has unlinked the uniquely named private snapshot.
func (m module) ownsSymbols(addresses ...uintptr) bool {
	sym, err := purego.Dlsym(purego.RTLD_DEFAULT, "dladdr")
	if err != nil || sym == 0 {
		return false
	}
	type dlInfo struct {
		filename            *byte
		base, name, address uintptr
	}
	var dladdr func(uintptr, *dlInfo) int32
	purego.RegisterFunc(&dladdr, sym)
	var base uintptr
	for i, addr := range addresses {
		var info dlInfo
		if dladdr(addr, &info) == 0 || info.base == 0 {
			return false
		}
		if i == 0 {
			if filepath.Base(unix.BytePtrToString(info.filename)) != m.snapshot {
				return false
			}
			base = info.base
		} else if info.base != base {
			return false
		}
	}
	return true
}

// The image outlives its file name, so load unlinks the snapshot at once.
const retainMappedSnapshot = false

func removeSnapshot(name string) error { return os.Remove(name) }

// ownSnapshotDir reports whether only this user can have put something into a directory.
// The temp directory may belong to everyone.
func ownSnapshotDir(dir os.FileInfo) bool {
	info, ok := dir.Sys().(*syscall.Stat_t)
	return ok && int(info.Uid) == os.Getuid() && dir.Mode().Perm() == 0o700
}
