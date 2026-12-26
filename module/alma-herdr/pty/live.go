package pty

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"

	"alma-herdr/core"
)

// process is a program in a terminal of its own. It is read until it ends.
type process interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Resize(cols, rows int) error
	PID() int
	// Wait returns once the program has ended.
	Wait() error
	// HangUp tells the program that its terminal goes away.
	HangUp()
	Kill()
	// Close gives the terminal back. The program has ended, or has been killed.
	Close() error
}

// Session is a program in a terminal of its own whose output is drawn on a
// Screen.
type Session struct {
	*Console
	process process
	forget  func() bool // the context it was started with

	writeMu sync.Mutex

	mu       sync.Mutex
	closed   bool
	waitErr  error
	onOutput func()
}

var _ core.PaneDriver = (*Session)(nil)
var _ Driver = (*Session)(nil)

// Start launches the configured CLI in a new terminal. It is killed when ctx ends.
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir = cfg.Cwd
	cmd.Env = env
	process, err := startProcess(cmd, cols, rows)
	if err != nil {
		return nil, fmt.Errorf("pty: start %s: %w", binary, err)
	}

	id := cfg.ID
	if id == "" {
		id = fmt.Sprintf("%s-%d", cfg.Agent, process.PID())
	}
	s := &Session{process: process, forget: context.AfterFunc(ctx, process.Kill)}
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
		n, err := s.process.Read(buf)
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
			break // the program ended, which not every system tells as io.EOF
		}
	}
	err := s.process.Wait()
	s.forget()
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

// PID returns the program's process ID.
func (s *Session) PID() int { return s.process.PID() }

// Resize changes the size the program is told, and the screen's.
func (s *Session) Resize(cols, rows int) error {
	if cols < 1 || rows < 1 {
		return fmt.Errorf("pty: invalid size %dx%d", cols, rows)
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return ErrClosed
	}
	if err := s.process.Resize(cols, rows); err != nil {
		return err
	}
	s.screen.Resize(cols, rows)
	return nil
}

// WriteRaw types raw bytes.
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
	_, err := s.process.Write(data)
	return err
}

// Wait blocks until the program exits and returns its exit error.
func (s *Session) Wait() error {
	<-s.exited
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waitErr
}

// closeLimit is how long a program is given to end, first by itself.
const closeLimit = 400 * time.Millisecond

// Close ends the program, by force when it does not go by itself, and gives the
// terminal back. Close is safe to call multiple times.
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()

	for _, end := range []func(){s.process.HangUp, s.process.Kill} {
		if !s.Alive() {
			break
		}
		end()
		select {
		case <-s.exited:
		case <-time.After(closeLimit):
		}
	}
	return s.process.Close()
}
