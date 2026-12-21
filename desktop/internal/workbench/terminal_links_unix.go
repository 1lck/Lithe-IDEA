//go:build unix

package workbench

import (
	"errors"
	"syscall"
)

func isTerminalLinkNotDir(err error) bool {
	return errors.Is(err, syscall.ENOTDIR)
}
