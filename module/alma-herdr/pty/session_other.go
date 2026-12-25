//go:build !unix

package pty

import (
	"context"
	"errors"
	"time"

	"alma-herdr/core"
)

// ErrUnsupported is returned on platforms without Unix PTY support.
var ErrUnsupported = errors.New("pty: live Unix PTY not supported on this platform")

// Session is a stub on non-Unix platforms.
type Session struct {
	id    string
	agent core.AgentKind
}

var _ core.PaneDriver = (*Session)(nil)
var _ Driver = (*Session)(nil)

// Start returns ErrUnsupported on non-Unix platforms.
func Start(_ context.Context, _ LaunchConfig) (*Session, error) {
	return nil, ErrUnsupported
}

func (s *Session) ID() string                                        { return s.id }
func (s *Session) Agent() core.AgentKind                             { return s.agent }
func (s *Session) Snapshot() core.TerminalSnapshot                   { return core.TerminalSnapshot{} }
func (s *Session) ScreenSnapshot() ScreenSnapshot                    { return ScreenSnapshot{} }
func (s *Session) PlainText() string                                 { return "" }
func (s *Session) ANSIText() string                                  { return "" }
func (s *Session) Resize(_, _ int) error                             { return ErrUnsupported }
func (s *Session) SendText(_ string) error                           { return ErrUnsupported }
func (s *Session) SendKeys(_ ...string) error                        { return ErrUnsupported }
func (s *Session) SendKeyGroups(_ [][]string, _ time.Duration) error { return ErrUnsupported }
func (s *Session) StopTurn() error                                   { return ErrUnsupported }
func (s *Session) Alive() bool                                       { return false }
func (s *Session) Exited() <-chan struct{}                           { ch := make(chan struct{}); close(ch); return ch }
func (s *Session) Close() error                                      { return nil }
