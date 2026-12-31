package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"lithe.local/mottyterminal/internal/term"
)

// startVisibleSession places the grid's first cell at the origin, and the margins around it.
func startVisibleSession(t *testing.T, width, height int, originX, originY float32) (*session, *fakeStream) {
	t.Helper()
	h := &fakeStream{credit: 64 << 10}
	s := newSession(h)
	t.Cleanup(s.stop)
	configure(t, s, "")
	if s.start([]byte("{}")) != ok {
		t.Fatal("start failed")
	}
	width, height = width+2*padX, height+2*padY
	if s.viewport(viewport{
		width: width, height: height, widthPX: width, heightPX: height,
		originX: originX - padX, originY: originY - padY, visible: true, focused: true,
	}) != ok {
		t.Fatal("viewport failed")
	}
	return s, h
}

func copyText(t *testing.T, s *session, cap int) string {
	t.Helper()
	buf := make([]byte, cap)
	n, rc := s.copySelection(buf)
	if rc != ok {
		t.Fatalf("copySelection rc=%d", rc)
	}
	return string(buf[:n])
}

func TestCopySelectionStopsAtByteBudget(t *testing.T) {
	s, _ := startVisibleSession(t, 400, 110, 0, 0)
	s.screen.Write([]byte(strings.Repeat("a\t界e\u0301\r\n", 2000)))
	first, _ := s.screen.RetainedFrom()
	s.selection = terminalSelection{
		selected: true,
		anchor:   term.Point{Line: first + 1999, Column: 10},
		focus:    term.Point{Line: first},
	}
	for _, test := range []struct {
		block bool
		want  string
	}{
		{false, "a\t界e\u0301\na\t界e\u0301"},
		{true, "a       界e\u0301\na       界e\u0301"},
	} {
		s.selection.block = test.block
		for limit := 1; limit <= len(test.want); limit++ {
			want := test.want[:limit]
			for !utf8.ValidString(want) {
				want = want[:len(want)-1]
			}
			if got := copyText(t, s, limit); got != want {
				t.Fatalf("block=%t limit=%d: got %q, want %q", test.block, limit, got, want)
			}
		}
		dst := make([]byte, len(test.want))
		allocs := testing.AllocsPerRun(10, func() {
			n, rc := s.copySelection(dst)
			if rc != ok || n != len(dst) {
				t.Fatalf("copy returned %d bytes, status %d", n, rc)
			}
		})
		if allocs > 0 {
			t.Errorf("block=%t: copying into caller buffer allocated %.0f times", test.block, allocs)
		}
	}
}

func TestPointerOriginAndSelectionCopy(t *testing.T) {
	s, _ := startVisibleSession(t, 200, 110, 100, 50)
	s.screen.Write([]byte("hello world\r\nsecond line\r\nthird row"))

	// Local (0,0) is window (100, 50). Drag across "world" (cols 6..10 on row 0).
	if pos := s.positionAt(100+6*cellWidth+2, 50+3); pos.Column != 6 || pos.Row != 0 {
		t.Fatalf("positionAt = %+v, want {6, 0}", pos)
	}
	if !s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: 100 + 6*cellWidth + 1, y: 50 + 2}) {
		t.Fatal("pointerDown not handled")
	}
	if !s.pointer(pointerEvent{kind: pointerMove, flags: pointerCaptured, x: 100 + 10*cellWidth + 1, y: 50 + 2}) {
		t.Fatal("pointerMove not handled")
	}
	if !s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: 100 + 10*cellWidth + 1, y: 50 + 2}) {
		t.Fatal("pointerUp not handled")
	}
	if got := copyText(t, s, 256); got != "world" {
		t.Fatalf("drag copy = %q, want %q", got, "world")
	}

	// Selection paint produces a highlight rect before text.
	ops := paint(t, s)
	foundSel := false
	for _, op := range ops {
		if op.color == s.look.selection && op.x == 6*cellWidth && op.y == 0 && op.w == 5*cellWidth && op.h == cellHeight {
			foundSel = true
			break
		}
	}
	if !foundSel {
		t.Fatalf("missing selection highlight rect in %+v", ops)
	}

	// Shift-click extends selection to row 1 col 5 ("second").
	if !s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, modifiers: gfx.ModifierShift, x: 100 + 5*cellWidth + 1, y: 50 + cellHeight + 2}) {
		t.Fatal("shift-click not handled")
	}
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, modifiers: gfx.ModifierShift, flags: pointerCaptured, x: 100 + 5*cellWidth + 1, y: 50 + cellHeight + 2})
	if got := copyText(t, s, 256); got != "world\nsecond" {
		t.Fatalf("shift-extend copy = %q, want %q", got, "world\nsecond")
	}

	// Double-click selects word "second".
	s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, clickCount: 2, x: 100 + 2*cellWidth + 1, y: 50 + cellHeight + 2})
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: 100 + 2*cellWidth + 1, y: 50 + cellHeight + 2})
	if got := copyText(t, s, 256); got != "second" {
		t.Fatalf("double-click copy = %q, want %q", got, "second")
	}

	// Triple-click selects whole line "second line".
	s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, clickCount: 3, x: 100 + 2*cellWidth + 1, y: 50 + cellHeight + 2})
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: 100 + 2*cellWidth + 1, y: 50 + cellHeight + 2})
	if got := copyText(t, s, 256); got != "second line" {
		t.Fatalf("triple-click copy = %q, want %q", got, "second line")
	}

	// Block selection (Alt on darwin/windows, Ctrl+Alt on linux) across rows 0..1 cols 1..3.
	blockMods := blockSelectionModifiers()
	s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, modifiers: blockMods, x: 100 + 1*cellWidth + 1, y: 50 + 2})
	s.pointer(pointerEvent{kind: pointerMove, modifiers: blockMods, flags: pointerCaptured, x: 100 + 3*cellWidth + 1, y: 50 + cellHeight + 2})
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, modifiers: blockMods, flags: pointerCaptured, x: 100 + 3*cellWidth + 1, y: 50 + cellHeight + 2})
	if got := copyText(t, s, 256); got != "ell\neco" {
		t.Fatalf("block copy = %q, want %q", got, "ell\neco")
	}

	// Clear drops selection.
	if s.clear() != ok || copyText(t, s, 256) != "" {
		t.Fatalf("clear did not drop selection")
	}
}

// On Linux the block chord, Ctrl+Alt, contains the link modifier, Ctrl: the press must start a
// block over text and links instead of opening them, while Ctrl alone still opens them.
func TestBlockChordIsNotALinkClick(t *testing.T) {
	previous := interactionPlatform
	t.Cleanup(func() { interactionPlatform = previous })
	for _, platform := range []string{"linux", "darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			interactionPlatform = platform
			s, h := startVisibleSession(t, 400, 110, 0, 0)
			s.screen.Write([]byte("https://a.dev/x\r\nmain.go:12"))
			at := func(column, row int) (float32, float32) {
				return float32(column)*cellWidth + 1, float32(row)*cellHeight + 2
			}
			before := len(h.events)
			block := blockSelectionModifiers()
			x, y := at(1, 0)
			s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, modifiers: block, x: x, y: y})
			x, y = at(3, 1)
			s.pointer(pointerEvent{kind: pointerMove, modifiers: block, flags: pointerCaptured, x: x, y: y})
			s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, modifiers: block, flags: pointerCaptured, x: x, y: y})
			if got := copyText(t, s, 256); got != "ttp\nain" {
				t.Fatalf("block copy = %q, want %q", got, "ttp\nain")
			}
			if len(h.events) != before {
				t.Fatalf("block selection opened a link: %v", h.events[before:])
			}
			x, y = at(2, 0)
			s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, modifiers: linkModifier(), x: x, y: y})
			if len(h.events) != before+1 {
				t.Fatalf("link click sent %d events, want 1", len(h.events)-before)
			}
		})
	}
}

func TestMouseTrackingPassthroughAndShiftOverride(t *testing.T) {
	s, h := startVisibleSession(t, 200, 110, 40, 20)
	// Enable SGR mouse reporting (mode 1000 + 1006).
	s.screen.Write([]byte("\x1b[?1000h\x1b[?1006hhello world"))
	if s.cursorShape() != cursorDefault {
		t.Fatalf("cursor in mouse mode = %d, want default (%d)", s.cursorShape(), cursorDefault)
	}

	// Press and release at cell (2, 1) -> 1-based (3, 2).
	s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: 40 + 2*cellWidth + 1, y: 20 + 1*cellHeight + 1})
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: 40 + 2*cellWidth + 1, y: 20 + 1*cellHeight + 1})
	if got := h.input.String(); got != "\x1b[<0;3;2M\x1b[<0;3;2m" {
		t.Fatalf("mouse report = %q, want SGR press+release", got)
	}
	h.input.Reset()

	// Shift overrides mouse reporting for local selection.
	s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, modifiers: gfx.ModifierShift, x: 40 + 0*cellWidth + 1, y: 20 + 1})
	s.pointer(pointerEvent{kind: pointerMove, modifiers: gfx.ModifierShift, flags: pointerCaptured, x: 40 + 4*cellWidth + 1, y: 20 + 1})
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, modifiers: gfx.ModifierShift, flags: pointerCaptured, x: 40 + 4*cellWidth + 1, y: 20 + 1})
	if h.input.Len() != 0 {
		t.Fatalf("shift-drag leaked mouse report: %q", h.input.String())
	}
	if got := copyText(t, s, 64); got != "hello" {
		t.Fatalf("shift-override copy = %q, want %q", got, "hello")
	}

	// Wheel in mouse reporting sends wheel report.
	if !s.scroll(scrollEvent{x: 40 + 1*cellWidth, y: 20 + 1, deltaY: -cellHeight}) {
		t.Fatal("mouse wheel not handled")
	}
	if got := h.input.String(); !strings.Contains(got, "\x1b[<64;") {
		t.Fatalf("mouse wheel report = %q, want SGR wheel up", got)
	}
}

func TestWheelScrollAndScrollbarDrag(t *testing.T) {
	s, _ := startVisibleSession(t, 200, 4*cellHeight, 50, 30)
	for i := 1; i <= 20; i++ {
		s.screen.Write([]byte(fmt.Sprintf("line %02d\r\n", i)))
	}
	if s.screen.Scrollback() == 0 {
		t.Fatal("expected scrollback")
	}

	// Primary-modifier scroll stays unclaimed for host zoom.
	if s.scroll(scrollEvent{modifiers: linkModifier(), x: 60, y: 40, deltaY: -cellHeight}) {
		t.Fatal("primary-modifier scroll should be left unclaimed for host zoom")
	}

	// Negative deltaY scrolls up into history.
	if !s.scroll(scrollEvent{x: 60, y: 40, deltaY: -2 * cellHeight}) {
		t.Fatal("wheel scroll not handled")
	}
	if s.screen.ViewOffset() != 2 {
		t.Fatalf("ViewOffset = %d, want 2", s.screen.ViewOffset())
	}

	// Scrollbar paints when scrolled.
	width, height := float32(s.view.width), float32(s.view.height)
	thumbOp := func() paintOp {
		ops := paint(t, s)
		return ops[len(ops)-1]
	}
	if op := thumbOp(); op.color != withAlpha(s.look.foreground, 56) || op.x+padX+op.w >= width || op.w >= cellWidth {
		t.Fatalf("scrollbar thumb: %+v", op)
	}

	// Drag thumb to the top of the track -> scrolls to top of scrollback.
	_, thumb, ok := s.scrollbarGeometry(width, height)
	if !ok {
		t.Fatal("expected scrollbar geometry")
	}
	thumbX := 50 - padX + thumb.x + 1
	thumbY := 30 - padY + thumb.y + 1
	if !s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: thumbX, y: thumbY}) {
		t.Fatal("scrollbar thumb press not handled")
	}
	if !s.pointer(pointerEvent{kind: pointerMove, flags: pointerCaptured, x: thumbX, y: 30 - padY}) {
		t.Fatal("scrollbar thumb drag not handled")
	}
	if op := thumbOp(); op.color != withAlpha(s.look.foreground, 140) {
		t.Fatalf("dragged scrollbar thumb: %+v", op)
	}
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: thumbX, y: 30 - padY})
	if s.screen.ViewOffset() != s.screen.Scrollback() {
		t.Fatalf("after dragging to top ViewOffset = %d, want %d", s.screen.ViewOffset(), s.screen.Scrollback())
	}

	// Clicking below the thumb pages down toward live screen.
	before := s.screen.ViewOffset()
	if !s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: thumbX, y: float32(30 + 4*cellHeight - 2)}) {
		t.Fatal("scrollbar track page-down not handled")
	}
	if s.screen.ViewOffset() >= before {
		t.Fatalf("track page-down did not move toward bottom: before=%d after=%d", before, s.screen.ViewOffset())
	}
}

func TestLinkHoverAndClickEmission(t *testing.T) {
	s, h := startVisibleSession(t, 400, 110, 20, 10)
	s.screen.Write([]byte("\x1b]8;;https://example.test/osc\x07DOCS\x1b]8;;\x07 src/main.go:12:4"))

	// Hover over OSC 8 link -> hand cursor + underline rect.
	s.pointer(pointerEvent{kind: pointerMove, x: 20 + 1*cellWidth + 1, y: 10 + 5})
	if s.cursorShape() != cursorHand {
		t.Fatalf("cursor over OSC 8 link = %d, want hand (%d)", s.cursorShape(), cursorHand)
	}
	ops := paint(t, s)
	hasUnderline := false
	for _, op := range ops {
		if op.color == s.look.foreground && op.h == 1 && op.w == 4*cellWidth {
			hasUnderline = true
			break
		}
	}
	if !hasUnderline {
		t.Fatalf("missing link underline in %+v", ops)
	}

	// Primary-modifier click on OSC 8 emits openLink.
	h.events = nil
	if !s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, modifiers: linkModifier(), x: 20 + 1*cellWidth + 1, y: 10 + 5}) {
		t.Fatal("link click not handled")
	}
	if len(h.events) != 1 {
		t.Fatalf("events = %v, want 1", h.events)
	}
	var ev map[string]string
	if err := json.Unmarshal([]byte(h.events[0]), &ev); err != nil {
		t.Fatal(err)
	}
	if ev["event"] != "openLink" || ev["uri"] != "https://example.test/osc" {
		t.Fatalf("openLink payload = %+v", ev)
	}

	// Primary-modifier hover over plain-text token -> hand cursor + underline.
	tokenX := float32(20 + 7*cellWidth + 1)
	s.pointer(pointerEvent{kind: pointerMove, modifiers: linkModifier(), x: tokenX, y: 10 + 5})
	if s.cursorShape() != cursorHand {
		t.Fatalf("cursor over modifier+token = %d, want hand", s.cursorShape())
	}

	// Primary-modifier click on plain-text token emits openTextLink.
	h.events = nil
	if !s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, modifiers: linkModifier(), x: tokenX, y: 10 + 5}) {
		t.Fatal("text link click not handled")
	}
	if len(h.events) != 1 {
		t.Fatalf("events = %v, want 1", h.events)
	}
	ev = nil
	if err := json.Unmarshal([]byte(h.events[0]), &ev); err != nil {
		t.Fatal(err)
	}
	if ev["event"] != "openTextLink" || ev["text"] != "src/main.go:12:4" {
		t.Fatalf("openTextLink payload = %+v", ev)
	}

	// Exit clears hover link and restores text cursor.
	s.pointer(pointerEvent{kind: pointerExit})
	if s.cursorShape() != cursorText {
		t.Fatalf("cursor after exit = %d, want text", s.cursorShape())
	}
}

func TestPromptClickRejectsUntrustedMarks(t *testing.T) {
	for _, tc := range []struct{ name, config, command, prompt string }{
		{"no integration", "", ";motty=other", ";motty=other"},
		{"no suffix", "current", "", ""},
		{"missing command", "current", "", ";motty=current"},
		{"wrong session", "current", ";motty=other", ";motty=other"},
		{"untrusted command", "current", ";motty=other", ";motty=current"},
		{"untrusted prompt", "current", ";motty=current", ";motty=other"},
		{"invalid token", "invalid;field", ";motty=invalid;field", ";motty=invalid;field"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, h := newGrid(t, 30, 5, `"behavior":{"promptToken":"`+tc.config+`"}`)
			// A later appearance update must not authorize a different shell.
			configure(t, s, `"behavior":{"promptToken":"other"}`)
			if tc.name != "missing command" {
				h.output.WriteString("\x1b]133;C" + tc.command + "\a")
			}
			h.output.WriteString("\x1b]133;A" + tc.prompt + "\a$ \x1b]133;B" + tc.prompt + "\aecho hello")
			if s.pump(readable, 100000) != ok || !strings.Contains(snapshot(t, s, 128), "echo hello") {
				t.Fatal("command was not displayed")
			}
			x, y := float32(padX+2*cellWidth+1), float32(padY+5)
			s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: x, y: y})
			s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: x, y: y})
			if h.input.Len() != 0 {
				t.Fatal("untrusted prompt enabled cursor movement")
			}
		})
	}
}

func TestPromptClickToMoveCursor(t *testing.T) {
	s, h := newGrid(t, 30, 5, `"behavior":{"promptToken":"t"}`)
	// Enable command reporting via OSC 133: C (command start), D (command end), A (prompt start), B (input start), typed text.
	h.output.WriteString("\x1b]133;C;motty=t\x07\x1b]133;D;0;motty=t\x07\x1b]133;A;motty=t\x07$ \x1b]133;B;motty=t\x07echo hello")
	if s.pump(readable, 100000) != ok || !s.screen.CommandReporting() {
		t.Fatal("expected CommandReporting to be enabled")
	}
	// Cursor is at col 12 (end of "$ echo hello"). Click on 'e' at col 2 -> 10 left arrows.
	h.input.Reset()
	clickX := float32(padX + 2*cellWidth + 1)
	clickY := float32(padY + 5)
	s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: clickX, y: clickY})
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: clickX, y: clickY})
	want := strings.Repeat("\x1b[D", 10)
	if got := h.input.String(); got != want {
		t.Fatalf("prompt click input = %q, want %q", got, want)
	}

	// A redraw moves the caret left; application cursor mode now needs SS3 right.
	h.output.WriteString("\x1b[10D\x1b[?1h")
	if s.pump(readable, 100000) != ok {
		t.Fatal("caret redraw failed")
	}
	h.input.Reset()
	s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: clickX + 3*cellWidth, y: clickY})
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: clickX + 3*cellWidth, y: clickY})
	if h.input.String() != strings.Repeat("\x1bOC", 3) {
		t.Fatal("expected three application-mode right arrows")
	}

	// A drag selection on the prompt must NOT send cursor moves.
	h.input.Reset()
	s.pointer(pointerEvent{kind: pointerDown, button: pointerButtonPrimary, x: clickX, y: clickY})
	s.pointer(pointerEvent{kind: pointerMove, flags: pointerCaptured, x: padX + 5*cellWidth + 1, y: clickY})
	s.pointer(pointerEvent{kind: pointerUp, button: pointerButtonPrimary, flags: pointerCaptured, x: padX + 5*cellWidth + 1, y: clickY})
	if h.input.Len() != 0 {
		t.Fatalf("drag sent unexpected cursor moves: %q", h.input.String())
	}
}
