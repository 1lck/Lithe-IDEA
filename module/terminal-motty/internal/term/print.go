package term

// printASCII writes a run of printable ASCII (0x20-0x7E) at the cursor. It is
// the hot path for ordinary output and does the same as print without the
// per-character width and charset work.
func (t *Terminal) printASCII(run []byte) {
	if !t.pend && len(run) > 0 {
		t.notePromptWrite()
	}
	t.clearStalePrompt()
	l := t.scr.lines[t.cy]
	t.stamp(l)
	if t.fillASCII(l, run) {
		return
	}
	for _, b := range run {
		wrapped := false
		if t.pend {
			t.wrap()
			l = t.scr.lines[t.cy]
			t.stamp(l)
			wrapped = true
		}
		if !wrapped && t.cx == 0 {
			t.startHardLine()
		}
		x := t.cx
		if t.modes.Insert {
			t.insertCells(l, x, 1)
		}
		c := &l.span(x, 1)[0]
		if c.Attr&(WideHead|WideTail) != 0 {
			t.clearWideHalf(l, x)
		}
		if len(l.marks) != 0 {
			l.dropMarks(x, x+1)
		}
		if t.images != nil && t.images.bound > 0 {
			t.clearCellImages(t.cy, x, x+1)
		}
		cell := t.pen.cell()
		cell.R = rune(b)
		*c = cell
		l.setHyperlink(x, t.pen.hyperlink)
		l.version++
		if x+1 >= t.cols {
			t.pend = t.modes.Autowrap
		} else {
			t.cx = x + 1
		}
	}
	t.lastRune = rune(run[len(run)-1])
}

// fillASCII writes a whole run of printable ASCII in one pass when nothing in
// its way needs per-cell handling: no pending wrap, insert mode, marks or
// hyperlink. It returns false when the caller must take the general path.
func (t *Terminal) fillASCII(l *line, run []byte) bool {
	if len(run) == 0 || !t.canWrite(l) {
		return false
	}
	end := t.cx + len(run)
	if end > t.cols {
		return false
	}
	if t.cx == 0 {
		t.startHardLine()
	}
	cell := t.pen.cell()
	cells := l.span(t.cx, len(run))
	for index, value := range run {
		cell.R = rune(value)
		cells[index] = cell
	}
	t.repairWide(l, t.cx-1)
	t.repairWide(l, end)
	t.advance(l, end, rune(run[len(run)-1]))
	return true
}

// printRunes writes a run of decoded text at the cursor. The caller has checked
// the character set: the graphics set maps per character, in print. A stretch of
// one width class is written in one pass; anything else goes to print, which
// handles width, wrapping, marks and the character set.
func (t *Terminal) printRunes(runes []rune) {
	t.clearStalePrompt()
	for len(runes) > 0 {
		n := t.fillRun(runes)
		if n == 0 {
			t.print(runes[0])
			n = 1
		}
		runes = runes[n:]
	}
}

// fillRun writes the leading characters of runes that are as wide as the first
// one and returns how many it wrote, or zero when the row needs print: a
// pending wrap, insert mode, combining marks, a hyperlink, a zero-width
// character, or no room for another one.
func (t *Terminal) fillRun(runes []rune) int {
	width := Width(runes[0])
	if width != 1 && width != 2 {
		return 0
	}
	l := t.scr.lines[t.cy]
	if !t.canWrite(l) {
		return 0
	}
	n := 0
	if width == 2 {
		for n < len(runes) && t.cx+2*(n+1) <= t.cols {
			r := runes[n]
			if isWideCJK(r) || Width(r) == 2 {
				n++
				continue
			}
			break
		}
	} else {
		for n < len(runes) && t.cx+n+1 <= t.cols {
			r := runes[n]
			if r < 0x300 || Width(r) == 1 {
				n++
				continue
			}
			break
		}
	}
	if n == 0 {
		return 0
	}
	if t.cx == 0 {
		t.startHardLine()
	}
	to := t.cx + width*n
	if width == 2 {
		head, tail := t.pen.cell(), t.pen.cell()
		head.Attr |= WideHead
		tail.Attr |= WideTail
		cells := l.span(t.cx, 2*n)
		for i := 0; i < n; i++ {
			head.R = runes[i]
			cells[2*i] = head
			cells[2*i+1] = tail
		}
	} else {
		cell := t.pen.cell()
		cells := l.span(t.cx, n)
		for i := 0; i < n; i++ {
			cell.R = runes[i]
			cells[i] = cell
		}
	}
	t.repairWide(l, t.cx-1)
	t.repairWide(l, to)
	t.notePromptWrite()
	t.stamp(l)
	t.advance(l, to, runes[n-1])
	return n
}

// canWrite reports whether a whole run of cells can be written in one pass, or
// whether the cursor, the line's marks and links, or insert mode need per-cell
// handling.
func (t *Terminal) canWrite(l *line) bool {
	return !t.pend && !t.modes.Insert && t.pen.hyperlink == 0 && len(l.marks) == 0 && l.hyperlinks == nil
}

// advance moves the cursor to column to after a run written from the cursor,
// and records the line's version and the last character for REP.
func (t *Terminal) advance(l *line, to int, last rune) {
	l.version++
	if t.images != nil && t.images.bound > 0 {
		t.clearCellImages(t.cy, t.cx, to)
	}
	if to >= t.cols {
		t.cx = t.cols - 1
		t.pend = t.modes.Autowrap
	} else {
		t.cx = to
	}
	t.lastRune = last
}

// print writes one character at the cursor, handling width, wrapping,
// combining marks and the active character set.
func (t *Terminal) print(r rune) {
	t.clearStalePrompt()
	if t.charsets[t.gl] == charsetGraphics {
		r = graphicsRune(r)
	}
	w := Width(r)
	if w == 0 {
		t.combine(r)
		return
	}
	if w == 2 && t.cols < 2 {
		w = 1
	}
	wrapped := false
	if t.pend {
		t.wrap()
		wrapped = true
	}
	l := t.scr.lines[t.cy]
	if w == 2 && t.cx == t.cols-1 {
		if !t.modes.Autowrap {
			return
		}
		// No room for both halves: leave the last cell empty and wrap.
		t.eraseRange(l, t.cx, t.cx+1)
		t.wrap()
		l = t.scr.lines[t.cy]
		wrapped = true
	}
	if t.cx == 0 && !wrapped {
		t.startHardLine()
	}
	t.notePromptWrite()
	t.stamp(l)
	x := t.cx
	if t.modes.Insert {
		t.insertCells(l, x, w)
	}
	cells := l.span(x, w)
	for i := range cells {
		if cells[i].Attr&(WideHead|WideTail) != 0 {
			t.clearWideHalf(l, x+i)
		}
	}
	l.dropMarks(x, x+w)
	cells[0] = t.pen.cell()
	cells[0].R = r
	if w == 2 {
		cells[0].Attr |= WideHead
		cells[1] = t.pen.cell()
		cells[1].Attr |= WideTail
	}
	l.setHyperlinkRange(x, x+w, t.pen.hyperlink)
	l.version++
	if t.images != nil && t.images.bound > 0 {
		t.clearCellImages(t.cy, x, x+w)
	}
	if x+w >= t.cols {
		t.cx = t.cols - 1
		t.pend = t.modes.Autowrap
	} else {
		t.cx = x + w
	}
	t.lastRune = r
}

// wrap moves to the start of the next line, marking the line it leaves as
// continued. The new row continues the same logical line even when index scrolls
// the old row into the history and recycles the row it moves to.
func (t *Terminal) wrap() {
	l := t.scr.lines[t.cy]
	l.wrapped = true
	logical := l.logical
	t.cx, t.pend = 0, false
	t.index()
	t.scr.lines[t.cy].logical = logical
}

// startHardLine makes the row the cursor writes from column zero begin a line of
// its own, when it was a soft wrap from the row above. A program that returns
// the cursor to column zero writes a line from its start; a resize can leave it
// on the row a wrap was split into, and keeping that row a continuation of the
// text above would splice the two together on the next reflow. scp and wget
// redraw a progress meter that way, and joining the rows repeats and shifts the
// output they already replaced (#2393). The row below no longer continues the
// old line either: whatever it holds was written for the line being replaced.
// Rows a wrap itself produced are never reached here, so ordinary long output
// keeps its one logical line.
func (t *Terminal) startHardLine() {
	if t.cx != 0 || t.cy <= 0 || t.cy >= len(t.scr.lines) {
		return
	}
	// The shell owns the rows of its prompt and of the line being edited: its
	// line editor redraws them from the rows it last drew, which a resize may
	// have wrapped, and the redraw continues the text above rather than
	// replacing it.
	if t.promptActive && !t.onAlt {
		if row := t.promptRow(); row >= 0 && row <= t.cy {
			return
		}
	}
	prev := t.scr.lines[t.cy-1]
	if !prev.wrapped {
		return
	}
	l := t.scr.lines[t.cy]
	prev.wrapped = false
	prev.version++
	if l.wrapped {
		l.wrapped = false
		l.version++
	}
	t.nextLogical++
	l.logical = t.nextLogical
	t.logicalNumbers.valid = false
}

// promptRow is the screen row the shell's current prompt starts on, or -1 when
// the prompt is not on screen.
func (t *Terminal) promptRow() int {
	row := int(t.promptLine) - 1 - int(t.scrolled)
	if row < 0 || row >= len(t.scr.lines) {
		return -1
	}
	return row
}

// clearWideHalf blanks the other half of the double-width character that has a
// half at x, which is about to be overwritten.
func (t *Terminal) clearWideHalf(l *line, x int) {
	switch c := l.cells[x]; {
	case c.Attr&WideTail != 0 && x > 0:
		l.orphan(x - 1)
	case c.Attr&WideHead != 0 && x+1 < len(l.cells):
		l.orphan(x + 1)
	}
}

// combine attaches a zero-width character to the character before the cursor.
func (t *Terminal) combine(r rune) {
	x := t.cx
	if !t.pend {
		x--
	}
	if x < 0 {
		return
	}
	l := t.scr.lines[t.cy]
	if l.cells[x].Attr&WideTail != 0 && x > 0 {
		x--
	}
	if l.cells[x].R == 0 || len(l.marks) >= maxMarks {
		return
	}
	// Keep marks ordered by column, in arrival order within a column.
	at := len(l.marks)
	for at > 0 && int(l.marks[at-1].Col) > x {
		at--
	}
	l.marks = append(l.marks, Mark{})
	copy(l.marks[at+1:], l.marks[at:])
	l.marks[at] = Mark{Col: uint16(x), R: r}
	l.version++
}

// graphicsRune maps the DEC special graphics set onto Unicode.
func graphicsRune(r rune) rune {
	if r < 0x5F || r > 0x7E {
		return r
	}
	return decGraphics[r-0x5F]
}

// decGraphics covers 0x5F-0x7E of the DEC special character and line drawing
// set.
var decGraphics = [...]rune{
	0x00A0, '◆', '▒', '␉', '␌', '␍', '␊', '°', '±', '␤', '␋', '┘', '┐', '┌', '└', '┼',
	'⎺', '⎻', '─', '⎼', '⎽', '├', '┤', '┴', '┬', '│', '≤', '≥', 'π', '≠', '£', '·',
}
