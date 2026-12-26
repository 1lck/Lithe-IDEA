package pty

import (
	"fmt"
	"strings"

	"alma-herdr/core"
)

// wheelMost is how many steps of the wheel are sent at once.
const wheelMost = 10

// takesWheel says whether the wheel is for the program rather than for the
// lines above the screen: a full-screen program has none, and scrolls what it
// shows itself. The caller holds the lock.
func (s *Screen) takesWheel(agent core.AgentKind) bool {
	return s.altActive && (s.mouse != 0 || s.alternateScroll || scrollsUnasked(agent))
}

// terminal is the snapshot of a screen that agent draws on.
func (s *Screen) terminal(agent core.AgentKind) core.TerminalSnapshot {
	snap := s.Snapshot().ToTerminalSnapshot()
	s.mu.Lock()
	snap.TakesWheel = s.takesWheel(agent)
	s.mu.Unlock()
	return snap
}

// scrollsUnasked are the CLIs whose full-screen mode scrolls on the wheel, also
// where nothing says that they track the mouse. One that does not drops it.
func scrollsUnasked(agent core.AgentKind) bool {
	switch agent {
	case core.AgentClaude, core.AgentPi, core.AgentOmp:
		return true
	}
	return false
}

// WheelInput is what the wheel types over the cell col, row, both counted from
// 1: lines down, or up when negative. It is empty when the wheel is not for the
// program.
func (s *Screen) WheelInput(agent core.AgentKind, lines, col, row int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if lines == 0 || !s.takesWheel(agent) {
		return nil
	}
	button, arrow, steps := 65, byte('B'), lines
	if lines < 0 {
		button, arrow, steps = 64, 'A', -lines
	}
	col, row = clampInt(col, 1, s.cols), clampInt(row, 1, s.rows)
	step := fmt.Sprintf("\x1b[<%d;%d;%dM", button, col, row)
	switch {
	case s.mouse != 0 && !s.mouseSGR:
		if col > 223 || row > 223 {
			return nil // this encoding has no words for it
		}
		step = "\x1b[M" + string([]byte{byte(32 + button), byte(32 + col), byte(32 + row)})
	case s.mouse == 0 && s.alternateScroll:
		step = string(encodeArrow(arrow, 1, s.appCursor))
	}
	return []byte(strings.Repeat(step, min(steps, wheelMost)))
}
