//go:build unix

// Package proc asks about other processes, which every system answers its own way.
package proc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Alive reports whether the process runs.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// HideWindow keeps a console window from showing up for a command.
func HideWindow(*exec.Cmd) {}

// HoldsOpen reports whether another process has the file or folder open.
func HoldsOpen(path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "lsof", "-t", "--", path).Output()
	self := strconv.Itoa(os.Getpid())
	for pid := range strings.FieldsSeq(string(out)) {
		if pid != self {
			return true
		}
	}
	return false
}
