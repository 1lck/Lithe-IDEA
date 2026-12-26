package main

import (
	"time"

	"lithe.local/mottyterminal/internal/term"
)

const (
	cursorBlinkHalf = 530 * time.Millisecond
	cursorBlinkSpan = 20 * time.Second
)

// moment is what a paint callback knows about time.
type moment struct {
	now   time.Duration
	still bool // the user wants less motion, or the host has no clock
}

// cursorBlink times the blink from the moment the cursor last moved or the
// terminal got the keyboard, so it is always lit where something just happened.
type cursorBlink struct {
	since time.Duration
	x, y  int
	seen  bool // since is meaningful: the cursor was painted blinking
}

// lit reports whether the cursor shows now, and how long until that changes
// (0 for never). It stops lit after a while, so an idle terminal costs no frames.
func (b *cursorBlink) lit(at moment, x, y int) (bool, time.Duration) {
	if !b.seen || b.x != x || b.y != y {
		*b = cursorBlink{since: at.now, x: x, y: y, seen: true}
	}
	elapsed := max(at.now-b.since, 0)
	if elapsed >= cursorBlinkSpan || at.still {
		return true, 0
	}
	phase := elapsed % (2 * cursorBlinkHalf)
	if phase < cursorBlinkHalf {
		return true, cursorBlinkHalf - phase
	}
	return false, 2*cursorBlinkHalf - phase
}

// cursorPaint is the cursor of one frame. All of its layers must agree, so the
// first one decides it.
type cursorPaint struct {
	at      term.Cursor
	shown   bool
	focused bool
	next    time.Duration // until the blink changes, 0 for never
}

func (s *session) placeCursor(at moment) cursorPaint {
	c := cursorPaint{at: s.screen.Cursor(), focused: s.view.focused}
	_, rows := s.screen.Size()
	c.shown = c.at.Visible && c.at.Y < rows && !s.ended && s.composing == 0
	if !c.shown || !c.focused || c.at.Steady {
		s.blink = cursorBlink{}
		return c
	}
	c.shown, c.next = s.blink.lit(at, c.at.X, c.at.Y)
	return c
}

// inverts reports whether the cursor is a filled block, whose cell is part of
// the grid: the block lies under the text and the text on it takes the ground.
func (c cursorPaint) inverts() bool {
	return c.shown && c.focused && c.at.Style == term.CursorBlock
}

// span is the cells the cursor covers: two on a wide character.
func (s *session) cursorSpan(c cursorPaint) (from, to int) {
	row := s.screen.Row(c.at.Y)
	from, to = c.at.X, c.at.X+1
	if from < len(row.Cells) && row.Cells[from].Attr&term.WideTail != 0 && from > 0 {
		from--
	}
	if from < len(row.Cells) && row.Cells[from].Attr&term.WideHead != 0 {
		to = from + 2
	}
	return from, to
}

// caret is where an input method composes: the cursor's cell and as many more to its right as
// the composition takes. It follows a program that hides the cursor and draws its own, and stays
// on the last row while the view is scrolled back.
func (s *session) caret() (pixelRect, int) {
	if !s.started || s.closing {
		return pixelRect{}, later
	}
	s.arrange()
	_, rows := s.screen.Size()
	at := s.screen.Cursor()
	row := max(0, min(at.Y, rows-1))
	x, y := s.origin(row)
	return pixelRect{x + float32(at.X)*s.look.cellW, y, float32(1+s.composing) * s.look.cellW, s.look.cellH}, ok
}

func (s *session) paintCursor(dst canvas, l *look, c cursorPaint) int {
	if s.composing > 0 {
		// The host draws the composition above this, not mixed with the program's text.
		r, rc := s.caret()
		if rc != ok {
			return ok
		}
		r.w -= l.cellW
		return dst.rect(r, l.solid)
	}
	if !c.shown || c.inverts() {
		return ok
	}
	from, to := s.cursorSpan(c)
	r, visible := s.cells(c.at.Y, from, to)
	if !visible {
		return ok
	}
	switch c.at.Style {
	case term.CursorUnderline:
		h := min(l.underline, r.h)
		return dst.rect(pixelRect{r.x, r.y + r.h - h, r.w, h}, l.cursor)
	case term.CursorBar:
		return dst.rect(pixelRect{r.x, r.y, min(l.bar, r.w), r.h}, l.cursor)
	}
	// A block is an outline while the terminal does not have the keyboard.
	for _, edge := range [...]pixelRect{
		{r.x, r.y, r.w, 1}, {r.x, r.y + r.h - 1, r.w, 1}, {r.x, r.y, 1, r.h}, {r.x + r.w - 1, r.y, 1, r.h},
	} {
		if rc := dst.rect(edge, l.cursor); rc != ok {
			return rc
		}
	}
	return ok
}
