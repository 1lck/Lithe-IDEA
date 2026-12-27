//go:build windows

package buildprocess

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// StopsGracefully says Stop asks the tree to stop and gives it the stop time before it is
// killed. Here it does not: the tree runs without a console to send a stop to, so Stop ends
// its job at once (interrupt).
const StopsGracefully = false

// processPlatform owns the Windows Job Object that contains the build process
// and every descendant it starts. It mirrors the semantics of Core's
// lithe-git-host ProcessTree: the child is created suspended, joins a job with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE before running, and the job ends the entire
// tree even when the root process has already exited.
type processPlatform struct {
	mu     sync.Mutex
	job    windows.Handle
	active bool
}

// configure creates the process suspended in a group of its own. commandLine, when set, is
// passed as the process's whole command line unchanged (Spec.CommandLine).
func (p *processPlatform) configure(command *exec.Cmd, commandLine string) error {
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if commandLine != "" {
		command.SysProcAttr.CmdLine = commandLine
		return nil
	}
	// A program that was not found keeps its lookup error for Start to report.
	if command.Err != nil || !isBatchFile(command.Path) {
		return nil
	}
	// A script runs through cmd.exe; the host starts cmd.exe itself with a line it built, so
	// the script's path and arguments reach it as written (batch.go).
	line, err := batchCommandLine(command.Path, command.Args[1:])
	if err != nil {
		return err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	command.Path = filepath.Join(system, "cmd.exe")
	command.SysProcAttr.CmdLine = line
	return nil
}

func (p *processPlatform) adopt(process *os.Process) error {
	if process == nil {
		return errors.New("buildprocess: no process to adopt")
	}
	handle, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_INFORMATION,
		false,
		uint32(process.Pid),
	)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		windows.CloseHandle(job)
		return err
	}
	if err := windows.AssignProcessToJobObject(job, handle); err != nil {
		windows.CloseHandle(job)
		return err
	}
	if err := resumeProcess(uint32(process.Pid)); err != nil {
		_ = windows.TerminateJobObject(job, 1)
		windows.CloseHandle(job)
		return err
	}
	p.mu.Lock()
	p.job = job
	p.active = true
	p.mu.Unlock()
	return nil
}

// interrupt reports false: a job has no request to end that every process in it answers.
// A console control event reaches only processes that share the sender's console, and the
// tree is started without one (CREATE_NO_WINDOW), so Stop terminates the job at once.
func (*processPlatform) interrupt() bool { return false }

func (p *processPlatform) terminate(process *os.Process) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.active || p.job == 0 {
		return
	}
	if err := windows.TerminateJobObject(p.job, 1); err != nil && process != nil {
		_ = process.Kill()
	}
	p.active = false
}

func (p *processPlatform) release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job == 0 {
		p.active = false
		return
	}
	// KILL_ON_JOB_CLOSE also removes any child that outlived the root process.
	_ = windows.CloseHandle(p.job)
	p.job = 0
	p.active = false
}

var isProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

func (p *processPlatform) owns(pid int) bool {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	p.mu.Lock()
	defer p.mu.Unlock()
	var inside int32
	if !p.active || p.job == 0 {
		return false
	}
	asked, _, _ := isProcessInJob.Call(uintptr(handle), uintptr(p.job), uintptr(unsafe.Pointer(&inside)))
	return asked != 0 && inside != 0
}

func resumeProcess(processID uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	resumed := false
	for err := windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != processID {
			continue
		}
		thread, openErr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if openErr != nil {
			continue
		}
		if _, resumeErr := windows.ResumeThread(thread); resumeErr == nil {
			resumed = true
		}
		windows.CloseHandle(thread)
	}
	if !resumed {
		return errors.New("buildprocess: no suspended thread was found")
	}
	return nil
}
