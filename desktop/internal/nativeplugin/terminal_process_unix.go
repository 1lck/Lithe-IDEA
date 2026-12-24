//go:build cgo && (darwin || linux)

package nativeplugin

// #include "terminal_process.h"
import "C"

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

// startTerminalCommand starts the process with one end of a socket pair and returns the other.
func startTerminalCommand(executable, argument string) (*exec.Cmd, io.ReadWriteCloser, error) {
	// As in os.Pipe: no process started meanwhile may inherit the descriptors.
	syscall.ForkLock.RLock()
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(pair[0])
		unix.CloseOnExec(pair[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	ours, theirs := os.NewFile(uintptr(pair[0]), "terminal"), os.NewFile(uintptr(pair[1]), "terminal")
	for _, fd := range pair {
		for _, option := range []int{unix.SO_SNDBUF, unix.SO_RCVBUF} {
			err = errors.Join(err, unix.SetsockoptInt(fd, unix.SOL_SOCKET, option, procChannelRoom))
		}
	}
	socket, connErr := net.FileConn(ours)
	if err = errors.Join(err, connErr, ours.Close()); err != nil {
		if socket != nil {
			err = errors.Join(err, socket.Close())
		}
		return nil, nil, errors.Join(err, theirs.Close())
	}
	command := exec.Command(executable, argument)
	if runtime.GOOS == "linux" {
		command.Path = "/proc/self/exe" // the running program, even after an update replaced its file
	}
	command.ExtraFiles = []*os.File{theirs} // becomes PROC_SOCKET
	if err := errors.Join(command.Start(), theirs.Close()); err != nil {
		return nil, nil, errors.Join(err, socket.Close())
	}
	return command, socket, nil
}

func terminalEnd(state *os.ProcessState) string {
	if code := state.ExitCode(); code > C.PROC_CRASHED {
		return "signal: " + syscall.Signal(code-C.PROC_CRASHED).String()
	}
	return state.String()
}
