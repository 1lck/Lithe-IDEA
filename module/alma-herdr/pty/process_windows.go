package pty

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// windowsProcess is a program in a pseudoconsole, started the way Alma's
// server-go/internal/terminal/pty_windows.go does.
type windowsProcess struct {
	in, out *os.File
	pid     int
	done    chan struct{} // closed when the program has ended
	code    uint32        // its exit code, by then

	mu      sync.Mutex     // for the handles, which are 0 once they are closed
	console windows.Handle // the pseudoconsole
	job     windows.Handle // the program and all that it started
}

func startProcess(cmd *exec.Cmd, cols, rows int) (_ process, err error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	p := &windowsProcess{done: make(chan struct{})}
	if err := p.open(cols, rows); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			p.HangUp()
			_ = p.Close()
			p.Kill()
		}
	}()

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, err
	}
	defer attrs.Delete()
	// The attribute's value is the console's handle itself, not a pointer to it.
	console := p.console
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
		return nil, err
	}
	// Standard handles that are none: the program must not get this process's
	// own instead of the pseudoconsole's.
	start := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	start.Cb = uint32(unsafe.Sizeof(*start))
	start.Flags = windows.STARTF_USESTDHANDLES

	argv := append([]string{cmd.Path}, cmd.Args[1:]...)
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(argv))
	if err != nil {
		return nil, err
	}
	var dir *uint16
	if cmd.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(cmd.Dir); err != nil {
			return nil, err
		}
	}
	env, err := envBlock(cmd.Environ())
	if err != nil {
		return nil, err
	}
	if p.job, err = newJob(); err != nil {
		return nil, err
	}
	// Suspended until it is in the job, so that nothing it starts stays outside.
	const flags = windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED
	var started windows.ProcessInformation
	if err := windows.CreateProcess(nil, line, nil, nil, false, flags, &env[0], dir, &start.StartupInfo, &started); err != nil {
		return nil, fmt.Errorf("CreateProcess: %w", err)
	}
	defer windows.CloseHandle(started.Thread)
	if err = windows.AssignProcessToJobObject(p.job, started.Process); err == nil {
		_, err = windows.ResumeThread(started.Thread)
	}
	if err != nil {
		_ = windows.TerminateProcess(started.Process, 1)
		_ = windows.CloseHandle(started.Process)
		return nil, err
	}
	p.pid = int(started.ProcessId)
	go p.wait(started.Process)
	return p, nil
}

// open makes the pseudoconsole and the pipes to it.
func (p *windowsProcess) open(cols, rows int) error {
	var consoleIn, in, out, consoleOut windows.Handle
	if err := windows.CreatePipe(&consoleIn, &in, nil, 0); err != nil {
		return fmt.Errorf("CreatePipe: %w", err)
	}
	defer windows.CloseHandle(consoleIn) // the console has its own
	if err := windows.CreatePipe(&out, &consoleOut, nil, 0); err != nil {
		_ = windows.CloseHandle(in)
		return fmt.Errorf("CreatePipe: %w", err)
	}
	defer windows.CloseHandle(consoleOut)
	if err := windows.CreatePseudoConsole(coord(cols, rows), consoleIn, consoleOut, 0, &p.console); err != nil {
		_ = windows.CloseHandle(in)
		_ = windows.CloseHandle(out)
		return fmt.Errorf("CreatePseudoConsole: %w", err)
	}
	p.in = os.NewFile(uintptr(in), "console input")
	p.out = os.NewFile(uintptr(out), "console output")
	return nil
}

// newJob makes a job whose processes end with it.
func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("CreateJobObject: %w", err)
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	return job, nil
}

func coord(cols, rows int) windows.Coord {
	return windows.Coord{X: int16(cols), Y: int16(rows)}
}

// envBlock is what CreateProcess takes an environment as.
func envBlock(env []string) ([]uint16, error) {
	var block []uint16
	for _, kv := range env {
		u, err := windows.UTF16FromString(kv)
		if err != nil {
			return nil, err
		}
		block = append(block, u...) // with the NUL it ends in
	}
	if len(block) == 0 {
		block = append(block, 0)
	}
	return append(block, 0), nil
}

func (p *windowsProcess) wait(process windows.Handle) {
	_, _ = windows.WaitForSingleObject(process, windows.INFINITE)
	_ = windows.GetExitCodeProcess(process, &p.code)
	_ = windows.CloseHandle(process)
	close(p.done)
	// The console outlives the program. Closing it sends what is still to be
	// drawn, and ends the output.
	p.HangUp()
	p.Kill()
}

func (p *windowsProcess) Read(b []byte) (int, error)  { return p.out.Read(b) }
func (p *windowsProcess) Write(b []byte) (int, error) { return p.in.Write(b) }
func (p *windowsProcess) PID() int                    { return p.pid }

func (p *windowsProcess) Resize(cols, rows int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.console == 0 {
		return ErrClosed
	}
	return windows.ResizePseudoConsole(p.console, coord(cols, rows))
}

func (p *windowsProcess) Wait() error {
	<-p.done
	if p.code != 0 {
		return fmt.Errorf("exit status %d", p.code)
	}
	return nil
}

// HangUp closes the pseudoconsole. Before Windows 11 24H2 that only returns when
// all of the output has been read.
func (p *windowsProcess) HangUp() {
	p.mu.Lock()
	console := p.console
	p.console = 0
	p.mu.Unlock()
	if console != 0 {
		go windows.ClosePseudoConsole(console)
	}
}

// Kill ends the program and all that it started.
func (p *windowsProcess) Kill() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job != 0 {
		_ = windows.CloseHandle(p.job)
		p.job = 0
	}
}

func (p *windowsProcess) Close() error { return errors.Join(p.in.Close(), p.out.Close()) }
