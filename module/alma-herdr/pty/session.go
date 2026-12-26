package pty

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"alma-herdr/core"
)

// ErrClosed is returned when operating on a closed PTY session.
var ErrClosed = errors.New("pty: session closed")

// DefaultKeyGroupPause is the default pause between multi-step keystroke groups
// (for example agy's alt+j -> 2 -> esc approval denial flow).
const DefaultKeyGroupPause = 120 * time.Millisecond

// Driver extends core.PaneDriver with multi-step keystroke groups, plain/ANSI
// reads, the lines above the screen, the wheel, typing, and exit notification,
// implemented by both *Session and *MockPTY.
type Driver interface {
	core.PaneDriver
	ScreenSnapshot() ScreenSnapshot
	PlainText() string
	ANSIText() string
	HistoryRows(from, count int) [][]core.TerminalCell
	Wheel(lines, col, row int) error
	Type(text string) error
	SendKeyGroups(groups [][]string, pause time.Duration) error
	Exited() <-chan struct{}
}

// Manager tracks multiple active PTY sessions keyed by session/pane ID.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]Driver
}

// NewManager creates an empty PTY session manager.
func NewManager() *Manager {
	return &Manager{
		sessions: make(map[string]Driver),
	}
}

// Start launches a live PTY session for id using cfg and registers it.
func (m *Manager) Start(ctx context.Context, id string, cfg LaunchConfig) (*Session, error) {
	if id == "" {
		return nil, errors.New("pty: empty session id")
	}
	m.mu.RLock()
	if _, exists := m.sessions[id]; exists {
		m.mu.RUnlock()
		return nil, fmt.Errorf("pty: session %q already exists", id)
	}
	m.mu.RUnlock()

	if cfg.ID == "" {
		cfg.ID = id
	}
	sess, err := Start(ctx, cfg)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if _, exists := m.sessions[id]; exists {
		m.mu.Unlock()
		_ = sess.Close()
		return nil, fmt.Errorf("pty: session %q already exists", id)
	}
	m.sessions[id] = sess
	m.mu.Unlock()
	return sess, nil
}

// StartSpec adapts a core.LaunchSpec and starts a live PTY session registered under id.
func (m *Manager) StartSpec(ctx context.Context, id string, spec core.LaunchSpec) (*Session, error) {
	return m.Start(ctx, id, LaunchConfigFromSpec(id, spec))
}

// Register attaches an existing Driver (such as a *MockPTY) under id.
func (m *Manager) Register(id string, d Driver) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[id] = d
}

// Get returns the Driver registered under id, if any.
func (m *Manager) Get(id string) (Driver, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	d, ok := m.sessions[id]
	return d, ok
}

// Stop closes and unregisters the session for id.
func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	d, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return d.Close()
}

// CloseAll cleanly shuts down every tracked session.
func (m *Manager) CloseAll() error {
	m.mu.Lock()
	all := make([]Driver, 0, len(m.sessions))
	for id, d := range m.sessions {
		all = append(all, d)
		delete(m.sessions, id)
	}
	m.mu.Unlock()

	var firstErr error
	for _, d := range all {
		if err := d.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// IDs returns the currently registered session IDs.
func (m *Manager) IDs() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		out = append(out, id)
	}
	return out
}
