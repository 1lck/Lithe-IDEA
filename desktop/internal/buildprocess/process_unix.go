//go:build !windows

package buildprocess

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
)

// StopsGracefully says Stop asks the tree to stop and gives it the stop time before it is
// killed. Here it does: the tree's process group is sent SIGTERM.
const StopsGracefully = true

type processPlatform struct {
	mu     sync.Mutex
	pid    int
	active bool
}

// configure puts the process in its own group so Stop can end the whole build
// tree, including wrappers that start child compilers. A process here gets its
// arguments as a vector, so a Windows command line is refused.
func (*processPlatform) configure(command *exec.Cmd, commandLine string) error {
	if commandLine != "" {
		return errCommandLineUnsupported
	}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

// errCommandLineUnsupported refuses a Spec.CommandLine outside Windows.
var errCommandLineUnsupported = errors.New("buildprocess: a command line is passed only on Windows")

func (p *processPlatform) adopt(process *os.Process) error {
	if process == nil {
		return nil
	}
	p.mu.Lock()
	p.pid = process.Pid
	p.active = true
	p.mu.Unlock()
	return nil
}

func (p *processPlatform) release() {
	p.mu.Lock()
	p.active = false
	p.pid = 0
	p.mu.Unlock()
}

// interrupt asks the process group to end with SIGTERM. It reports false when the group is
// no longer owned or the signal could not be sent, and the caller then kills it instead.
func (p *processPlatform) interrupt() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.active && p.pid != 0 && syscall.Kill(-p.pid, syscall.SIGTERM) == nil
}

func (p *processPlatform) terminate(process *os.Process) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.active || p.pid == 0 {
		return
	}
	if err := syscall.Kill(-p.pid, syscall.SIGKILL); err != nil && process != nil {
		_ = process.Kill()
	}
	// A later Stop must not signal a reused process-group ID. The group was
	// sent SIGKILL once; release only clears ownership.
	p.active = false
}

func (p *processPlatform) owns(pid int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	group, err := syscall.Getpgid(pid)
	return p.active && err == nil && group == p.pid
}
