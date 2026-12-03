//go:build darwin || linux

package documentio

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// openDocument opens the document for the guarded write without following a symbolic link,
// and returns its identity: the link count and the device and inode numbers.
func openDocument(path string) (*os.File, os.FileInfo, fileIdentity, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			return nil, nil, fileIdentity{}, ErrSymbolicLink
		}
		return nil, nil, fileIdentity{}, &os.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, fileIdentity{}, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, nil, fileIdentity{}, ErrNotRegular
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		file.Close()
		return nil, nil, fileIdentity{}, ErrNotRegular
	}
	return file, info, fileIdentity{links: uint64(stat.Nlink), id: fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)}, nil
}

// replaceDocument puts the staged file in the document's place.
func replaceDocument(stage, target string) error { return os.Rename(stage, target) }
