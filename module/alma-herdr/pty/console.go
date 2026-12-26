package pty

import (
	"sync"
	"time"

	"alma-herdr/core"
)

// Console is what every live terminal has, wherever its program runs: a screen
// that is fed the output, keys encoded the way the program asked for them, and
// the end of the program.
type Console struct {
	id     string
	agent  core.AgentKind
	screen *Screen
	write  func([]byte) error

	exitOnce sync.Once
	exited   chan struct{}
}

// NewConsole returns the console of a program whose input is taken by write.
func NewConsole(id string, agent core.AgentKind, screen *Screen, write func([]byte) error) *Console {
	return &Console{id: id, agent: agent, screen: screen, write: write, exited: make(chan struct{})}
}

// ID returns the terminal's identifier.
func (c *Console) ID() string { return c.id }

// Agent returns the configured agent kind.
func (c *Console) Agent() core.AgentKind { return c.agent }

// Screen returns the screen the program's output is drawn on.
func (c *Console) Screen() *Screen { return c.screen }

// Snapshot returns an immutable core.TerminalSnapshot of the current VT100 grid.
func (c *Console) Snapshot() core.TerminalSnapshot { return c.screen.terminal(c.agent) }

// HistoryRows returns lines that scrolled off the screen, see Screen.
func (c *Console) HistoryRows(from, count int) [][]core.TerminalCell {
	return c.screen.HistoryRows(from, count)
}

// Wheel turns the wheel over a cell, see Screen.WheelInput.
func (c *Console) Wheel(lines, col, row int) error {
	if input := c.screen.WheelInput(c.agent, lines, col, row); input != nil {
		return c.write(input)
	}
	return nil
}

// ScreenSnapshot returns the detailed VT100 ScreenSnapshot.
func (c *Console) ScreenSnapshot() ScreenSnapshot { return c.screen.Snapshot() }

// PlainText returns the current screen as plain text rows.
func (c *Console) PlainText() string { return c.screen.PlainText() }

// ANSIText returns the current screen with SGR styles preserved.
func (c *Console) ANSIText() string { return c.screen.ANSIText() }

// SendText pastes text, bracketed when the program enabled that or when the
// text spans multiple lines.
func (c *Console) SendText(text string) error {
	if text == "" {
		return nil
	}
	return c.write(EncodePaste(text, c.screen.BracketedPaste()))
}

// Type sends text as if it were typed key by key.
func (c *Console) Type(text string) error { return c.write([]byte(text)) }

// SendKeys encodes each symbolic key name and types them in one go.
func (c *Console) SendKeys(keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	appCursor := c.screen.AppCursorKeys()
	var buf []byte
	for _, k := range keys {
		buf = append(buf, EncodeKey(k, appCursor)...)
	}
	return c.write(buf)
}

// SendKeyGroups sends sequential key groups with a pause between groups.
func (c *Console) SendKeyGroups(groups [][]string, pause time.Duration) error {
	if pause <= 0 {
		pause = DefaultKeyGroupPause
	}
	for i, group := range groups {
		if err := c.SendKeys(group...); err != nil {
			return err
		}
		if i+1 < len(groups) {
			select {
			case <-c.exited:
				return ErrClosed
			case <-time.After(pause):
			}
		}
	}
	return nil
}

// StopTurn sends Escape to cancel the active agent turn or dismiss a modal.
func (c *Console) StopTurn() error { return c.SendKeys("esc") }

// Interrupt sends Ctrl+C to the program.
func (c *Console) Interrupt() error { return c.SendKeys("ctrl+c") }

// SetExited marks the program as ended. It may be called more than once.
func (c *Console) SetExited() { c.exitOnce.Do(func() { close(c.exited) }) }

// Exited returns a channel closed once the program has ended.
func (c *Console) Exited() <-chan struct{} { return c.exited }

// Alive reports whether the program has not yet ended.
func (c *Console) Alive() bool {
	select {
	case <-c.exited:
		return false
	default:
		return true
	}
}
