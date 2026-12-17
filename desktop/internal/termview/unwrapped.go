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
// offset that still has content.
type unwrappedState struct {
	offset, limit int
	fragments     []wrapFragment
	caret         term.Position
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
	u.fragments = u.fragments[:0]
	u.limit = 0
	if !v.unwrapActive() || cols < 1 || rows < 1 {
		u.offset = 0
		return
	}
	cursor := v.screen.Cursor()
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
		u.limit = max(u.limit, x+used-cols)
		if line.Wrapped && row+1 < rows {
			x += width
		} else {
			x, y = 0, y+1
		}
	}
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
