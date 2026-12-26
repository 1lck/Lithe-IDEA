package core

import (
	"context"
	"strings"
	"time"
)

const (
	cellColorSetBit  uint32 = 1 << 24
	cellColorANSIBit uint32 = 1 << 25
)

// EncodeCellRGB packs an 8-bit RGB triple into TerminalCell.FG/BG with the set bit.
func EncodeCellRGB(r, g, b uint8) uint32 {
	return cellColorSetBit | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// DecodeCellRGB unpacks a TerminalCell color. ok is false when default color (0).
func DecodeCellRGB(c uint32) (r, g, b uint8, ok bool) {
	if c&cellColorSetBit == 0 {
		return 0, 0, 0, false
	}
	return uint8(c >> 16), uint8(c >> 8), uint8(c), true
}

// EncodeCellANSI names one of the terminal's own 16 colors. Which color that is
// depends on the theme, so it is looked up when the cell is painted.
func EncodeCellANSI(index uint8) uint32 { return cellColorANSIBit | uint32(index&15) }

// DecodeCellANSI unpacks a TerminalCell color that EncodeCellANSI packed.
func DecodeCellANSI(c uint32) (index int, ok bool) {
	return int(c & 15), c&cellColorANSIBit != 0
}

// TerminalColors are the ground and the ink of the terminal, each packed by
// EncodeCellRGB. A program asks for them to choose colors that can be read.
type TerminalColors struct {
	Foreground uint32 `json:"foreground,omitempty"`
	Background uint32 `json:"background,omitempty"`
}

// TerminalCell is one fixed-pitch character cell in a VT100/ANSI screen buffer.
type TerminalCell struct {
	Rune      rune   `json:"rune"`
	Width     uint8  `json:"width,omitempty"` // 1 normal, 2 wide CJK, 0 continuation
	FG        uint32 `json:"fg,omitempty"`    // 0 = default, else EncodeCellRGB or EncodeCellANSI
	BG        uint32 `json:"bg,omitempty"`    // 0 = default, else EncodeCellRGB or EncodeCellANSI
	Bold      bool   `json:"bold,omitempty"`
	Dim       bool   `json:"dim,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
	Inverse   bool   `json:"inverse,omitempty"`
}

// TerminalSnapshot is a point-in-time read of a PTY's VT screen buffer.
type TerminalSnapshot struct {
	Cols      int `json:"cols"`
	Rows      int `json:"rows"`
	CursorRow int `json:"cursor_row"`
	CursorCol int `json:"cursor_col"`
	// Above is how many lines are kept that scrolled off the top, and AboveFirst
	// the number of the first of them, for Backend.TerminalHistory.
	Above      int `json:"above,omitempty"`
	AboveFirst int `json:"above_first,omitempty"`
	// TakesWheel says that the wheel is for the program, which shows a page of
	// its own with nothing above it.
	TakesWheel bool             `json:"takes_wheel,omitempty"`
	Cells      [][]TerminalCell `json:"cells,omitempty"`
	Lines      []string         `json:"lines,omitempty"`
	ANSI       string           `json:"ansi,omitempty"`
	UpdatedAt  time.Time        `json:"updated_at,omitempty"`
}

// PlainText returns the terminal screen as newline-joined plain lines.
func (s TerminalSnapshot) PlainText() string {
	if len(s.Lines) > 0 {
		return strings.Join(s.Lines, "\n")
	}
	if len(s.Cells) == 0 {
		return ""
	}
	lines := make([]string, len(s.Cells))
	var b strings.Builder
	for r, row := range s.Cells {
		b.Reset()
		for _, cell := range row {
			if cell.Width == 0 && cell.Rune == 0 {
				continue
			}
			ch := cell.Rune
			if ch == 0 {
				ch = ' '
			}
			b.WriteRune(ch)
		}
		lines[r] = strings.TrimRight(b.String(), " ")
	}
	return strings.Join(lines, "\n")
}

// LaunchSpec configures spawning a new coding CLI session in a PTY.
type LaunchSpec struct {
	Agent          AgentKind `json:"agent"`
	WorkspaceID    string    `json:"workspace_id,omitempty"`
	Cwd            string    `json:"cwd"`
	Title          string    `json:"title,omitempty"`
	Model          string    `json:"model,omitempty"`
	Effort         string    `json:"effort,omitempty"`
	PermissionMode string    `json:"permission_mode,omitempty"`
	InitialPrompt  string    `json:"initial_prompt,omitempty"`
	Args           []string  `json:"args,omitempty"`
	Env            []string  `json:"env,omitempty"`
	SessionID      string    `json:"session_id,omitempty"` // ID to start the new conversation under, when the CLI takes one
	ResumeID       string    `json:"resume_id,omitempty"`  // conversation to continue instead of starting a new one
	Cols           int       `json:"cols,omitempty"`
	Rows           int       `json:"rows,omitempty"`

	Colors TerminalColors `json:"colors,omitzero"`
}

// PaneDriver controls a single running agent PTY / terminal pane.
type PaneDriver interface {
	ID() string
	Agent() AgentKind
	Snapshot() TerminalSnapshot
	Resize(cols, rows int) error
	SendText(text string) error
	SendKeys(keys ...string) error
	StopTurn() error
	Alive() bool
	Close() error
}

// SnapshotEvent notifies subscribers that backend state has updated.
type SnapshotEvent struct {
	SessionID string
	Kind      string // "sessions" | "chat" | "prompt" | "terminal"
}

// Backend is the unified application state & action interface consumed by the UI.
type Backend interface {
	Workspaces() []Workspace
	Sessions() []Session
	Session(id string) (Session, bool)
	ChatPage(sessionID string, limit int) ChatPage
	LoadOlder(sessionID string, beforeIndex int, limit int) ChatPage
	Terminal(sessionID string) TerminalSnapshot
	// TerminalHistory returns count lines that scrolled off the screen, from the
	// one numbered from on. One that is no longer kept is nil.
	TerminalHistory(sessionID string, from, count int) [][]TerminalCell
	// Connect starts the session's CLI in a terminal held by this app, resuming
	// the conversation when it already has one. It returns before the CLI is up.
	Connect(ctx context.Context, sessionID string) error
	SendMessage(ctx context.Context, sessionID string, text string) error
	AnswerPrompt(ctx context.Context, sessionID string, answer PromptAnswer) error
	StopTurn(ctx context.Context, sessionID string) error
	CreateSession(ctx context.Context, spec LaunchSpec) (Session, error)
	SetPermissionMode(ctx context.Context, sessionID string, mode string) error
	SetModel(ctx context.Context, sessionID string, model, effort string) error
	ResizeTerminal(sessionID string, cols, rows int) error
	SendTerminalKeys(sessionID string, keys ...string) error
	// TurnTerminalWheel gives the wheel to a program that takes it, over the cell
	// col, row counted from 1: lines down, or up when negative.
	TurnTerminalWheel(sessionID string, lines, col, row int) error
	// SetTerminalColors tells the terminals what they are drawn on.
	SetTerminalColors(colors TerminalColors)
	Subscribe(fn func(SnapshotEvent)) (unsubscribe func())
}
