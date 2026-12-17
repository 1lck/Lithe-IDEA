package termview

import "github.com/1lck/Lithe-IDEA/desktop/internal/term"

// wrapFragment is one physical row of a wrapped logical line placed side by
// side when word wrap is off. source is the view row (0..rows-1), x is its
// starting cell on the unwrapped display row, y that display row, and width
// the cells the fragment occupies.
type wrapFragment struct {
	source, x, y, width int
}

// unwrappedState is the horizontal layout of a terminal with word wrap off.
// offset is how many cells the view is scrolled right; limit the greatest
// offset that still has content. cols and rows are the grid the fragments were
// laid out for, so a hit test can tell whether they still describe the screen.
type unwrappedState struct {
	offset, limit int
	fragments     []wrapFragment
	caret         term.Position
	cols, rows    int
}

// unwrapActive reports whether the terminal is showing logical lines side by
// side. Programs that own the grid (alternate screen or mouse tracking) keep
// their own layout.
func (v *View) unwrapActive() bool {
	return v.options.WordWrapOff && !v.screen.Modes().AltScreen && v.screen.Modes().Mouse == term.MouseOff
}

// layoutUnwrapped builds the fragments for the current view and clamps the
// horizontal offset. When the cursor moves, the view follows it horizontally
// so typing stays visible.
func (v *View) layoutUnwrapped(cols, rows int) {
	u := &v.unwrapped
	u.limit = v.buildFragments(u, cols, rows)
	u.cols, u.rows = cols, rows
	if len(u.fragments) == 0 {
		u.offset = 0
		return
	}
	cursor := v.screen.Cursor()
	caret := term.Position{Row: cursor.Y, Column: cursor.X}
	if cursor.Visible && caret != u.caret {
		u.caret = caret
		for _, f := range u.fragments {
			if f.source == cursor.Y {
				pos := f.x + cursor.X
				if pos < u.offset {
					u.offset = pos
				} else if pos >= u.offset+cols {
					u.offset = pos - cols + 1
				}
				break
			}
		}
	}
	u.offset = max(0, min(u.offset, u.limit))
}

// buildFragments fills u's fragments with the rows of the current view laid out in
// cols by rows, and returns the greatest offset that still has content. The
// fragments are empty when word wrap is on or the grid has no cells. It reads the
// screen and changes nothing else, so a hit test may call it without moving the
// view sideways.
func (v *View) buildFragments(u *unwrappedState, cols, rows int) int {
	u.fragments = u.fragments[:0]
	if !v.unwrapActive() || cols < 1 || rows < 1 {
		return 0
	}
	cursor := v.screen.Cursor()
	limit := 0
	x, y := 0, 0
	for row := 0; row < rows; row++ {
		line := v.screen.Row(row)
		width := cols
		if line.Wrapped && row+1 < rows {
			next := v.screen.Row(row + 1)
			width = max(1, min(cols, v.screen.WrapWidth(line, next)))
		}
		u.fragments = append(u.fragments, wrapFragment{source: row, x: x, y: y, width: width})
		used := min(line.Used, cols)
		if cursor.Visible && row == cursor.Y {
			used = max(used, min(cursor.X+1, cols))
		}
		limit = max(limit, x+used-cols)
		if line.Wrapped && row+1 < rows {
			x += width
		} else {
			x, y = 0, y+1
		}
	}
	return limit
}

// unwrappedPosition maps a cell of the unwrapped display back to the screen. It
// reads the fragments the last paint laid out when they describe this grid, and lays
// them out into a copy of the state otherwise: a hit test is read-only, so moving
// the pointer over the grid never scrolls the view sideways.
func (v *View) unwrappedPosition(column, row, cols, rows int) term.Position {
	u := &v.unwrapped
	if u.cols == cols && u.rows == rows && len(u.fragments) > 0 {
		return u.position(column, row)
	}
	scratch := unwrappedState{offset: u.offset}
	v.buildFragments(&scratch, cols, rows)
	return scratch.position(column, row)
}

// position maps a cell on the unwrapped grid back to its source terminal row
// and column.
func (u *unwrappedState) position(column, row int) term.Position {
	x := column + u.offset
	var p term.Position
	for _, f := range u.fragments {
		if f.y > row {
			break
		}
		p = term.Position{Row: f.source, Column: max(0, min(f.width-1, x-f.x))}
		if f.y == row && x >= f.x && x < f.x+f.width {
			return p
		}
	}
	return p
}

// fragmentForRow finds the fragment a source row was placed in.
func (v *View) fragmentForRow(row int) (wrapFragment, bool) {
	if !v.unwrapActive() {
		return wrapFragment{source: row, y: row}, true
	}
	for _, f := range v.unwrapped.fragments {
		if f.source == row {
			return f, true
		}
	}
	return wrapFragment{}, false
}
