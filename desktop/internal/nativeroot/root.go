// Package nativeroot provides confined I/O for controlled configuration snapshots.
package nativeroot

import (
	"os"
	"path/filepath"
)

// Open pins the configuration directory until Close.
func Open(dir string) (*Root, error) {
	return openRoot(dir)
}

const createTemp = os.O_CREATE | os.O_EXCL | os.O_RDWR

func validOpen(flag int, perm os.FileMode) bool {
	switch flag {
	case os.O_RDONLY, os.O_RDWR:
		return perm&^0o777 == 0
	case createTemp:
		return perm == 0o600
	}
	return false
}

func sameParent(oldname, newname string) bool {
	oldDir, _ := filepath.Split(filepath.FromSlash(oldname))
	newDir, _ := filepath.Split(filepath.FromSlash(newname))
	return oldDir == newDir
}
