//go:build cgo

package nativeplugin

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// startProcessCommand starts the process with one end of a named pipe and returns the
// other. An anonymous pipe has one direction and cannot be waited for with a limit.
func startProcessCommand(executable, argument string) (command *exec.Cmd, channel io.ReadWriteCloser, err error) {
	job, err := processJob()
	if err != nil {
		return nil, nil, err
	}
	name, err := windows.UTF16PtrFromString(`\\.\pipe\lithe-plugin-` + rand.Text())
	if err != nil {
		return nil, nil, err
	}
	// The one instance is taken below, so nobody else can connect to it.
	ours, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, processChannelRoom, processChannelRoom, 0, nil)
	if err != nil {
		return nil, nil, err
	}
	pipe := os.NewFile(uintptr(ours), "plugin")
	defer func() {
		if err != nil {
			err = errors.Join(err, pipe.Close())
		}
	}()
	theirs, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, windows.CloseHandle(theirs)) }()
	// Processes that Go starts inherit only what they are given. Core's inherit every
	// handle that allows it, so this one does for as short as possible.
	if err := windows.SetHandleInformation(theirs, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		return nil, nil, err
	}
	command = exec.Command(executable, argument, strconv.FormatUint(uint64(theirs), 10))
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(theirs)}}
	if err := command.Start(); err != nil {
		return nil, nil, err
	}
	var assigned error
	if err := errors.Join(command.Process.WithHandle(func(process uintptr) {
		assigned = windows.AssignProcessToJobObject(job, windows.Handle(process))
	}), assigned); err != nil {
		err = fmt.Errorf("nativeplugin: the plugin's process has no job: %w", err)
		return nil, nil, errors.Join(err, command.Process.Kill(), waitKilled(command))
	}
	return command, pipe, nil
}

// waitKilled reaps a process that was just killed, whose exit code is no news.
func waitKilled(command *exec.Cmd) error {
	if _, ok := errors.AsType[*exec.ExitError](command.Wait()); ok {
		return nil
	}
	return errors.New("nativeplugin: a killed plugin process ended by itself")
}

// processJob ends every plugin process with the desktop, even one whose library is
// stuck: the system closes the only handle of the job then.
var processJob = sync.OnceValues(func() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE}}
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		return 0, errors.Join(err, windows.CloseHandle(job))
	}
	return job, nil
})

// processEnd names the exception that ended the process, which is its exit code.
func processEnd(state *os.ProcessState) string { return state.String() }
