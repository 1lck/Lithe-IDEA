package editorview

import (
	"slices"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/vivaui/viva/gfx"
)

// Soft wrapping breaks a line wider than the view into rows that fit it, so nothing scrolls
// sideways. The view lays the text out as rows: without wrapping a line is one row, so a row and
// a line are the same number. With wrapping the view keeps, for every line, how many rows it
// takes at the columns of the last paint, and from those where each line's first row is, so
// scrolling, the scrollbar and the pointer find a row's line without laying out the lines
// before it.
//
// A change of width lays out again only the lines wider than the view: how many cells a line
// takes does not depend on the width, so it is kept, and a line that fits is one row without
// reading it. Only the visible lines are broken into their rows while painting, and those rows
// are kept until the text or the width changes.
//
// The rows of the lines are not all counted at once either. Counting reads every line that may
// be wider than the view, which for a document of a million lines is many frames' worth of
// work, and it used to be done in one: on the first paint, and again on each frame of a drag of
// the window's edge. A paint now counts the lines it shows, and after them as many of the
// others as wrapSettleLines and wrapSettleBytes allow (settleRows), asking for another frame
// until none are left. Until then the lines not yet counted are taken for the rows they had, or
// for one row each, which only the scrollbar shows. A document of at most wrapWholeLines lines
// is counted whole as before, so what its rows are never depends on how often it was painted.

// wrapRow is where a row of a line starts: at byte at of the line, cells columns into it.
type wrapRow struct{ at, cells int }

// oneRow is the rows of a line that is not broken. Callers must not change it.
var oneRow = []wrapRow{{}}

// lineWrap is what the view keeps about a line for its rows.
type lineWrap struct {
	// cells is how many cells the line takes, or, while exact is false, at most how many: as
	// many as a tab takes for each of its bytes, which no character exceeds.
	cells int32
	exact bool
	// rows is how many rows the line takes at the view's columns.
	rows int32
}

// rowCacheLimit bounds how many lines' rows the view keeps between paints; past it they are all
// dropped and broken again as they are painted.
const rowCacheLimit = 512

const (
	// wrapSettleLines is how many lines out of view a paint counts the rows of.
	wrapSettleLines = 8192
	// wrapSettleBytes is how much text of lines wider than the view a paint breaks into rows
	// for the lines out of view.
	wrapSettleBytes = 256 << 10
	// wrapWholeLines is the most lines of a document that is counted whole at once.
	wrapWholeLines = 2048
)

// SetWrap turns soft wrapping on or off. The next paint lays the text out anew and keeps the
// line at the top of the view at the top.
func (v *View) SetWrap(on bool) { v.wrap = on }

// Wrap reports whether soft wrapping is on.
func (v *View) Wrap() bool { return v.wrap }

// wrapping says the last paint laid the text out with soft wrapping.
func (v *View) wrapping() bool { return v.wrapCols > 0 }

// mapped reports whether lines and rows differ: the text wraps or a fold hides lines. Without
// either a line is one row.
func (v *View) mapped() bool {
	return v.wrapCols > 0 || len(v.fold.collapsed) > 0 || len(v.fold.hidden) > 0
}

// wrapLine appends to dst the rows text breaks into to fit cols columns. A row breaks after a
// space or a tab, and before and after a wide character, such as a Chinese one; a word longer
// than a row breaks inside it. A character wider than a whole row takes a row of its own. Tabs
// keep the stops of the whole line, so a tab takes as many cells wrapped as unwrapped.
func wrapLine(dst []wrapRow, text string, cols int) []wrapRow {
	w := wrapper{rows: append(dst, wrapRow{}), cols: cols, prev: -1}
	if cols > 0 {
		w.feed(text, 0)
	}
	return w.rows
}

// wrapRange is wrapLine for the line of text from byte start to byte end. It reads the line a
// leaf at a time without copying it: a leaf never ends inside a character of valid UTF-8, so
// the line reads the same as it would whole.
func wrapRange(dst []wrapRow, text rope.Rope, start, end, cols int) []wrapRow {
	w := wrapper{rows: append(dst, wrapRow{}), cols: cols, prev: -1}
	if cols > 0 {
		at := 0
		text.Chunks(start, end, func(chunk string) bool {
			w.feed(chunk, at)
			at += len(chunk)
			return true
		})
	}
	return w.rows
}

// wrapper breaks a line into rows to fit cols columns as wrapLine does, a part of the line at a
// time.
type wrapper struct {
	rows []wrapRow
	cols int
	// start is the column the row being filled starts at, and brk the last place in it where it
	// may break; brk.at is 0 while there is none, as a row never breaks at the line's start.
	start, cells int
	brk          wrapRow
	// prev is the last character with a width, or -1 before the first.
	prev rune
}

// feed breaks the part of the line from byte base, which comes after the parts fed before it.
func (wr *wrapper) feed(part string, base int) {
	dst, cols := wr.rows, wr.cols
	start, cells, brk, prev := wr.start, wr.cells, wr.brk, wr.prev
	for i, r := range part {
		i += base
		w := runeCells(r, cells)
		if w == 0 {
			continue
		}
		if cells > start && (prev == ' ' || prev == '\t' || runeCells(prev, 0) == 2 || w == 2 && r != '\t') {
			brk = wrapRow{at: i, cells: cells}
		}
		if cells+w-start > cols && cells > start {
			row := wrapRow{at: i, cells: cells}
			if brk.at > 0 && brk.cells > start {
				row = brk
			}
			dst = append(dst, row)
			start, brk = row.cells, wrapRow{}
			// The text after the break may still leave no room for this character.
			if cells+w-start > cols && cells > start {
				dst = append(dst, wrapRow{at: i, cells: cells})
				start = cells
			}
		}
		cells += w
		prev = r
	}
	wr.rows = dst
	wr.start, wr.cells, wr.brk, wr.prev = start, cells, brk, prev
}

// rowIndex is which of rows holds byte col of their line. A column where a row starts is on
// that row, not at the end of the one before.
func rowIndex(rows []wrapRow, col int) int {
	return max(sort.Search(len(rows), func(i int) bool { return rows[i].at > col })-1, 0)
}

// rowsOf is the rows of l at the view's columns. The result is shared; callers must not change
// it.
func (v *View) rowsOf(l lineRef) []wrapRow {
	if v.fold.hides(l.line) {
		return nil
	}
	if !v.wrapping() {
		return oneRow
	}
	if !l.long && len(v.lineInlayHints(l.line)) > 0 {
		if rows := v.inlay.wraps[l.line]; len(rows) != 0 {
			return rows
		}
		return oneRow
	}
	if l.size*tabSize <= v.wrapCols {
		return oneRow
	}
	if rows, ok := v.rowCache[l.line]; ok {
		return rows
	}
	var rows []wrapRow
	if l.long {
		rows = wrapRange(nil, v.text, l.start, l.start+l.size, v.wrapCols)
	} else {
		rows = wrapLine(nil, l.text, v.wrapCols)
	}
	if v.rowCache == nil || len(v.rowCache) >= rowCacheLimit {
		v.rowCache = make(map[int][]wrapRow)
	}
	v.rowCache[l.line] = rows
	return rows
}

// setWrapCols lays the text out for cols columns, none when cols is 0, and scrolls so the line
// that was at the top of the view stays there. A line whose first row was partly scrolled out
// of the view stays as far out of it. wasLineH is the height of a row the scroll was measured in,
// which is not the view's lineH when the paint that calls this one measured a new font: the scroll
// is then converted to the new height of a row, whether the columns changed or not.
func (v *View) setWrapCols(cols int, wasLineH float32) {
	if cols == v.wrapCols {
		if wasLineH != v.lineH {
			v.scroll = v.scroll / wasLineH * v.lineH
		}
		return
	}
	lineH := max(wasLineH, 1)
	row := int(v.scroll / lineH)
	top, sub := v.rowLine(row)
	part := float32(0)
	if sub == 0 {
		// part is in the old row height, and the same share of a row in the new one.
		part = (v.scroll - float32(row)*lineH) * (v.lineH / lineH)
	}
	v.setWrapColsNoScroll(cols)
	v.scroll = v.rowTop(v.lineRow(top)) + part
}

// setWrapColsNoScroll updates wrapCols, wraps, rowStart, and inlay rows without
// modifying v.scroll; callers with active doc blocks anchor v.scroll separately.
func (v *View) setWrapColsNoScroll(cols int) {
	if cols == v.wrapCols {
		return
	}
	v.wrapCols = cols
	v.dropRowsJob()
	clear(v.rowCache)
	if !v.mapped() {
		v.wraps.reset()
	} else if v.wraps.len() == v.text.LineCount() {
		v.wraps.markStale()
		v.countSmall()
	}
	v.reflowInlayRows()
	v.markDocBlocksActiveDirty()
}

// countRows works out how many rows line, which w is about, takes at the view's columns,
// reading the line only when it may be wider than them, and without copying it.
func (v *View) countRows(line int, w *lineWrap) {
	if v.fold.hides(line) {
		w.rows = 0
		return
	}
	w.rows = 1
	if v.wrapCols == 0 || int(w.cells) <= v.wrapCols {
		return
	}
	start, end := v.text.LineStart(line), v.text.LineEnd(line)
	if !w.exact {
		w.cells, w.exact = int32(rangeCells(v.text, start, end, 0)), true
		if int(w.cells) <= v.wrapCols {
			return
		}
	}
	v.rowBuf = wrapRange(v.rowBuf[:0], v.text, start, end, v.wrapCols)
	w.rows = int32(len(v.rowBuf))
}

// ensureRows makes the rows of every line, and where each line's first row is, current.
func (v *View) ensureRows() {
	if v.wraps.len() != v.text.LineCount() {
		// Without wrapping a line takes a row, which is what the index takes a line it has not
		// looked at for: only the lines a fold hides are to be counted.
		v.dropRowsJob()
		v.wraps.init(v.text.LineCount(), v.wrapCols > 0)
		v.wrapsMade = true
		if v.wrapCols == 0 {
			for _, span := range v.fold.hidden {
				v.wraps.markStaleLines(span.first, span.last)
			}
		}
	}
	v.countSmall()
}

// countSmall counts every line's rows now when that is little work, or when what the view shows
// between the lines depends on all of them: the doc blocks are placed by the rows above them.
func (v *View) countSmall() {
	if v.wraps.pending() == 0 || (v.wraps.len() > wrapWholeLines && len(v.docs.blocks) == 0) {
		return
	}
	for {
		block, first, ok := v.wraps.nextStale()
		if !ok {
			return
		}
		v.countBlock(block, first)
	}
}

// countBlock counts the rows of the lines of block, the first of which is line first.
func (v *View) countBlock(block, first int) {
	if v.wraps.skipFolded(block, first, &v.fold) {
		return
	}
	v.wraps.count(block, func(lines []lineWrap, fresh bool) {
		if fresh {
			v.countFresh(first, lines)
			return
		}
		for i := range lines {
			v.countRows(first+i, &lines[i])
		}
	})
}

// countFresh sets what the view keeps about the lines from first on, which it has not looked at
// before.
func (v *View) countFresh(first int, lines []lineWrap) {
	c := rowCounter{text: v.text, cols: v.wrapCols, fold: &v.fold, buf: v.rowBuf}
	c.fresh(first, lines)
	v.rowBuf = c.buf
	v.settleRead += c.read
}

// rowCounter counts the rows of lines of a text at cols columns. It keeps nothing of a view, so
// that a worker can count with one while the view paints (rowsJob).
type rowCounter struct {
	text rope.Rope
	cols int
	// fold hides lines, which then take no row; nil hides none.
	fold *foldState
	buf  []wrapRow
	// read is how much text was broken into rows.
	read int
}

// fresh sets what is kept about the lines from first on. It reads them once, a leaf at a time:
// a line is taken to fit the view when its bytes and its tabs cannot take more cells than the
// view has, and measured otherwise.
func (c *rowCounter) fresh(first int, lines []lineWrap) {
	text := c.text
	at := text.LineStart(first)
	i, lineStart, tabs, split := 0, at, 0, false
	// ended takes in line i, which ends before byte end; whole is the line when no leaf ends in
	// it, which split says.
	ended := func(end int, whole string) {
		w := &lines[i]
		line, size := first+i, end-lineStart
		bound := size + (tabSize-1)*tabs
		*w = lineWrap{cells: int32(min(bound, 1<<30)), rows: 1}
		switch {
		case c.fold != nil && c.fold.hides(line):
			w.rows = 0
		case c.cols > 0 && bound > c.cols:
			cells := 0
			if split {
				cells = rangeCells(text, lineStart, end, 0)
			} else {
				cells = addCells(whole, 0)
			}
			w.cells, w.exact = int32(min(cells, 1<<30)), true
			if cells > c.cols {
				c.buf = wrapRange(c.buf[:0], text, lineStart, end, c.cols)
				w.rows = int32(len(c.buf))
				c.read += size
			}
		}
		i++
		lineStart, tabs, split = end+1, 0, false
	}
	text.Chunks(at, text.Len(), func(chunk string) bool {
		for base := 0; ; {
			j := strings.IndexByte(chunk[base:], '\n')
			if j < 0 {
				tabs += strings.Count(chunk[base:], "\t")
				split = split || lineStart < at+len(chunk)
				break
			}
			part := chunk[base : base+j]
			tabs += strings.Count(part, "\t")
			ended(at+base+j, part)
			base += j + 1
			if i == len(lines) {
				return false
			}
		}
		at += len(chunk)
		return true
	})
	if i < len(lines) {
		// The last line of the text ends with the text.
		split = true
		ended(text.Len(), "")
	}
}

// settleRows counts, before a paint, the rows of the lines the view shows, and of as many of the
// other lines as a frame has time for, asking for another frame while some are left. The line at
// the top of the view stays there whatever the lines above it turn out to take.
func (v *View) settleRows(canvas *gfx.Canvas) {
	if !v.mapped() {
		return
	}
	v.ensureRows()
	x := &v.wraps
	if x.pending() == 0 {
		if v.rowsJob != nil {
			v.dropRowsJob()
		}
		return
	}
	row := int(v.scroll / v.lineH)
	top, _ := v.baseRowLine(row)
	if v.docs.cb.Flow {
		top, _ = v.rowLine(v.contentRowAt(v.scroll))
	}
	was := x.rowsBefore(top)
	// The lines in view: block after block from the top line's, until their rows fill the view.
	need := int(v.area.Height/v.lineH) + 2
	for block, first, _ := x.blockOf(top); block < len(x.blocks); block++ {
		if x.isStale(block) {
			v.countBlock(block, first)
		}
		b := &x.blocks[block]
		first += b.n
		if b.rows > 0 && x.rowsBefore(first)-x.rowsBefore(top) >= need {
			break
		}
	}
	// The others, as far as the frame's share goes. The frame that made the index paid for
	// that already and counts none of them.
	v.settleRead = 0
	share := wrapSettleLines
	if v.wrapsMade {
		v.wrapsMade, share = false, 0
	}
	if v.settleWithJob() {
		share = 0
	}
	for lines := 0; lines < share && v.settleRead < wrapSettleBytes; {
		block, first, ok := x.nextStale()
		if !ok {
			break
		}
		v.countBlock(block, first)
		lines += wrapBlockSize
	}
	if now := x.rowsBefore(top); now != was {
		v.scroll += float32(now-was) * v.lineH
	}
	if len(v.inlay.prepared.order) > 0 {
		v.reflowInlayRows()
	}
	if x.pending() > 0 {
		canvas.RequestFrame()
	}
}

// spliceRows follows an edit that turned lines first to oldLast into lines first to newLast:
// it lays out the new lines and keeps the counts of all the others.
func (v *View) spliceRows(first, oldLast, newLast, oldCount int) {
	v.splicePreparedRows(first, oldLast, newLast, oldCount, nil, nil)
}

// splicePreparedRows accepts affected line layouts computed on a worker. Only
// row counts and bounded visible-row caches are installed on the window thread.
func (v *View) splicePreparedRows(first, oldLast, newLast, oldCount int, prepared []lineWrap, rows map[int][]wrapRow) {
	v.dropRowsJob()
	collapsed, hiddenPrefix := len(v.fold.collapsed), v.fold.hiddenPrefix
	v.shiftFolds(first, oldLast, newLast)
	foldsChanged := len(v.fold.collapsed) != collapsed || v.fold.hiddenPrefix != hiddenPrefix
	// The rows of the lines the edit left alone are still right, unless the line numbers moved
	// or a fold changed: then any line may have moved or hidden.
	if foldsChanged || newLast != oldLast {
		clear(v.rowCache)
	} else {
		for line := first; line <= newLast; line++ {
			delete(v.rowCache, line)
		}
	}
	if foldsChanged {
		// A fold the edit opened changes the rows of lines outside it: lay them all out again.
		v.wraps.reset()
	}
	for line, layout := range rows {
		if v.rowCache == nil || len(v.rowCache) >= rowCacheLimit {
			v.rowCache = make(map[int][]wrapRow)
		}
		v.rowCache[line] = layout
	}
	if !v.mapped() || v.wraps.len() != oldCount {
		v.wraps.reset()
		v.shiftDocBlocks(first, oldLast, newLast)
		return
	}
	fresh := prepared
	if fresh == nil {
		fresh = make([]lineWrap, newLast-first+1)
	}
	for i := range fresh {
		line := first + i
		if prepared != nil {
			if v.fold.hides(line) {
				fresh[i].rows = 0
			}
			continue
		}
		size := v.text.LineEnd(line) - v.text.LineStart(line)
		fresh[i] = lineWrap{cells: int32(min(size*tabSize, 1<<30))}
		if c := v.caretLine; c.ok && c.line == line && c.text.Same(v.text) {
			// The edit measured this line already, so it is not read again.
			fresh[i] = lineWrap{cells: int32(min(c.cells, 1<<30)), exact: true}
		}
		v.countRows(line, &fresh[i])
		// countRows wrapped the line into rowBuf when it wraps; keep those rows, so that the
		// paint which follows does not wrap the line again.
		if fresh[i].rows > 1 && v.wrapCols > 0 && !v.fold.hides(line) {
			v.cacheRows(line, v.rowBuf)
		}
	}
	v.wraps.replace(first, oldLast-first+1, fresh)
	v.shiftDocBlocks(first, oldLast, newLast)
}

// cacheRows keeps rows as the rows of line, under the same bound on the cache as rowsOf.
func (v *View) cacheRows(line int, rows []wrapRow) {
	if v.rowCache == nil || len(v.rowCache) >= rowCacheLimit {
		v.rowCache = make(map[int][]wrapRow)
	}
	v.rowCache[line] = slices.Clone(rows)
}

// forgetRows drops the layout, for a text that changed as a whole.
func (v *View) forgetRows() {
	v.dropFolds()
	v.ClearDocBlocks()
	clear(v.rowCache)
	v.dropRowsJob()
	v.wraps.reset()
}

// baseRowCount is how many base rows the text takes before doc block projection.
func (v *View) baseRowCount() int {
	if !v.mapped() {
		return v.text.LineCount()
	}
	v.ensureRows()
	return v.rowStartForLine(v.wraps.len())
}

// rowCount is how many rows the text takes.
func (v *View) rowCount() int {
	if len(v.docs.active) > 0 || v.docs.activeDirty {
		return v.docOverlayRowCount()
	}
	return v.baseRowCount()
}

func (v *View) rowStartForLine(line int) int {
	if len(v.inlay.rowDeltas) == 0 {
		return v.wraps.rowsBefore(line)
	}
	return v.wraps.rowsBefore(line) + v.inlayRowsBefore(line)
}

// baseLineRow is the first base row of line before doc block projection.
func (v *View) baseLineRow(line int) int {
	if !v.mapped() {
		return min(max(line, 0), v.text.LineCount()-1)
	}
	v.ensureRows()
	return v.rowStartForLine(min(max(line, 0), v.wraps.len()-1))
}

// baseLineRowEnd is the exclusive base row after line before doc block projection.
func (v *View) baseLineRowEnd(line int) int {
	if !v.mapped() {
		return min(max(line, 0), v.text.LineCount()-1) + 1
	}
	v.ensureRows()
	return v.rowStartForLine(min(max(line, 0), v.wraps.len()-1) + 1)
}

// lineRow is the first row of line.
func (v *View) lineRow(line int) int {
	if len(v.docs.active) > 0 || v.docs.activeDirty {
		return v.docOverlayLineRow(line)
	}
	if !v.mapped() {
		return line
	}
	v.ensureRows()
	return v.rowStartForLine(min(max(line, 0), v.wraps.len()-1))
}

// baseRowLine is the line a base row is on and which of the line's rows it is.
func (v *View) baseRowLine(row int) (int, int) {
	if !v.mapped() {
		line := min(max(row, 0), v.text.LineCount()-1)
		return line, 0
	}
	v.ensureRows()
	lines := v.wraps.len()
	if len(v.inlay.rowDeltas) == 0 {
		line, start, rows := v.wraps.lineAt(row)
		return line, min(max(row-start, 0), rows-1)
	}
	line := min(sort.Search(lines, func(i int) bool { return v.rowStartForLine(i+1) > row }), lines-1)
	start := v.rowStartForLine(line)
	return line, min(max(row-start, 0), v.rowStartForLine(line+1)-start-1)
}

// rowLine is the line row is on and which of the line's rows it is. A row past the last is the
// last line's.
func (v *View) rowLine(row int) (int, int) {
	if len(v.docs.active) > 0 || v.docs.activeDirty {
		dr := v.displayRowAt(row)
		if dr.kind == displayDocBlock {
			return dr.line, 0
		}
		return dr.line, dr.sub
	}
	return v.baseRowLine(row)
}

// caretPlace is the caret's line, the line's rows, and which row the caret is on.
func (v *View) caretPlace() (lineRef, []wrapRow, int) {
	l := v.ref(v.text.LineOf(v.caret))
	rows := v.rowsOf(l)
	return l, rows, rowIndex(rows, v.caret-l.start)
}

// caretRow is the row the caret is on.
func (v *View) caretRow() int {
	if r, ok := v.projectedCaret(v.caret); ok {
		return v.contentRowAt(r.Y - v.area.Y + v.scroll)
	}
	l, _, k := v.caretPlace()
	return v.lineRow(l.line) + k
}

// columnOnRow is the byte column of line nearest cells columns into its row sub. A column past
// the end of a row the line goes on from is the start of the row's last character: the end of
// such a row is where the next row starts, and the caret there shows on the next row.
func (v *View) columnOnRow(line, sub int, cells float32) int {
	l := v.ref(line)
	rows := v.rowsOf(l)
	if len(rows) == 0 {
		return 0
	}
	sub = min(max(sub, 0), len(rows)-1)
	row := rows[sub]
	end := l.size
	if sub+1 < len(rows) {
		end = rows[sub+1].at
	}
	col := v.columnFrom(l, row.at, end, row.cells, float32(row.cells)+cells)
	if sub+1 < len(rows) && col >= end && end > row.at {
		col = end - v.lastRuneSize(l, row.at, end)
	}
	return col
}
