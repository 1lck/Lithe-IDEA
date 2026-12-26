package main

import (
	"testing"
	"time"
)

type clocked struct {
	recording
	next time.Duration
}

func (c *clocked) frameIn(delay time.Duration) int {
	c.next = delay
	return ok
}

func paintAt(t *testing.T, s *session, at moment) clocked {
	t.Helper()
	var ops clocked
	if s.paint(&ops, at, float32(s.view.width), float32(s.view.height)) != ok {
		t.Fatalf("paint refused after %+v", ops)
	}
	return ops
}

// A block lies under the text, whose cell takes the ground color, and it covers
// both cells of a wide character.
func TestBlockCursorInvertsItsCell(t *testing.T) {
	s, _ := newGrid(t, 20, 3, `"colors":{"cursor":"#ff0000"}`)
	l := s.look
	s.screen.Write([]byte("abc中d\x1b[1;2H"))
	ops := paint(t, s)
	if len(ops) != 7 || ops[1] != (paintOp{x: 10, w: 10, h: 22, color: rgba{255, 0, 0, 255}}) {
		t.Fatalf("block: %+v", ops)
	}
	for i, want := range []paintOp{{text: "a", color: l.foreground}, {text: "b", color: l.solid}, {text: "c", color: l.foreground}, {text: "中", color: l.foreground}} {
		if got := ops[2+i]; got.text != want.text || got.color != want.color {
			t.Fatalf("run %d: %+v", i, got)
		}
	}
	s.screen.Write([]byte("\x1b[1;4H"))
	ops = paint(t, s)
	if ops[1].x != 30 || ops[1].w != 20 || ops[3].text != "中" || ops[3].color != l.solid {
		t.Fatalf("block on a wide character: %+v", ops)
	}
	// The other pane has the keyboard: an outline, and the text as it was.
	v := s.view
	v.focused = false
	s.viewport(v)
	ops = paint(t, s)
	if len(ops) != 8 || ops[2].color != l.foreground || ops[4].w != 20 || ops[4].h != 1 || ops[7].w != 1 || ops[7].x != 49 {
		t.Fatalf("outline: %+v", ops)
	}
}

func TestCursorShapes(t *testing.T) {
	for _, tt := range []struct {
		config, program string
		want            paintOp
	}{
		{`"cursor":{"shape":"bar"}`, "", paintOp{w: 3, h: 22}},
		{`"cursor":{"shape":"bar","thickness":"thin"}`, "", paintOp{w: 2, h: 22}},
		{`"cursor":{"shape":"underline","thickness":"thick"}`, "", paintOp{y: 19, w: 10, h: 3}},
		{`"cursor":{"shape":"bar"}`, "\x1b[4 q", paintOp{y: 20, w: 10, h: 2}},
		{`"cursor":{"shape":"bar"}`, "\x1b[4 q\x1b[0 q", paintOp{w: 3, h: 22}},
	} {
		s, _ := newGrid(t, 20, 3, tt.config)
		s.screen.Write([]byte(tt.program))
		tt.want.color = s.look.cursor
		if ops := paint(t, s); len(ops) != 2 || ops[1] != tt.want {
			t.Errorf("%s %q: %+v", tt.config, tt.program, ops)
		}
	}
	// The composition of an input method is drawn where the cursor is.
	s, _ := newGrid(t, 20, 3, "")
	s.screen.Write([]byte("ab\x1b[1;2H"))
	s.compose("n\u0303i 你")
	covered := paintOp{x: 10, w: 50, h: 22, color: s.look.solid}
	if ops := paint(t, s); ops[len(ops)-1] != covered {
		t.Errorf("composing: %+v, want %+v last", ops, covered)
	}
	s.compose("")
	if ops := paint(t, s); ops[len(ops)-1] == covered {
		t.Errorf("composed: %+v", ops)
	}
}

func TestCaret(t *testing.T) {
	s, _ := newGrid(t, 20, 3, "")
	for _, tt := range []struct {
		name, program, composing string
		want                     pixelRect
	}{
		{"at the start", "", "", pixelRect{0, 0, 10, 22}},
		{"after text", "a你\r\nab", "", pixelRect{20, 22, 10, 22}},
		{"with a composition", "", "ni 你", pixelRect{20, 22, 60, 22}},
		{"of a program that hides it", "\x1b[?25l\x1b[3;5H", "", pixelRect{40, 44, 10, 22}},
	} {
		s.screen.Write([]byte(tt.program))
		s.compose(tt.composing)
		tt.want.x += padX
		tt.want.y += padY
		if got, rc := s.caret(); rc != ok || got != tt.want {
			t.Errorf("%s: %+v %d, want %+v", tt.name, got, rc, tt.want)
		}
	}
	s.closing = true
	if _, rc := s.caret(); rc != later {
		t.Errorf("closing: %d", rc)
	}
}

func TestCursorBlink(t *testing.T) {
	s, _ := newGrid(t, 20, 3, "")
	shown := func(at time.Duration, still bool) (bool, time.Duration) {
		ops := paintAt(t, s, moment{now: at, still: still})
		return len(ops.recording) == 2, ops.next
	}
	const start = 7 * time.Second
	for _, tt := range []struct {
		name  string
		at    time.Duration
		still bool
		lit   bool
		next  time.Duration
	}{
		{"first frame", 0, false, true, cursorBlinkHalf},
		{"before the half", cursorBlinkHalf - 1, false, true, 1},
		{"off", cursorBlinkHalf, false, false, cursorBlinkHalf},
		{"on again", 2 * cursorBlinkHalf, false, true, cursorBlinkHalf},
		{"less motion", 3 * cursorBlinkHalf, true, true, 0},
		{"idle", cursorBlinkSpan + 1, false, true, 0},
	} {
		if lit, next := shown(start+tt.at, tt.still); lit != tt.lit || next != tt.next {
			t.Errorf("%s: lit %v, next %v", tt.name, lit, next)
		}
	}
	// Typing starts it over, and a steady cursor asks for no frames.
	s.screen.Write([]byte("\r\n"))
	if lit, next := shown(start+cursorBlinkSpan+cursorBlinkHalf, false); !lit || next != cursorBlinkHalf {
		t.Errorf("after a move: lit %v, next %v", lit, next)
	}
	s.screen.Write([]byte("\x1b[2 q"))
	if lit, next := shown(start+cursorBlinkSpan+2*cursorBlinkHalf, false); !lit || next != 0 {
		t.Errorf("steady: lit %v, next %v", lit, next)
	}
}
