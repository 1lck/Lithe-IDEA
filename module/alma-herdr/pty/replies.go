package pty

import (
	"fmt"
	"strings"

	"alma-herdr/core"
)

// darkTerminal is what a terminal is drawn in until SetColors says otherwise.
var darkTerminal = core.TerminalColors{
	Foreground: core.EncodeCellRGB(0xe4, 0xe4, 0xea),
	Background: core.EncodeCellRGB(0x1b, 0x1c, 0x20),
}

// SetColors sets what the program learns when it asks for the terminal's colors.
func (s *Screen) SetColors(colors core.TerminalColors) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if colors.Foreground != 0 && colors.Background != 0 {
		s.colors = colors
	}
}

// reply queues an answer to a question the program asked the terminal. CLIs
// that get none wait for it, or guess: agy then writes black on black.
func (s *Screen) reply(format string, args ...any) {
	if len(s.replies) < 4096 {
		s.replies = fmt.Appendf(s.replies, format, args...)
	}
}

// TakeReplies returns the answers the program is waiting for, once.
func (s *Screen) TakeReplies() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.replies
	s.replies = nil
	return out
}

// answerOSC answers the color questions `OSC 10 ; ?` and `OSC 11 ; ?`.
func (s *Screen) answerOSC(code, value string) {
	if strings.TrimSpace(value) != "?" {
		return
	}
	color := s.colors.Foreground
	switch code {
	case "10":
	case "11":
		color = s.colors.Background
	default:
		return
	}
	r, g, b, _ := core.DecodeCellRGB(color)
	s.reply("\x1b]%s;rgb:%02x%02x/%02x%02x/%02x%02x\x1b\\", code, r, r, g, g, b, b)
}

// answerCSI answers questions about the terminal's kind and the cursor.
func (s *Screen) answerCSI(raw string, final byte) {
	switch {
	case final == 'c' && (raw == "" || raw == "0"):
		s.reply("\x1b[?62;22c") // a VT220 with colors
	case final == 'n' && raw == "5":
		s.reply("\x1b[0n")
	case final == 'n' && raw == "6":
		at := s.active()
		s.reply("\x1b[%d;%dR", at.curRow+1, min(at.curCol, s.cols-1)+1)
	}
}
