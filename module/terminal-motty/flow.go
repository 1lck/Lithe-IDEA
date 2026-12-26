package main

import (
	"math"

	"lithe.local/mottyterminal/internal/term"
)

// The grid keeps clear of the panel's edges, as the desktop's other panes do.
const (
	padX = 14
	padY = 8
)

// place is where one row of the screen is drawn, in cells.
type place struct{ x, y, width int }

// flow lays out the screen's rows. A row is drawn where it is, unless word wrap
// is off: then the rows one long line was wrapped into are drawn side by side,
// and the view scrolls sideways over them.
type flow struct {
	places    []place // one for each row of the screen
	version   uint64  // of the screen they describe, when valid
	cols      int
	valid     bool
	unwrapped bool
	offset    int // cells the view is scrolled to the right
	limit     int // the most it can be with content still in view
	caret     term.Position
}

// unwraps reports whether long lines are drawn unwrapped. A program that owns
// the grid (alternate screen, mouse tracking) keeps the layout it made.
func (s *session) unwraps() bool {
	modes := s.screen.Modes()
	return s.look.noWrap && !modes.AltScreen && modes.Mouse == term.MouseOff
}

// arrange brings the layout up to date with the screen. It never scrolls the
// view to the cursor, so a hit test may call it.
func (s *session) arrange() *flow {
	f := &s.flow
	cols, rows := s.screen.Size()
	unwrapped := s.unwraps()
	if f.valid && f.version == s.screen.Version() && f.unwrapped == unwrapped && f.cols == cols && len(f.places) == rows {
		return f
	}
	f.version, f.valid, f.unwrapped, f.cols = s.screen.Version(), true, unwrapped, cols
	f.places, f.limit = f.places[:0], 0
	if !unwrapped {
		f.offset = 0
		for y := range rows {
			f.places = append(f.places, place{y: y, width: cols})
		}
		return f
	}
	cursor := s.screen.Cursor()
	x, y := 0, 0
	for row := range rows {
		line := s.screen.Row(row)
		goesOn := line.Wrapped && row+1 < rows
		width := cols
		if goesOn {
			// A wide character that did not fit leaves the last cell to the next row.
			width = max(1, min(cols, s.screen.WrapWidth(line, s.screen.Row(row+1))))
		}
		f.places = append(f.places, place{x, y, width})
		used := min(line.Used, cols)
		if cursor.Visible && row == cursor.Y {
			used = max(used, min(cursor.X+1, cols))
		}
		f.limit = max(f.limit, x+used-cols)
		if goesOn {
			x += width
		} else {
			x, y = 0, y+1
		}
	}
	f.offset = max(0, min(f.offset, f.limit))
	return f
}

// follow scrolls sideways to a cursor that moved, so typing stays in view.
func (s *session) follow() {
	f := s.arrange()
	cursor := s.screen.Cursor()
	caret := term.Position{Row: cursor.Y, Column: cursor.X}
	if !f.unwrapped || !cursor.Visible || caret == f.caret || cursor.Y >= len(f.places) {
		return
	}
	f.caret = caret
	at := f.places[cursor.Y].x + cursor.X
	if at < f.cols {
		f.offset = 0 // a new prompt shows from its beginning
	} else if at < f.offset {
		f.offset = at
	} else if at >= f.offset+f.cols {
		f.offset = at - f.cols + 1
	}
	f.offset = max(0, min(f.offset, f.limit))
}

// scrollSideways moves the unwrapped view by cells and reports whether it did.
func (s *session) scrollSideways(cells int) bool {
	f := s.arrange()
	offset := max(0, min(f.offset+cells, f.limit))
	if !f.unwrapped || offset == f.offset {
		return false
	}
	f.offset = offset
	return true
}

// window is the part [from, to) of a row's cells the view shows.
func (f *flow) window(row, from, to int) (int, int, bool) {
	p := f.places[row]
	from, to = max(from, f.offset-p.x), min(to, p.width, f.offset+f.cols-p.x)
	return from, to, from < to
}

// origin is where a row's cell 0 is drawn, which may be left of the view.
func (s *session) origin(row int) (x, y float32) {
	p := s.flow.places[row]
	return padX + float32(p.x-s.flow.offset)*s.look.cellW, padY + float32(p.y)*s.look.cellH
}

// cells is the rectangle the visible part of a row's cells [from, to) takes.
func (s *session) cells(row, from, to int) (pixelRect, bool) {
	from, to, ok := s.flow.window(row, from, to)
	x, y := s.origin(row)
	return pixelRect{x + float32(from)*s.look.cellW, y, float32(to-from) * s.look.cellW, s.look.cellH}, ok
}

// positionAt is the screen cell under a point of the window, or the nearest one.
func (s *session) positionAt(x, y float32) term.Position {
	cols, rows := s.screen.Size()
	if cols <= 0 || rows <= 0 {
		return term.Position{}
	}
	cell := func(at, size float32, count int) int {
		return max(0, min(count-1, int(math.Floor(float64(at/size)))))
	}
	f := s.arrange()
	column := cell(x-s.view.originX-padX, s.look.cellW, cols) + f.offset
	line := cell(y-s.view.originY-padY, s.look.cellH, rows)
	var found term.Position
	for row, p := range f.places {
		if p.y > line {
			break
		}
		found = term.Position{Row: row, Column: max(0, min(p.width-1, column-p.x))}
		if p.y == line && column < p.x+p.width {
			break
		}
	}
	return found
}
