package pty

import (
	"sync"
	"time"

	"alma-herdr/core"
)

// MockInputKind classifies a recorded call on MockPTY.
type MockInputKind string

const (
	MockInputText     MockInputKind = "text"
	MockInputTyped    MockInputKind = "typed"
	MockInputKeys     MockInputKind = "keys"
	MockInputStopTurn MockInputKind = "stop_turn"
	MockInputResize   MockInputKind = "resize"
	MockInputWheel    MockInputKind = "wheel"
)

// MockInput records one input or control operation delivered to a MockPTY.
type MockInput struct {
	Kind MockInputKind
	Text string
	Keys []string
	Raw  []byte
	Cols int
	Rows int
}

// MockPTY is a headless, in-memory PTY Driver backed by the real VT100 Screen
// emulator. It lets unit tests and demo UIs exercise screen-scraping, prompt
// parsing, keystroke planning, and Terminal fallback rendering without any live
// CLI binaries installed.
type MockPTY struct {
	id     string
	agent  core.AgentKind
	screen *Screen

	mu     sync.Mutex
	closed bool
	sent   []MockInput
	onSend func(MockInput)
	exited chan struct{}
}

var _ core.PaneDriver = (*MockPTY)(nil)
var _ Driver = (*MockPTY)(nil)

// NewMockPTY creates a headless MockPTY for the given agent and dimensions.
func NewMockPTY(agent core.AgentKind, cols, rows int) *MockPTY {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}
	return &MockPTY{
		id:     "mock-" + string(agent),
		agent:  agent,
		screen: NewScreen(cols, rows),
		exited: make(chan struct{}),
	}
}

// WithID sets the mock pane identifier and returns m for chaining.
func (m *MockPTY) WithID(id string) *MockPTY {
	m.id = id
	return m
}

// OnSend registers an optional hook called whenever SendText/SendKeys/StopTurn
// is invoked, allowing tests to simulate interactive screen transitions.
func (m *MockPTY) OnSend(fn func(MockInput)) {
	m.mu.Lock()
	m.onSend = fn
	m.mu.Unlock()
}

// Feed writes raw VT100/ANSI terminal bytes into the mock's screen buffer.
func (m *MockPTY) Feed(ansi string) {
	m.screen.WriteString(ansi)
}

// SetScreen resets the screen buffer and writes fresh VT100/ANSI content.
// Newlines ("\n") are automatically normalized to "\r\n" so multi-line Go raw
// string snapshots render cleanly at column 0 of each row.
func (m *MockPTY) SetScreen(ansi string) {
	m.screen.Reset()
	var normalized []byte
	for i := 0; i < len(ansi); i++ {
		if ansi[i] == '\n' && (i == 0 || ansi[i-1] != '\r') {
			normalized = append(normalized, '\r', '\n')
		} else {
			normalized = append(normalized, ansi[i])
		}
	}
	_, _ = m.screen.Write(normalized)
}

// Sent returns a copy of all recorded inputs in chronological order.
func (m *MockPTY) Sent() []MockInput {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]MockInput, len(m.sent))
	copy(out, m.sent)
	return out
}

// ClearSent empties the recorded input log.
func (m *MockPTY) ClearSent() {
	m.mu.Lock()
	m.sent = nil
	m.mu.Unlock()
}

func (m *MockPTY) record(in MockInput) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ErrClosed
	}
	m.sent = append(m.sent, in)
	cb := m.onSend
	m.mu.Unlock()
	if cb != nil {
		cb(in)
	}
	return nil
}

func (m *MockPTY) ID() string                      { return m.id }
func (m *MockPTY) Agent() core.AgentKind           { return m.agent }
func (m *MockPTY) Snapshot() core.TerminalSnapshot { return m.screen.terminal(m.agent) }
func (m *MockPTY) ScreenSnapshot() ScreenSnapshot  { return m.screen.Snapshot() }
func (m *MockPTY) PlainText() string               { return m.screen.PlainText() }
func (m *MockPTY) ANSIText() string                { return m.screen.ANSIText() }
func (m *MockPTY) Exited() <-chan struct{}         { return m.exited }

func (m *MockPTY) Alive() bool {
	select {
	case <-m.exited:
		return false
	default:
		return true
	}
}

func (m *MockPTY) Resize(cols, rows int) error {
	m.screen.Resize(cols, rows)
	return m.record(MockInput{Kind: MockInputResize, Cols: cols, Rows: rows})
}

func (m *MockPTY) HistoryRows(from, count int) [][]core.TerminalCell {
	return m.screen.HistoryRows(from, count)
}

func (m *MockPTY) Wheel(lines, col, row int) error {
	return m.record(MockInput{Kind: MockInputWheel, Raw: m.screen.WheelInput(m.agent, lines, col, row)})
}

func (m *MockPTY) SendText(text string) error {
	raw := EncodePaste(text, m.screen.BracketedPaste())
	return m.record(MockInput{Kind: MockInputText, Text: text, Raw: raw})
}

func (m *MockPTY) Type(text string) error {
	return m.record(MockInput{Kind: MockInputTyped, Text: text, Raw: []byte(text)})
}

func (m *MockPTY) SendKeys(keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	appCursor := m.screen.AppCursorKeys()
	var raw []byte
	for _, k := range keys {
		raw = append(raw, EncodeKey(k, appCursor)...)
	}
	cp := append([]string(nil), keys...)
	return m.record(MockInput{Kind: MockInputKeys, Keys: cp, Raw: raw})
}

func (m *MockPTY) SendKeyGroups(groups [][]string, _ time.Duration) error {
	for _, g := range groups {
		if err := m.SendKeys(g...); err != nil {
			return err
		}
	}
	return nil
}

func (m *MockPTY) StopTurn() error {
	return m.record(MockInput{
		Kind: MockInputStopTurn,
		Keys: []string{"esc"},
		Raw:  EncodeKey("esc", m.screen.AppCursorKeys()),
	})
}

func (m *MockPTY) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	close(m.exited)
	m.mu.Unlock()
	return nil
}
