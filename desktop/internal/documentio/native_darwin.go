//go:build darwin

package documentio

/*
#include <copyfile.h>
#include <errno.h>
static int copy_metadata(int from, int to) {
    if (fcopyfile(from, to, NULL, COPYFILE_METADATA) != 0) return errno;
    return 0;
}
*/
import "C"

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func copyMetadata(source, dest *os.File, _ os.FileInfo) error {
	if code := C.copy_metadata(C.int(source.Fd()), C.int(dest.Fd())); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

func installMissingDocument(stage, target string) error {
	return unix.RenameatxNp(unix.AT_FDCWD, stage, unix.AT_FDCWD, target, unix.RENAME_EXCL)
}
