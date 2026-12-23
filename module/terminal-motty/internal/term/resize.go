package term

// reflowAnchor is a position in the main buffer (history then screen) that has
// to follow its character through a reflow: the cursor, the saved cursor, the
// first screen row. index and col are the old position going in and the new
// one coming out.
type reflowAnchor struct {
	index, col int
	offset     int  // in the logical line, while its run is being rewrapped
	cursor     bool // a cursor keeps the blanks before it as part of its line
	moved      bool
	inRun      bool
}

// reflowMark is a combining mark at its offset in a logical line.
type reflowMark struct {
	offset int
	r      rune
}

// reflow is the scratch a main-screen reflow reuses from one resize to the next.
type reflow struct {
	lines []*line
	cells []Cell
	links []uint32
	marks []reflowMark
	run   []*line
	ends  []int // where each new row of the run ends in the logical line
}

// reflowMain rewraps the main screen and its history at the new width. The
// rows a long line was wrapped into are joined back into that line and split
// again, so narrowing the terminal moves text to the next row instead of cutting
// it off, and widening puts it back on one row. A row keeps its ID where it can;
// the cursor and the saved cursor stay on the character they were on. Nothing
// changes when every line already fits unwrapped.
func (t *Terminal) reflowMain() {
	s := &t.main
	total := t.histCount + len(s.lines)
	// The shell redraws its prompt itself after a resize, from the rows it has
	// already drawn, so the prompt and the input after it keep their layout. The
	// rows are dropped when that redraw starts writing, see clearStalePrompt:
	// what the redraw does not cover would otherwise stay beside it as a copy.
	// The rows the shell drew are kept aside, so narrowing and widening again
	// before it answers cannot cut the prompt away.
	split, prompt := t.promptSplit()
	if prompt {
		row := split - t.histCount
		t.promptDrawing = false
		if !t.promptStale || len(t.promptSaved) == 0 {
			t.capturePromptRows(row)
		} else {
			t.fitPromptRows(row)
		}
		t.promptStale = true
	}
	limit := total
	if prompt {
		limit = split
	}
	if !t.mainNeedsReflow(limit) && (!t.onAlt && t.cx < t.cols || t.onAlt && t.altMainX < t.cols) && (!s.saved.valid || s.saved.x < t.cols) {
		return
	}
	rows := len(s.lines)
	anchors := [3]reflowAnchor{{index: t.histCount}, {moved: true}, {moved: true}}
	top := &anchors[0]
	var cursor, saved *reflowAnchor
	cursor = &anchors[1]
	followY := t.cy
	if !t.onAlt {
		*cursor = reflowAnchor{index: t.histCount + t.cy, col: t.cx, cursor: true}
	} else {
		followY = clampInt(t.altMainY, 0, len(s.lines)-1)
		*cursor = reflowAnchor{
			index:  t.histCount + followY,
			col:    t.altMainX,
			cursor: true,
		}
	}
	if s.saved.valid {
		if s.saved.y < len(s.lines) {
			// A saved cursor may sit in history (negative y after a vertical shrink)
			// or on screen; clamp its buffer index into the retained main buffer so
			// it follows its row through the reflow without clamping its old column
			// before rewrapping.
			saved = &anchors[2]
			*saved = reflowAnchor{
				index:  clampInt(t.histCount+s.saved.y, 0, total-1),
				col:    s.saved.x,
				cursor: true,
			}
		} else {
			// A saved cursor below the shrunken screen has no retained row to
			// follow; keep its row past the bottom so growing back restores it
			// below existing output rather than clamping onto rows-1.
			s.saved.x = min(s.saved.x, t.cols-1)
		}
	}

	r := &t.reflow
	r.lines = r.lines[:0]
	stored := 0
	for first := 0; first < limit; {
		last := first
		for last < limit-1 && t.mainLine(last).wrapped {
			last++
		}
		l := t.mainLine(first)
		width := l.used // the cells past it are blank
		if width > t.cols {
			width = t.thaw(l).endWidth()
		}
		for _, a := range anchors {
			if a.cursor && !a.moved && a.index == first {
				width = max(width, a.col+1)
			}
		}
		if first == last && width <= t.cols {
			for i := range anchors {
				if a := &anchors[i]; !a.moved && a.index == first {
					a.index, a.col, a.moved = len(r.lines), min(a.col, t.cols-1), true
				}
			}
			l.wrapped = false
			r.lines = append(r.lines, l)
		} else {
			t.rewrap(first, last, &anchors)
		}
		first = last + 1
		// Lines this far above the screen stay in the history. Packing them right
		// away keeps a reflow from holding all of it unpacked.
		for ; stored < len(r.lines)-rows && !top.moved; stored++ {
			t.trimForHistory(r.lines[stored])
		}
	}
	prefix := len(r.lines)
	if prompt {
		// The prompt's rows keep their count and place: the cursor and the screen
		// top stay on the rows the shell's redraw expects, and the text in them
		// comes from the rows the shell drew rather than from a rewrap.
		for index := split; index < total; index++ {
			r.lines = append(r.lines, t.mainLine(index))
		}
		for i := range anchors {
			if a := &anchors[i]; !a.moved && a.index >= split {
				a.index, a.col, a.moved = prefix+(a.index-split), min(a.col, t.cols-1), true
			}
		}
	}

	// The screen keeps its top line, unless that would push the cursor off the
	// bottom or the cursor was on the bottom row, which stays where it is. Under
	// the alternate screen the cursor to follow is the main cursor captured at
	// enterAlt.
	start := top.index
	follow := cursor
	if follow != nil && follow.moved && (followY == rows-1 || follow.index-start >= rows) {
		start = follow.index - (rows - 1)
	}
	// Every anchor followed its character above; this only keeps a start that
	// no line can hold from slicing past the buffer.
	start = clampInt(start, 0, max(len(r.lines)-1, 0))
	end := min(start+rows, len(r.lines))
	if t.images != nil {
		for _, l := range r.lines[end:] {
			t.images.dropLine(l.id)
		}
	}
	for i := range s.lines {
		var l *line
		if start+i < end {
			l = t.own(r.lines[start+i])
		} else {
			l = t.allocLine()
		}
		t.fitCols(l)
		s.lines[i] = l
	}
	t.refillHistory(r.lines[:start])
	clear(r.lines)

	if !t.onAlt {
		t.cy, t.cx = clampInt(cursor.index-start, 0, rows-1), cursor.col
	} else {
		t.altMainY, t.altMainX = clampInt(cursor.index-start, 0, rows-1), cursor.col
	}
	if saved != nil {
		s.saved.y, s.saved.x = max(saved.index-start, -t.histCount), saved.col
	}
	if prompt {
		row := clampInt(prefix-start, 0, rows-1)
		t.promptLine = t.scrolled + uint64(row) + 1
	}
}

// promptSplit is the main-buffer index of the line the shell's prompt starts
// on, while the cursor is still on that prompt. A resize then reflows what came
// before it and leaves the prompt and the input after it alone: the line editor
// redraws them itself on SIGWINCH, from the rows it last drew, so reflowing them
// would move the text its redraw is based on and duplicate it. The cursor must
// not be above the prompt, and a prompt that is no longer on screen keeps the
// whole visible screen in place.
func (t *Terminal) promptSplit() (int, bool) {
	if !t.promptActive || t.onAlt {
		return 0, false
	}
	row := int(t.promptLine) - 1 - int(t.scrolled)
	if row > t.cy || row >= len(t.main.lines) {
		return 0, false
	}
	return t.histCount + max(row, 0), true
}

// clearStalePrompt drops the rows a shell prompt was drawn on before a resize.
// The shell redraws the prompt itself, and that redraw begins at the prompt's
// first cell: it returns the cursor to that row and column and writes the
// prompt again. Input typed at a prompt the shell has not redrawn yet is echoed
// at the cursor after the prompt, not there, so it must leave the prompt
// visible instead of taking the redraw's place. A prompt or input that wraps
// writes below the prompt's first row, which is likewise not the redraw.
// Text from a command is not affected: OSC 133 C ends the prompt before the
// command writes.
func (t *Terminal) clearStalePrompt() {
	if !t.promptStale {
		return
	}
	if t.onAlt {
		t.promptStale = false
		t.dropPromptRows()
		return
	}
	row := int(t.promptLine) - 1 - int(t.scrolled)
	start := t.promptStart
	if t.promptCol > start && t.cols >= 2 {
		start = min(start, t.cols-2)
	}
	if row < 0 || row >= len(t.main.lines) || t.cy != row || t.pend || t.cx > start {
		return
	}
	rows := len(t.promptSaved)
	t.promptStale = false
	last := min(row+rows-1, len(t.main.lines)-1)
	for y := row; y <= last; y++ {
		if t.images != nil {
			t.images.dropLine(t.main.lines[y].id)
		}
		t.main.lines[y] = t.recycle(t.main.lines[y])
		// The shell's redraw replaces the display copy with the prompt row it
		// stands for, which is not new output: the row keeps the time of the
		// saved row it replaces, so the gutter keeps showing when the prompt
		// appeared rather than when the resize was drawn.
		t.main.lines[y].at = t.promptSaved[y-row].at
	}
	t.dropPromptRows()
}

// capturePromptRows keeps the rows from the prompt at row as the shell drew
// them and puts display copies in their place. A resize then rebuilds those
// copies at the new width from the saved rows, so a drag that narrows and
// widens again before the shell redraws cannot cut the prompt away.
func (t *Terminal) capturePromptRows(row int) {
	if row < 0 || row >= len(t.main.lines) {
		return
	}
	saved := t.promptSaved[:0]
	for index := row; index <= t.cy && index < len(t.main.lines); index++ {
		saved = append(saved, t.main.lines[index])
	}
	t.promptSaved = saved
	t.promptCol = t.cx
	t.cx = min(t.promptCol, t.cols-1)
	for i := range saved {
		t.main.lines[row+i] = t.allocLine()
		t.paintPromptLine(t.main.lines[row+i], saved[i])
	}
}

// fitPromptRows rebuilds the display copies of the saved prompt rows at the
// terminal's width.
func (t *Terminal) fitPromptRows(row int) {
	t.cx = min(t.promptCol, t.cols-1)
	for i, saved := range t.promptSaved {
		at := row + i
		if at >= len(t.main.lines) {
			break
		}
		t.main.lines[at] = t.recycle(t.main.lines[at])
		t.paintPromptLine(t.main.lines[at], saved)
	}
}

// paintPromptLine shows the part of src that fits at the terminal's width.
func (t *Terminal) paintPromptLine(dst, src *line) {
	cols := min(t.cols, len(src.cells))
	copy(dst.cells[:cols], src.cells[:cols])
	dst.used = min(src.used, cols)
	for _, mark := range src.marks {
		if int(mark.Col) < cols {
			dst.marks = append(dst.marks, mark)
		}
	}
	if src.hyperlinks != nil {
		links := append([]uint32(nil), (*src.hyperlinks)[:min(cols, len(*src.hyperlinks))]...)
		dst.hyperlinks = &links
	}
	dst.wrapped = src.wrapped
	// The copy holds the prompt the saved row drew, so it carries the saved
	// row's time: a resize is not new output, and the gutter must not show the
	// moment of the resize as the moment the prompt appeared.
	dst.at = src.at
}

// dropPromptRows releases the saved prompt rows.
func (t *Terminal) dropPromptRows() {
	for i, l := range t.promptSaved {
		if t.images != nil {
			t.images.dropLine(l.id)
		}
		t.promptSaved[i] = nil
	}
	t.promptSaved = t.promptSaved[:0]
}

// mainNeedsReflow reports whether any line is wrapped or no longer fits.
func (t *Terminal) mainNeedsReflow(total int) bool {
	for i := 0; i < total; i++ {
		if l := t.mainLine(i); l.wrapped || l.used > t.cols && t.thaw(l).endWidth() > t.cols {
			return true
		}
	}
	return false
}

// mainLine is line i of the main buffer: the history, oldest first and without
// its cells, then the screen.
func (t *Terminal) mainLine(i int) *line {
	if i < t.histCount {
		return t.histLine(i)
	}
	return t.main.lines[i-t.histCount]
}

// rewrap joins main lines first..last, one logical line, and appends it split
// at the terminal's width to the reflow's lines, moving the anchors inside it.
func (t *Terminal) rewrap(first, last int, anchors *[3]reflowAnchor) {
	r := &t.reflow
	r.cells, r.links, r.marks, r.run = r.cells[:0], r.links[:0], r.marks[:0], r.run[:0]
	linked := false
	for index := first; index <= last; index++ {
		l := t.own(t.mainLine(index))
		r.run = append(r.run, l)
		// A row the line continues from is full to its edge; only the line's
		// last row ends in padding.
		width := l.contentWidth()
		if index == last {
			width = l.endWidth()
		}
		base := len(r.cells)
		for i := range anchors {
			if a := &anchors[i]; !a.moved && a.index == index {
				if a.cursor {
					// A cursor past the text keeps its column: the blanks up to
					// it are part of the line.
					width = max(width, min(a.col+1, len(l.cells)))
				}
				a.offset, a.inRun = base+min(a.col, max(width-1, 0)), true
			}
		}
		r.cells = append(r.cells, l.cells[:width]...)
		if l.hyperlinks != nil && !linked {
			linked = true
			r.links = append(r.links[:0], make([]uint32, base)...)
		}
		if l.hyperlinks != nil {
			r.links = append(r.links, (*l.hyperlinks)[:width]...)
		} else if linked {
			r.links = append(r.links, make([]uint32, width)...)
		}
		for _, m := range l.marks {
			if int(m.Col) < width {
				r.marks = append(r.marks, reflowMark{offset: base + int(m.Col), r: m.R})
			}
		}
	}

	// Split it again, a wide character that would straddle the edge moving to
	// the next row whole.
	r.ends = r.ends[:0]
	for at := 0; at < len(r.cells) || len(r.ends) == 0; {
		col := 0
		for at < len(r.cells) && col < t.cols {
			if r.cells[at].Attr&WideHead != 0 && t.cols >= 2 && col == t.cols-1 {
				break
			}
			step := 1
			if r.cells[at].Attr&WideHead != 0 && at+1 < len(r.cells) && r.cells[at+1].Attr&WideTail != 0 && t.cols >= 2 {
				step = 2
			}
			at += step
			col += step
		}
		r.ends = append(r.ends, at)
	}

	from := 0
	logical := r.run[0].logical
	for k, to := range r.ends {
		var l *line
		if k < len(r.run) {
			l = r.run[k]
			l.version++
		} else {
			t.nextID++
			l = &line{id: t.nextID, at: r.run[0].at}
		}
		l.logical = logical
		need := to - from
		if cap(l.cells) < need {
			l.cells = make([]Cell, need)
		} else {
			l.cells = l.cells[:need]
		}
		copy(l.cells, r.cells[from:to])
		for x := range l.cells {
			// A wide character in a one-column terminal, or half of one, cannot
			// be shown; its cell is left blank.
			c := l.cells[x]
			if c.Attr&WideHead != 0 && (x+1 >= len(l.cells) || l.cells[x+1].Attr&WideTail == 0) ||
				c.Attr&WideTail != 0 && (x == 0 || l.cells[x-1].Attr&WideHead == 0) {
				l.cells[x] = Cell{BG: c.BG}
			}
		}
		l.used = len(l.cells)
		l.hyperlinks = nil
		if linked {
			links := append([]uint32(nil), r.links[from:to]...)
			l.hyperlinks = &links
		}
		l.marks = l.marks[:0]
		for _, m := range r.marks {
			if m.offset >= from && m.offset < to && len(l.marks) < maxMarks && l.cells[m.offset-from].R != 0 {
				l.marks = append(l.marks, Mark{Col: uint16(m.offset - from), R: m.r})
			}
		}
		l.wrapped = k < len(r.ends)-1
		for i := range anchors {
			if a := &anchors[i]; a.inRun && !a.moved && (a.offset < to || k == len(r.ends)-1) {
				a.index, a.col, a.moved = len(r.lines), min(max(a.offset-from, 0), t.cols-1), true
			}
		}
		r.lines = append(r.lines, l)
		from = to
	}
	if t.images != nil {
		for _, l := range r.run[min(len(r.ends), len(r.run)):] {
			t.images.dropLine(l.id)
		}
	}
	clear(r.run)
}

// refillHistory replaces the history with lines, oldest first, each stored
// without its trailing blanks. Lines beyond the history's capacity are dropped
// from the oldest end; the line count since the start follows the change.
func (t *Terminal) refillHistory(lines []*line) {
	oldCount := t.histCount
	// A reflow rebuilds the rows, so a cached row number no longer names a row.
	t.logicalNumbers.valid = false
	rows := len(lines)
	if drop := rows - t.histMax; drop > 0 {
		if t.images != nil {
			for _, l := range lines[:drop] {
				t.images.dropLine(l.id)
			}
		}
		// A reflow can leave more rows than the history holds; the rows it
		// drops leave from the oldest end in order, like dropOldest's do.
		for _, l := range lines[:drop] {
			t.noteDropped(l)
		}
		lines = lines[drop:]
	}
	// A reflow produces rows and drops them in the same step, so the rows it
	// dropped still count as lines ever pushed: the rows after them keep the
	// numbers they showed before the resize.
	t.scrolled = t.scrolled - uint64(oldCount) + uint64(rows)
	if len(lines) > 0 && t.hist == nil {
		t.hist = make([]*line, t.histMax)
	}
	clear(t.hist)
	t.histHead, t.histCount, t.histBytes = 0, len(lines), 0
	for i, l := range lines {
		t.trimForHistory(l)
		t.hist[i] = l
		t.histBytes += lineHistoryBytes(l)
	}
	t.trimHistory()
	t.view = min(t.view, t.histCount)
}

// trimForHistory packs l without its trailing empty cells, as history stores it.
func (t *Terminal) trimForHistory(l *line) {
	if l.packed != nil {
		return
	}
	used := l.historyUsed(len(l.cells))
	cells := l.cells
	t.store(l, cells[:used])
	if cap(cells) > cap(t.spareCells) {
		t.spareCells = cells
	}
	if len(l.marks) == 0 {
		l.marks = nil
	}
	if l.hyperlinks != nil {
		if used == 0 {
			l.hyperlinks = nil
		} else {
			links := append([]uint32(nil), (*l.hyperlinks)[:used]...)
			l.hyperlinks = &links
		}
	}
}

// contentWidth is how many leading cells of l hold anything worth keeping
// through a reflow: a character, an attribute or a link. A blank that only
// carries a background color is padding.
func (l *line) contentWidth() int {
	used := len(l.cells)
	for used > 0 {
		c := l.cells[used-1]
		if c.R != 0 || c.Attr != 0 || c.tab != 0 || l.hyperlinkAt(used-1) != 0 {
			break
		}
		used--
	}
	return used
}

// endWidth is how many leading cells of l hold anything worth keeping through a
// reflow when l is the last row of its line: what contentWidth keeps, less the
// blanks after the text whatever their colors and attributes. A program that
// fills the rest of a row writes spaces to the edge (top pads its header in
// reverse video and its rows in the default colors), which is the row's
// width, not text: rewrapping it at a narrower width would only add rows of
// blanks under the text. The row is still filled to the edge where it is
// shown, as the cells that fit are kept.
func (l *line) endWidth() int {
	used := l.contentWidth()
	minUsed := 0
	if len(l.marks) > 0 {
		minUsed = int(l.marks[len(l.marks)-1].Col) + 1
	}
	for used > minUsed {
		c := l.cells[used-1]
		if c.R != 0 && c.R != ' ' || c.Attr&(WideHead|WideTail) != 0 || c.tab != 0 || l.hyperlinkAt(used-1) != 0 {
			break
		}
		used--
	}
	return used
}
