//go:build unix

package pty

import (
	"os"
	"os/exec"
	"syscall"

	creackpty "github.com/creack/pty"
)

type unixProcess struct {
	*os.File // the terminal
	cmd      *exec.Cmd
}

func startProcess(cmd *exec.Cmd, cols, rows int) (process, error) {
	terminal, err := creackpty.StartWithSize(cmd, winsize(cols, rows))
	if err != nil {
		return nil, err
	}
	return &unixProcess{File: terminal, cmd: cmd}, nil
}

func winsize(cols, rows int) *creackpty.Winsize {
	return &creackpty.Winsize{Rows: uint16(rows), Cols: uint16(cols)}
}

func (p *unixProcess) Resize(cols, rows int) error {
	return creackpty.Setsize(p.File, winsize(cols, rows))
}

func (p *unixProcess) PID() int    { return p.cmd.Process.Pid }
func (p *unixProcess) Wait() error { return p.cmd.Wait() }
func (p *unixProcess) HangUp()     { _ = p.cmd.Process.Signal(syscall.SIGTERM) }
func (p *unixProcess) Kill()       { _ = p.cmd.Process.Kill() }
