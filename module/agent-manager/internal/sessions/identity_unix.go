//go:build unix

package sessions

import (
	"os"
	"syscall"
)

// identityOf tells the file apart from every other, and is false for one with several names.
func identityOf(file *os.File) (fileIdentity, bool) {
	info, err := file.Stat()
	if err != nil {
		return fileIdentity{}, false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Nlink != 1 {
		return fileIdentity{}, false
	}
	return fileIdentity{uint64(stat.Dev), uint64(stat.Ino)}, true
}
