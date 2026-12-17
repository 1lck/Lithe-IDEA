package termview

import (
	"math"

	"github.com/1lck/Lithe-IDEA/desktop/internal/term"
	"github.com/vivaui/viva/gfx"
)

// Paint draws the terminal into area: the ground, the character grid with its cursor and
// selection, and the scrollbar over the right edge. It also lays the grid out, so the screen
// and the shell always have the size of the area they are painted in, and it starts the
// shell on the first paint, once that size is known.
func (v *View) Paint(canvas *gfx.Canvas, area gfx.Rect, look Look) {
	v.clock, v.paced = canvas.Now(), canvas.HasClock()
	// The cell is measured on this canvas, since the display scale decides the width, and
	// from the font in use on this frame, so a font changed by SetFont lays the grid out anew
	// here and fit hands the new size to the screen and the shell. A row is as tall as the
	// cell times the font's line spacing. Nothing can be laid out before the font has a size.
	cellW, glyphH := canvas.MonoCellSize(v.font.Size, v.font.Face)
	rowH := v.font.rowHeight(glyphH)
	v.cellW, v.glyphH, v.rowH = cellW, glyphH, rowH
	if cellW <= 0 || rowH <= 0 {
		return
	}
	v.fit(geometry{
		area: area,
		left: area.X + padX,
		top:  area.Y + padTop,
		cols: max(int((area.Width-2*padX)/cellW), minCols),
		rows: max(int((area.Height-padTop-padBottom)/rowH), minRows),
	})
	v.applyLook(look)
	v.ensureStarted()
	v.settleShellResize(canvas)
	// A selection dragged past the top or bottom edge scrolls on the frames paintGrid asks
	// for, before the rows of this frame are prepared.
	v.stepSelectionScroll(v.clock)

	canvas.Fill(area, v.pal.ground)
	v.paintGrid(canvas, v.layout)
	v.paintScrollbar(canvas)
}

// paintGrid draws the character grid: for each row its background spans and one fixed-pitch
// label, then the cursor. Rows are prepared once per change of their content; painting a
// screen that did not change builds nothing.
//
// A row is rowHeight tall and its backgrounds, selection and cursor fill all of it, so rows
// tile whatever the line spacing. The label is only glyphHeight tall and is centered in the
// row, so extra line spacing opens up above and below the text.
func (v *View) paintGrid(canvas *gfx.Canvas, layout geometry) {
	pal := &v.pal
	focused := canvas.Focused() == v.cfg.HitID
	cols, rows := v.screen.Size()
	cellWidth, rowHeight, glyphHeight, inset := v.cellW, v.rowH, v.glyphH, v.glyphInset()
	font := v.font
	cursor := v.screen.Cursor()
	composing := v.preedit.Composing

	// The cursor blinks while the terminal has the keyboard and something is happening; it
	// is solid from the moment it moves or the terminal is entered.
	blinkOn := true
	if cursor.Visible && focused && !composing && !cursor.Steady {
		blinkOn = v.blink.on(canvas, cursor.X, cursor.Y)
	} else {
		v.blink.rest(cursor.X, cursor.Y)
	}
	// A block cursor is an inverted cell prepared by the row cache, so it follows the
	// cursor column rather than being a rectangle painted over the text.
	block := cursor.Visible && cursor.Style == term.CursorBlock && focused && !composing && blinkOn
	// The input method draws its composition over the cells from the cursor on, where it
	// replaces whatever the program put there. A program that draws its own cursor (a prompt
	// with placeholder text) hides the real one, so the cells are covered whether the cursor
	// shows or not.
	var covered cellSpan
	if composing && cursor.Y < rows {
		covered = cellSpan{from: cursor.X, to: cursor.X + displayCells(v.preedit.Value)}
	}
	style := gfx.TextStyle{Size: font.Size, Weight: font.Weight, Color: pal.termFG, Mono: true, MonoFace: font.Face}
	labelWidth := float32(math.Ceil(float64(float32(cols)*cellWidth))) + 1

	// The edge scroll of a selection drag steps on a clock, not on pointer events, so the
	// frames that carry it are asked for here for as long as the drag is at an edge.
	if v.selection.dragging && v.selection.edge.direction != 0 {
		canvas.RequestFrameIn(selectionScrollInterval)
	}
	unwrapped := v.unwrapActive()
	if unwrapped {
		v.layoutUnwrapped(cols, rows)
	} else {
		v.unwrapped.fragments = v.unwrapped.fragments[:0]
		v.unwrapped.limit, v.unwrapped.offset = 0, 0
		v.unwrapped.cols, v.unwrapped.rows = 0, 0
	}
	clip := layout.area
	if unwrapped {
		clip.X, clip.Width = layout.left, float32(cols)*cellWidth
	}
	canvas.Clip(clip)
	v.cache.begin()
	selectionMatches := v.selectionMatches()
	highlightMatches := selectionMatches
	if v.find.query != "" && len(v.find.matches) > 0 {
		highlightMatches = v.find.matches
	}
	matchBackground := withAlpha(pal.termFG, 0.25)
	firstMatch := 0
	offset := 0
	count := rows
	if unwrapped {
		offset, count = v.unwrapped.offset, len(v.unwrapped.fragments)
	}
	rowAt := func(index int) wrapFragment {
		if unwrapped {
			return v.unwrapped.fragments[index]
		}
		return wrapFragment{source: index, y: index, width: cols}
	}
	visible := func(f wrapFragment) bool {
		return !unwrapped || f.x < offset+cols && f.x+f.width > offset
	}
	// The first pass lays down every row's backgrounds, so no row's ground covers the text
	// of the row above it that reaches into its cells.
	for index := 0; index < count; index++ {
		f := rowAt(index)
		if !visible(f) {
			continue
		}
		row := f.source
		column := -1
		if block && row == cursor.Y {
			column = cursor.X
		}
		entry := v.cache.row(v.screen.Row(row), cols, column, coveredOn(covered, row == cursor.Y), pal, font.Ligatures, font.Weight)
		left := layout.left + float32(f.x-offset)*cellWidth
		y := layout.top + float32(f.y)*rowHeight
		// What one fragment of the row shows: a row that goes on below leaves the
		// cell a wide character did not fit in to the fragment beside it, so a fill
		// reaching past it would spill over that fragment's first cell.
		width := f.width
		for _, span := range entry.spans {
			to := min(span.to, width)
			if span.from >= to {
				continue
			}
			// Viva snaps each rectangle to the device pixel grid (Fill), the
			// same edge the cell glyphs and runs are placed on. Rounding to a
			// half point here first makes the two disagree at fractional scales.
			from := left + float32(span.from)*cellWidth
			right := left + float32(to)*cellWidth
			canvas.Fill(gfx.Rect{X: from, Y: y, Width: right - from, Height: rowHeight}, span.color)
		}
		if v.hoverLinkValid {
			lineNumber := v.screen.ViewLine(row)
			if from, to, ok := matchSpan(term.SearchMatch{Start: v.hoverLink.Start, End: v.hoverLink.End}, lineNumber, width); ok {
				x1 := left + float32(from)*cellWidth
				x2 := left + float32(to)*cellWidth
				canvas.Fill(gfx.Rect{X: x1, Y: y + rowHeight - 1, Width: x2 - x1, Height: 1}, pal.termFG)
			}
		}
		if len(highlightMatches) > 0 {
			lineNumber := v.screen.ViewLine(row)
			for firstMatch < len(highlightMatches) && highlightMatches[firstMatch].End.Line < lineNumber {
				firstMatch++
			}
			for matchIndex := firstMatch; matchIndex < len(highlightMatches) && highlightMatches[matchIndex].Start.Line <= lineNumber; matchIndex++ {
				if from, to, ok := matchSpan(highlightMatches[matchIndex], lineNumber, width); ok {
					x1 := left + float32(from)*cellWidth
					x2 := left + float32(to)*cellWidth
					canvas.Fill(gfx.Rect{X: x1, Y: y, Width: x2 - x1, Height: rowHeight}, matchBackground)
				}
			}
		}
	}
	// The second pass paints the selection over the backgrounds and each row's text over
	// the selection.
	for index := 0; index < count; index++ {
		f := rowAt(index)
		if !visible(f) {
			continue
		}
		row := f.source
		column := -1
		if block && row == cursor.Y {
			column = cursor.X
		}
		line := v.screen.Row(row)
		entry := v.cache.row(line, cols, column, coveredOn(covered, row == cursor.Y), pal, font.Ligatures, font.Weight)
		left := layout.left + float32(f.x-offset)*cellWidth
		y := layout.top + float32(f.y)*rowHeight
		if from, to, selected := v.selection.span(v.screen.LineNumber(row), line, f.width); selected {
			x1 := left + float32(from)*cellWidth
			x2 := left + float32(to)*cellWidth
			canvas.Fill(gfx.Rect{X: x1, Y: y, Width: x2 - x1, Height: rowHeight}, pal.selection)
		}
		if len(entry.runs) > 0 {
			last := entry.runs[len(entry.runs)-1]
			rowCols := min(int(last.Column+last.Cells)+1, cols)
			rowWidth := min(float32(math.Ceil(float64(float32(rowCols)*cellWidth)))+1, labelWidth)
			// The row's line ID names its text across frames, so a backend that keeps
			// rasterized text (the Windows one) reuses a row's picture when scrolling moves
			// it, and draws only the rows that enter the grid.
			identity := gfx.TextIdentity{}
			if line.ID != 0 {
				identity = gfx.TextIdentity{Owner: v.owner, Item: line.ID}
			}
			canvas.LabelRunsWithIdentity(identity, entry.text, gfx.Rect{X: left, Y: y + inset, Width: rowWidth, Height: glyphHeight}, style, cellWidth, entry.runs)
		}
	}
	v.cache.end(rows)

	cursorLeft, cursorTop := layout.left, layout.top
	if unwrapped {
		if f, ok := v.fragmentForRow(cursor.Y); ok {
			cursorLeft = layout.left + float32(f.x-offset)*cellWidth
			cursorTop = layout.top + float32(f.y)*rowHeight
		}
	} else {
		cursorLeft = layout.left
		cursorTop = layout.top + float32(cursor.Y)*rowHeight
	}
	if cursor.Visible && cursor.Y < rows {
		cursorColor := pal.cursor
		x := cursorLeft + float32(cursor.X)*cellWidth
		y := cursorTop
		switch {
		case !blinkOn:
			// The dark half of a blink.
		case composing:
			// The input method draws over these cells, which the rows left empty.
		case cursor.Style == term.CursorUnderline:
			// The thin cursors keep their shape against the row, like the block that fills it:
			// the underline is its bottom edge and the bar runs its whole height. Neither is
			// thicker than the cell, however small the font.
			height := min(v.cursorThickness.underline(), rowHeight)
			canvas.Fill(gfx.Rect{X: x, Y: y + rowHeight - height, Width: cellWidth, Height: height}, cursorColor)
		case cursor.Style == term.CursorBar:
			canvas.Fill(gfx.Rect{X: x, Y: y, Width: min(v.cursorThickness.bar(), cellWidth), Height: rowHeight}, cursorColor)
		case !focused:
			// A block cursor outlines its cell while the terminal does not have the keyboard.
			canvas.Fill(gfx.Rect{X: x, Y: y, Width: cellWidth, Height: 1}, cursorColor)
			canvas.Fill(gfx.Rect{X: x, Y: y + rowHeight - 1, Width: cellWidth, Height: 1}, cursorColor)
			canvas.Fill(gfx.Rect{X: x, Y: y, Width: 1, Height: rowHeight}, cursorColor)
			canvas.Fill(gfx.Rect{X: x + cellWidth - 1, Y: y, Width: 1, Height: rowHeight}, cursorColor)
		}
	}
	if covered != (cellSpan{}) {
		// The composition itself is drawn by the input method; the terminal only clears the
		// cells it will sit on.
		x := cursorLeft + float32(covered.from)*cellWidth
		y := cursorTop
		canvas.Fill(gfx.Rect{X: x, Y: y, Width: float32(covered.to-covered.from) * cellWidth, Height: rowHeight}, pal.terminal)
	}
	canvas.Unclip()

	// The hit comes after the grid and before the scrollbar, whose track is declared later
	// and so wins the pointer over the strip it covers.
	canvas.HitWithOptions(v.cfg.HitID, layout.area, v.cfg.Messages.Label, gfx.HitOptions{Role: gfx.RoleTerminal, Cursor: v.hoverCursor()})
}

// matchSpan is the part of a displayed row the search match covers.
func matchSpan(match term.SearchMatch, line, cols int) (from, to int, ok bool) {
	if line < match.Start.Line || line > match.End.Line || cols <= 0 {
		return 0, 0, false
	}
	from, to = 0, cols
	if line == match.Start.Line {
		from = max(match.Start.Column, 0)
	}
	if line == match.End.Line {
		to = min(match.End.Column, cols)
	}
	from = min(max(from, 0), cols)
	to = min(max(to, 0), cols)
	return from, to, from < to
}

// coveredOn is covered when it is on the row being prepared, else nothing.
func coveredOn(covered cellSpan, onRow bool) cellSpan {
	if onRow {
		return covered
	}
	return cellSpan{}
}
