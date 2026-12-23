package main

import (
	"slices"
	"testing"

	"lithe.local/mottyterminal/internal/term"
)

const noWrap = `"behavior":{"disableWordWrap":true}`

// With word wrap off the rows of one long line are drawn side by side, and the
// view follows the cursor sideways.
func TestUnwrappedLines(t *testing.T) {
	s, _ := newGrid(t, 10, 4, noWrap)
	s.screen.Write([]byte("0123456789abcdefghijKLMNO\r\nnext\x1b[?25l"))
	if got := paint(t, s).texts(); !slices.Equal(got, []string{"0123456789", "next"}) {
		t.Fatalf("start of the line: %q", got)
	}
	at := func(column, row int) term.Position {
		return s.positionAt(float32(padX+column*cellWidth+1), float32(padY+row*cellHeight+1))
	}
	if pos := at(3, 1); pos != (term.Position{Row: 3, Column: 3}) {
		t.Fatalf("hit below the long line: %+v", pos)
	}
	// A wheel turn with Shift scrolls sideways, at most to the end of the text.
	for range 40 {
		s.scroll(scrollEvent{deltaX: 5 * cellWidth, flags: scrollPrecise, x: 20, y: 20})
	}
	ops := paint(t, s)
	if got := ops.texts(); !slices.Equal(got, []string{"fghijKLMNO"}) || ops[1].x != 0 {
		t.Fatalf("end of the line: %+v", ops)
	}
	if pos := at(4, 0); pos != (term.Position{Row: 1, Column: 9}) {
		t.Fatalf("hit in the second row: %+v", pos)
	}
	if pos := at(5, 0); pos != (term.Position{Row: 2, Column: 0}) {
		t.Fatalf("hit in the third row: %+v", pos)
	}
	// Typing brings the cursor back into view.
	s.screen.Write([]byte("\x1b[?25h!"))
	if got := paint(t, s).texts(); !slices.Equal(got, []string{"0123456789", "next!"}) {
		t.Fatalf("after typing: %q", got)
	}
	// A program that owns the screen keeps its own layout, as does the switch.
	s.screen.Write([]byte("\x1b[?1000h"))
	if got := paint(t, s).texts(); len(got) != 4 {
		t.Fatalf("mouse tracking: %q", got)
	}
	s.screen.Write([]byte("\x1b[?1000l"))
	configure(t, s, "")
	if got := paint(t, s).texts(); !slices.Equal(got, []string{"0123456789", "abcdefghij", "KLMNO", "next!"}) {
		t.Fatalf("wrapped: %q", got)
	}
}

// A wide character that did not fit moves to the next row whole, so the cell it
// left is no gap in the unwrapped line, and the view never shows half of one.
func TestUnwrappedWideCharacters(t *testing.T) {
	s, _ := newGrid(t, 5, 3, noWrap)
	s.screen.Write([]byte("abcd中ef\x1b[?25l"))
	s.arrange()
	if places := s.flow.places; places[0] != (place{0, 0, 4}) || places[1] != (place{4, 0, 5}) {
		t.Fatalf("places: %+v", places)
	}
	if got := paint(t, s).texts(); !slices.Equal(got, []string{"abcd"}) {
		t.Fatalf("half a character at the right edge: %q", got)
	}
	s.scrollSideways(1)
	if got := paint(t, s).texts(); !slices.Equal(got, []string{"bcd中"}) {
		t.Fatalf("scrolled: %q", got)
	}
}
