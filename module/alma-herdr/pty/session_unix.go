//go:build unix

package pty

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	creackpty "github.com/creack/pty"

	"alma-herdr/core"
)

// Session manages a live local PTY child process backed by github.com/creack/pty
// and feeds its output continuously into an internal VT100 Screen buffer.
type Session struct {
	*Console
	cmd  *exec.Cmd
	ptmx *os.File

	writeMu sync.Mutex

	mu       sync.Mutex
	closed   bool
	waitErr  error
	onOutput func()
}

var _ core.PaneDriver = (*Session)(nil)
var _ Driver = (*Session)(nil)

// Start launches the configured CLI process attached to a new Unix PTY.
func Start(ctx context.Context, cfg LaunchConfig) (*Session, error) {
	cols, rows := cfg.Cols, cfg.Rows
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}
	binary, args, env := BuildCommand(cfg)
	if binary == "" {
		return nil, errors.New("pty: empty binary")
	}

	cmd := exec.CommandContext(ctx, binary, args...)
	if cfg.Cwd != "" {
		cmd.Dir = cfg.Cwd
	}
	cmd.Env = env

	ptmx, err := creackpty.StartWithSize(cmd, &creackpty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
	if err != nil {
		return nil, fmt.Errorf("pty: start %s: %w", binary, err)
	}

	id := cfg.ID
	if id == "" && cmd.Process != nil {
		id = fmt.Sprintf("%s-%d", cfg.Agent, cmd.Process.Pid)
	}
	s := &Session{cmd: cmd, ptmx: ptmx}
	s.Console = NewConsole(id, cfg.Agent, NewScreen(cols, rows), s.WriteRaw)
	s.SetColors(cfg.Colors)

	go s.readLoop()
	return s, nil
}

// SetColors sets what the program learns when it asks for the terminal's colors.
func (s *Session) SetColors(colors core.TerminalColors) { s.screen.SetColors(colors) }

func (s *Session) readLoop() {
	buf := make([]byte, 8192)
	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			_, _ = s.screen.Write(buf[:n])
			if answer := s.screen.TakeReplies(); answer != nil {
				// Not from here: a paste the program is not reading yet holds the
				// writer, and the program may wait for this loop to read.
				go func() { _ = s.WriteRaw(answer) }()
			}
			s.mu.Lock()
			cb := s.onOutput
			s.mu.Unlock()
			if cb != nil {
				cb()
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				// On Linux/macOS closing the slave side yields EIO once child exits.
				_ = err
			}
			break
		}
	}
	err := s.cmd.Wait()
	s.mu.Lock()
	s.waitErr = err
	s.mu.Unlock()
	s.SetExited()
}

// OnOutput registers a callback invoked whenever new bytes update the screen.
func (s *Session) OnOutput(fn func()) {
	s.mu.Lock()
	s.onOutput = fn
	s.mu.Unlock()
}

// PID returns the child process ID, or 0 if unavailable.
func (s *Session) PID() int {
	if s.cmd != nil && s.cmd.Process != nil {
		return s.cmd.Process.Pid
	}
	return 0
}

// Resize updates both the PTY kernel window size and the internal screen grid.
func (s *Session) Resize(cols, rows int) error {
	if cols < 1 || rows < 1 {
		return fmt.Errorf("pty: invalid size %dx%d", cols, rows)
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	s.mu.Unlock()

	if err := creackpty.Setsize(s.ptmx, &creackpty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	}); err != nil {
		return err
	}
	s.screen.Resize(cols, rows)
	return nil
}

// WriteRaw writes raw bytes directly to the PTY master.
func (s *Session) WriteRaw(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return ErrClosed
	}
	_, err := s.ptmx.Write(data)
	return err
}

// Wait blocks until the child process exits and returns its exit error.
func (s *Session) Wait() error {
	<-s.exited
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waitErr
}

// Close cleanly shuts down the PTY session: sends SIGTERM to the child process,
// waits briefly for graceful exit, escalates to SIGKILL if needed, and closes
// the PTY master descriptor. Close is safe to call multiple times.
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()

	if s.cmd != nil && s.cmd.Process != nil && s.Alive() {
		_ = s.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-s.exited:
		case <-time.After(400 * time.Millisecond):
			_ = s.cmd.Process.Kill()
			select {
			case <-s.exited:
			case <-time.After(400 * time.Millisecond):
			}
		}
	}
	return s.ptmx.Close()
}
