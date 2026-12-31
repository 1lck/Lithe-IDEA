package term

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Position identifies one visible terminal cell.
type Position struct {
	Row, Column int
}

// Point is one cell of the retained buffer. Line counts as LineNumber does, so
// a Point keeps naming the same text while the view scrolls and while the
// history drops its oldest lines. Selections use it to stay put under scrolling.
type Point struct {
	Line   uint64
	Column int
}

// SetWordSeparators overrides the punctuation that separates words in selections.
// An empty value keeps the default classification.
func (t *Terminal) SetWordSeparators(separators string) {
	t.wordSeparators = separators
}

// PointAt is the buffer point under a view position.
func (t *Terminal) PointAt(position Position) Point {
	return Point{Line: t.LineNumber(position.Row), Column: position.Column}
}

// SelectedText returns the cells between two inclusive visible positions.
// Soft-wrapped rows are joined; hard line endings remain newlines.
func (t *Terminal) SelectedText(anchor, focus Position) string {
	return t.SelectedRange(t.PointAt(t.clampPosition(anchor)), t.PointAt(t.clampPosition(focus)))
}

// SelectedRange returns the cells between two inclusive buffer points, which
// may lie outside the view. Points beyond the retained lines clamp to them.
// Soft-wrapped rows are joined, a space that fell on the wrap kept in place;
// hard line endings remain newlines, and blanks past the end of the text are
// dropped.
func (t *Terminal) SelectedRange(anchor, focus Point) string {
	result := selectionText{preserveTabs: true}
	t.writeSelection(&result, anchor, focus)
	return result.text.String()
}

// SelectedDisplayRange reads a selection as visible text, expanding tabs to
// their occupied cells so it can be matched against the terminal grid.
func (t *Terminal) SelectedDisplayRange(anchor, focus Point) string {
	var result selectionText
	t.writeSelection(&result, anchor, focus)
	return result.text.String()
}

// SelectionFitsOneLine reports whether the linear selection between two buffer
// points lies within one logical line and at most maxRows rows, so that reading
// it finds text a search can match: a match never crosses a hard line break, and
// a selection wider than maxRows rows is no phrase worth reading out on every
// frame of a scroll. Points beyond the retained lines clamp to them. The walk
// stops at the first hard break, so a screenful of selected rows costs the rows
// to that break and no more.
func (t *Terminal) SelectionFitsOneLine(anchor, focus Point, maxRows int) bool {
	base, count := t.lineBase(), uint64(t.bufferLineCount())
	if count == 0 || maxRows < 1 {
		return false
	}
	anchor, focus = t.clampPoint(anchor, base, count), t.clampPoint(focus, base, count)
	if pointLess(focus, anchor) {
		anchor, focus = focus, anchor
	}
	if focus.Line-anchor.Line >= uint64(maxRows) {
		return false
	}
	for line := anchor.Line; line < focus.Line; line++ {
		if !t.bufferMeta(int(line - base)).wrapped {
			return false
		}
	}
	return true
}

// CopySelection writes the plain-text prefix that fits in the host's buffer.
// Stop at the first rune that does not fit, even if a later rune is smaller.
func (t *Terminal) CopySelection(dst []byte, anchor, focus Point, block bool) int {
	if len(dst) == 0 {
		return 0
	}
	result := selectionText{block: block, preserveTabs: !block, dst: dst[:0:len(dst)]}
	t.writeSelection(&result, anchor, focus)
	return len(result.dst)
}

func (t *Terminal) writeSelection(result *selectionText, anchor, focus Point) {
	base, count := t.lineBase(), uint64(t.bufferLineCount())
	if count == 0 {
		return
	}
	anchor, focus = t.clampPoint(anchor, base, count), t.clampPoint(focus, base, count)
	if pointLess(focus, anchor) {
		anchor, focus = focus, anchor
	}
	left, right := 0, t.cols-1
	if result.block {
		left, right = min(anchor.Column, focus.Column), max(anchor.Column, focus.Column)
	}
	if result.dst == nil {
		result.text.Grow(int(min(focus.Line-anchor.Line+1, 1<<16)) * (right - left + 2))
	}

	var scratch line
	var alternate []Cell
	first, last := int(anchor.Line-base), int(focus.Line-base)
	current := t.bufferMeta(first)
	for index := first; index <= last && !result.full; index++ {
		from, to := left, right
		if !result.block && index == first {
			from = anchor.Column
		}
		if !result.block && index == last {
			to = focus.Column
		}
		if !result.block && index < last && current.wrapped {
			// wrapEnd needs both rows to distinguish a written space from the
			// gap before a wide character. Keep the first row until it is copied.
			current = t.scanCells(current, &scratch)
			row := t.rowOf(current)
			if current == &scratch {
				t.spareCells, alternate = alternate, t.spareCells
			}
			current = t.scanLine(index+1, &scratch)
			end := min(t.wrapEnd(row, t.rowOf(current)), len(row.Cells)-1)
			result.writeRange(row, from, end)
			continue
		}
		if !result.writePacked(current, from, to) {
			row := t.rowOf(t.scanCells(current, &scratch))
			if result.block && from > 0 && from < len(row.Cells) && row.Cells[from].Attr&WideTail != 0 {
				from--
			}
			// Linear selections keep trailing tab cells even when expanded to spaces.
			result.writeRange(row, from, selectedRowEnd(row, from, to, !result.block))
		}
		result.flushPartialTab()
		if index == last {
			break
		}
		result.put('\n')
		current = t.bufferMeta(index + 1)
	}
	if cap(alternate) > cap(t.spareCells) {
		t.spareCells = alternate
	}
}

// BlockRange returns the cells of the rectangle between two buffer points: the
// columns they span, on every line they span. Unlike SelectedRange, a
// soft-wrapped row is a line of its own here, the way the rectangle shows it on
// screen. Points beyond the retained lines clamp to them; a wide character is
// kept whole when the rectangle starts on its second cell. Blank cells at the
// right edge are dropped from each line, so a column copied out of a table keeps
// its alignment without trailing spaces.
func (t *Terminal) BlockRange(anchor, focus Point) string {
	result := selectionText{block: true}
	t.writeSelection(&result, anchor, focus)
	return result.text.String()
}

// lineBase is the line number of retained-buffer index 0.
func (t *Terminal) lineBase() uint64 {
	if t.onAlt {
		return t.scrolled + 1
	}
	return t.scrolled - uint64(t.histCount) + 1
}

func (t *Terminal) clampPoint(point Point, base, count uint64) Point {
	point.Line = min(max(point.Line, base), base+count-1)
	point.Column = clampInt(point.Column, 0, t.cols-1)
	return point
}

func pointLess(left, right Point) bool {
	return left.Line < right.Line || left.Line == right.Line && left.Column < right.Column
}

// WordBounds returns the inclusive run of like cells around position. Letters,
// numbers, underscores and the punctuation that appears inside paths, addresses
// and versions form words; spaces and the rest of the punctuation form their own
// runs. The range follows soft wraps within the view.
func (t *Terminal) WordBounds(position Position) (Position, Position) {
	top := t.LineNumber(0)
	start, end := t.wordRange(t.PointAt(t.clampPosition(position)), top, t.LineNumber(t.rows-1))
	return Position{Row: int(start.Line - top), Column: start.Column}, Position{Row: int(end.Line - top), Column: end.Column}
}

// WordRange is WordBounds for a point of the retained buffer, which may lie
// outside the view. Points beyond the retained lines clamp to them.
func (t *Terminal) WordRange(point Point) (Point, Point) {
	base, count := t.lineBase(), uint64(t.bufferLineCount())
	if count == 0 {
		return point, point
	}
	return t.wordRange(t.clampPoint(point, base, count), base, base+count-1)
}

// LineRange is the whole logical line holding point: every row the terminal
// soft-wrapped it into, from the first cell of the first to the last cell of the
// last. Points beyond the retained lines clamp to them.
func (t *Terminal) LineRange(point Point) (Point, Point) {
	base, count := t.lineBase(), uint64(t.bufferLineCount())
	if count == 0 {
		return point, point
	}
	point = t.clampPoint(point, base, count)
	index := int(point.Line - base)
	first, last := t.linkGroupStart(index), t.linkGroupEnd(index)-1
	return Point{Line: base + uint64(first)}, Point{Line: base + uint64(last), Column: t.cols - 1}
}

// wordRange extends a row's word onto the adjoining rows while the same
// kind of cells continues across a soft wrap, within first..last.
func (t *Terminal) wordRange(point Point, first, last uint64) (Point, Point) {
	base := t.lineBase()
	rowAt := func(line uint64) Row { return t.rowOf(t.bufferLine(int(line - base))) }
	row := rowAt(point.Line)
	left, right, kind := t.wordColumns(row, point.Column)
	start, end := Point{Line: point.Line, Column: left}, Point{Line: point.Line, Column: right}
	firstRow, lastRow := row, row
	for start.Column == 0 && start.Line > first {
		previous := rowAt(start.Line - 1)
		if !previous.Wrapped {
			break
		}
		left, _, previousKind := t.wordColumns(previous, t.wrapEnd(previous, firstRow))
		if previousKind != kind {
			break
		}
		start = Point{Line: start.Line - 1, Column: left}
		firstRow = previous
	}
	for end.Line < last && lastRow.Wrapped && end.Column >= t.cols-2 {
		next := rowAt(end.Line + 1)
		if end.Column < t.wrapEnd(lastRow, next) {
			break
		}
		_, right, nextKind := t.wordColumns(next, 0)
		if nextKind != kind {
			break
		}
		end = Point{Line: end.Line + 1, Column: right}
		lastRow = next
	}
	return start, end
}

// WrapWidth counts the cells before a soft break, excluding the spare cell
// left when a double-width character only fits on the following row.
func (t *Terminal) WrapWidth(before, after Row) int {
	return t.wrapEnd(before, after) + 1
}

// wrapEnd is the last column of a soft-wrapped row that holds text: the row is
// read on with after, the row below it. A wide character that did not fit left
// the last cell unwritten, and that one cell is not text, so it goes. Other
// blanks at the wrap are spaces the program wrote and stay.
func (t *Terminal) wrapEnd(before, after Row) int {
	end := t.cols - 1
	if end > 0 && len(after.Cells) > 0 && after.Cells[0].Attr&WideHead != 0 &&
		(end >= len(before.Cells) || before.Cells[end].R == 0 && before.Cells[end].Attr&WideTail == 0) {
		return end - 1
	}
	return end
}

// wordColumns is the inclusive column range and kind of the run around column.
func (t *Terminal) wordColumns(row Row, column int) (int, int, cellKind) {
	if column < len(row.Cells) && row.Cells[column].Attr&WideTail != 0 && column > 0 {
		column--
	}
	kind := t.selectedCellKind(row.Cells, column)
	start := column
	for start > 0 {
		previous := start - 1
		if previous < len(row.Cells) && row.Cells[previous].Attr&WideTail != 0 && previous > 0 {
			previous--
		}
		if t.selectedCellKind(row.Cells, previous) != kind {
			break
		}
		start = previous
	}
	end := column
	for {
		next := end + selectedCellWidth(row.Cells, end)
		if next >= t.cols || t.selectedCellKind(row.Cells, next) != kind {
			break
		}
		end = next
	}
	end += selectedCellWidth(row.Cells, end) - 1
	return start, min(end, t.cols-1), kind
}

func (t *Terminal) clampPosition(position Position) Position {
	position.Row = clampInt(position.Row, 0, t.rows-1)
	position.Column = clampInt(position.Column, 0, t.cols-1)
	return position
}

func positionLess(left, right Position) bool {
	return left.Row < right.Row || left.Row == right.Row && left.Column < right.Column
}

type selectionText struct {
	text         strings.Builder
	dst          []byte // non-nil for a bounded host copy instead of a string
	full         bool
	block        bool
	preserveTabs bool
	tabWidth     int
	tabCells     int
}

// writePacked copies a range when byte offsets and cell columns coincide.
// Let the regular writer handle tabs split by reflow and control filtering.
func (result *selectionText) writePacked(row *line, from, to int) bool {
	text := row.packedText(to + 1)
	if text == nil || result.tabCells != 0 {
		return false
	}
	text = text[min(from, len(text)):]
	if result.dst == nil {
		result.text.Write(text)
		return true
	}
	text = text[:min(len(text), cap(result.dst)-len(result.dst))]
	for _, b := range text {
		if b < ' ' || b == 0x7f {
			return false
		}
	}
	result.dst = append(result.dst, text...)
	result.full = len(result.dst) == cap(result.dst)
	return true
}

func (result *selectionText) put(r rune) {
	if result.dst == nil {
		if uint32(r) < utf8.RuneSelf {
			result.text.WriteByte(byte(r))
		} else {
			result.text.WriteRune(r)
		}
		return
	}
	if result.full {
		return
	}
	// Only TAB, CR and LF controls are allowed in host clipboard text.
	if unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' {
		return
	}
	if !utf8.ValidRune(r) {
		r = utf8.RuneError
	}
	if utf8.RuneLen(r) > cap(result.dst)-len(result.dst) {
		result.full = true
		return
	}
	result.dst = utf8.AppendRune(result.dst, r)
	result.full = len(result.dst) == cap(result.dst)
}

// A complete tab may span two rows after reflow. Hold its blanks until the
// last cell arrives; a cut selection or an overwrite copies just the spaces.
func (result *selectionText) writeTabCell(tag int16) {
	if tag > 0 || result.tabWidth == 0 || int(tag) != -result.tabCells {
		result.flushPartialTab()
		if tag < 0 {
			result.put(' ')
			return
		}
		result.tabWidth = int(tag)
	}
	result.tabCells++
	if result.tabCells == result.tabWidth {
		result.put('\t')
		result.tabCells, result.tabWidth = 0, 0
	}
}

func (result *selectionText) flushPartialTab() {
	for ; result.tabCells > 0; result.tabCells-- {
		result.put(' ')
	}
	result.tabWidth = 0
}

func (result *selectionText) writeRange(row Row, from, to int) {
	mark := 0
	for column := from; column <= to && !result.full; column++ {
		cell := row.Cells[column]
		for mark < len(row.Marks) && int(row.Marks[mark].Col) < column {
			mark++
		}
		if result.preserveTabs && cell.tab != 0 {
			result.writeTabCell(cell.tab)
			continue
		}
		if result.tabCells != 0 {
			result.flushPartialTab()
		}
		if cell.Attr&WideTail != 0 {
			continue
		}
		character := cell.R
		if character == 0 {
			character = ' '
		}
		result.put(character)
		for mark < len(row.Marks) && int(row.Marks[mark].Col) == column {
			result.put(row.Marks[mark].R)
			mark++
		}
	}
}

func selectedRowEnd(row Row, from, to int, preserveTabs bool) int {
	to = min(to, len(row.Cells)-1)
	for to >= from {
		cell := row.Cells[to]
		if preserveTabs && cell.tab != 0 {
			return to
		}
		if cell.Attr&WideTail != 0 {
			if to > from && selectedCellContent(row, to-1) {
				return to
			}
			to--
			continue
		}
		if selectedCellContent(row, to) {
			return to
		}
		to--
	}
	return from - 1
}

func selectedCellContent(row Row, column int) bool {
	if column >= 0 && column < len(row.Cells) {
		character := row.Cells[column].R
		if character != 0 && character != ' ' {
			return true
		}
	}
	for _, mark := range row.Marks {
		if int(mark.Col) == column {
			return true
		}
		if int(mark.Col) > column {
			break
		}
	}
	return false
}

type cellKind uint8

const (
	cellBlank cellKind = iota
	cellWord
	cellPunctuation
)

// defaultWordCharacters are the punctuation marks that are part of a word
// without any setting, so a double click takes a path, an address or a version
// whole instead of one fragment of it. This is the set kitty has long used for
// word selection (select_by_word_characters); whitespace and the rest of the
// punctuation still end a word.
const defaultWordCharacters = `:./\_~-@`

func (t *Terminal) selectedCellKind(cells []Cell, column int) cellKind {
	if column < 0 || column >= len(cells) || cells[column].R == 0 || unicode.IsSpace(cells[column].R) {
		return cellBlank
	}
	if t.wordSeparators != "" {
		if strings.ContainsRune(t.wordSeparators, cells[column].R) {
			return cellPunctuation
		}
		return cellWord
	}
	character := cells[column].R
	if character == '_' || unicode.IsLetter(character) || unicode.IsNumber(character) ||
		strings.ContainsRune(defaultWordCharacters, character) {
		return cellWord
	}
	return cellPunctuation
}

func selectedCellWidth(cells []Cell, column int) int {
	if column >= 0 && column < len(cells) && cells[column].Attr&WideHead != 0 {
		return 2
	}
	return 1
}

// TokenAt returns the run of non-blank text around a visible cell, without the
// brackets, quotes and sentence punctuation that usually wrap it: what a person
// would call "that address" or "that path" when pointing at it. It is empty on a
// blank cell. The run follows soft wraps, so a wrapped path is taken whole, and
// it reaches into the scrollback where the first rows of that line went.
func (t *Terminal) TokenAt(position Position) string {
	point := t.PointAt(t.clampPosition(position))
	if t.tokenBlank(point) {
		return ""
	}
	first, last := t.tokenRange(point)
	text := t.SelectedRange(first, last)
	text = strings.TrimLeft(text, "([{<\"'`")
	return strings.TrimRight(text, ")]}>\"'`,;:!?.")
}

// maxTokenRun bounds how many cells TokenAt walks either way, so a single
// logical line that fills the retained buffer is not read whole for one menu.
const maxTokenRun = 512

// tokenRange is the run of non-blank cells around point in the retained buffer,
// crossing the soft wraps that hold it together.
func (t *Terminal) tokenRange(point Point) (Point, Point) {
	base, count := t.lineBase(), uint64(t.bufferLineCount())
	if count == 0 {
		return point, point
	}
	point = t.clampPoint(point, base, count)
	first, last := point, point
	for steps := 0; steps < maxTokenRun; steps++ {
		previous := Point{Line: first.Line, Column: first.Column - 1}
		if previous.Column < 0 {
			// Only a soft wrap joins the rows: the row above must continue into
			// this one, and its last written cell is the text just before the
			// wrap. The padding a wide character that did not fit left behind
			// is not text, so it is skipped.
			if first.Line == base || !t.tokenRow(first.Line-1).Wrapped {
				break
			}
			previous = Point{Line: first.Line - 1, Column: t.tokenRowEnd(first.Line - 1)}
			if previous.Column < 0 {
				break
			}
		}
		if t.tokenBlank(previous) {
			break
		}
		first = previous
	}
	for steps := 0; steps < maxTokenRun; steps++ {
		next := Point{Line: last.Line, Column: last.Column + 1}
		if next.Column < t.cols && !t.tokenBlank(next) {
			last = next
			continue
		}
		// A soft wrap joins the text: the row below starts where this one
		// ended, past any blank a wide character left unwritten at the edge.
		// A written space at the edge ends the token here.
		if last.Line+1 >= base+count || !t.tokenWrapsOn(last) {
			break
		}
		next = Point{Line: last.Line + 1}
		if t.tokenBlank(next) {
			break
		}
		last = next
	}
	return first, last
}

// tokenRow is the retained-buffer row of a line number.
func (t *Terminal) tokenRow(line uint64) Row {
	return t.rowOf(t.bufferLine(int(line - t.lineBase())))
}

// tokenBlank reports whether a cell separates tokens: one that was never
// written, or one that holds a space. A wide character's tail belongs to the
// character that starts on the cell before it.
func (t *Terminal) tokenBlank(point Point) bool {
	row := t.tokenRow(point.Line)
	if point.Column < 0 || point.Column >= len(row.Cells) {
		return true
	}
	cell := row.Cells[point.Column]
	return cell.Attr&WideTail == 0 && (cell.R == 0 || unicode.IsSpace(cell.R))
}

// tokenRowEnd is the last column of the retained line at line that holds a
// written cell, or -1 when it holds none.
func (t *Terminal) tokenRowEnd(line uint64) int {
	cells := t.tokenRow(line).Cells
	for column := min(len(cells), t.cols) - 1; column >= 0; column-- {
		if cell := cells[column]; cell.R != 0 || cell.Attr&WideTail != 0 {
			return column
		}
	}
	return -1
}

// tokenWrapsOn reports whether a run ending at end goes on with the row below:
// its row soft-wrapped, and no written cell comes after the run. A blank at the
// row's edge that a wide character left unwritten does not end the text; a
// written space does.
func (t *Terminal) tokenWrapsOn(end Point) bool {
	row := t.tokenRow(end.Line)
	if !row.Wrapped {
		return false
	}
	for column := end.Column + 1; column < min(len(row.Cells), t.cols); column++ {
		if cell := row.Cells[column]; cell.R != 0 || cell.Attr&WideTail != 0 {
			return false
		}
	}
	return true
}

// maxUnderlinedRun bounds how many cells UnderlinedTextAt walks either way.
const maxUnderlinedRun = 1024

// UnderlinedTextAt returns the run of underlined text in one colour around a
// visible cell: how a program marks a link it could not make a real one, as a
// coding agent that thinks the terminal has no hyperlinks still underlines the
// file name it would have linked. Unlike TokenAt the run may hold spaces, and it
// follows soft wraps onto the rows before and after. It is empty when the cell
// is not underlined.
func (t *Terminal) UnderlinedTextAt(position Position) string {
	position = t.clampPosition(position)
	rows := make(map[int][]Cell, 3)
	cells := func(row int) []Cell {
		found, ok := rows[row]
		if !ok {
			found = t.Row(row).Cells
			rows[row] = found
		}
		return found
	}
	start := cells(position.Row)
	if position.Column >= len(start) {
		return ""
	}
	mark := start[position.Column]
	if mark.Attr&WideTail != 0 && position.Column > 0 {
		mark = start[position.Column-1]
	}
	if mark.Attr&Underline == 0 || mark.R == 0 {
		return ""
	}
	// A wide character's tail holds no character of its own and goes with it.
	same := func(at Position) bool {
		row := cells(at.Row)
		if at.Column < 0 || at.Column >= len(row) {
			return false
		}
		cell := row[at.Column]
		return cell.Attr&WideTail != 0 || cell.R != 0 && cell.Attr&Underline != 0 && cell.FG == mark.FG
	}
	// A row that wraps early, before a wide character that did not fit, ends
	// in blank cells; the run goes on after its last character.
	lastCell := func(row int) int {
		line := cells(row)
		for column := min(len(line), t.cols) - 1; column >= 0; column-- {
			if line[column].R != 0 || line[column].Attr&WideTail != 0 {
				return column
			}
		}
		return -1
	}
	wraps := func(row int) bool { return t.Row(row).Wrapped }
	first, last := position, position
	for steps := 0; steps < maxUnderlinedRun; steps++ {
		previous := Position{Row: first.Row, Column: first.Column - 1}
		if previous.Column < 0 {
			if previous.Row == 0 || !wraps(previous.Row-1) {
				break
			}
			previous = Position{Row: previous.Row - 1, Column: lastCell(previous.Row - 1)}
		}
		if !same(previous) {
			break
		}
		first = previous
	}
	for steps := 0; steps < maxUnderlinedRun; steps++ {
		next := Position{Row: last.Row, Column: last.Column + 1}
		if next.Column >= t.cols || next.Column > lastCell(last.Row) && wraps(last.Row) {
			if next.Row+1 >= t.rows || !wraps(last.Row) {
				break
			}
			next = Position{Row: next.Row + 1, Column: 0}
		}
		if !same(next) {
			break
		}
		last = next
	}
	// The text is read from the cells rather than as a selection would copy it,
	// which drops the blanks at the end of a wrapped row: a space where the row
	// wrapped is still part of a name.
	var text strings.Builder
	for row := first.Row; row <= last.Row; row++ {
		from, to := 0, lastCell(row)
		if row == first.Row {
			from = first.Column
		}
		if row == last.Row {
			to = last.Column
		}
		marks := t.Row(row).Marks
		for column, line := from, cells(row); column <= to && column < len(line); column++ {
			if cell := line[column]; cell.Attr&WideTail == 0 && cell.R != 0 {
				text.WriteRune(cell.R)
			}
			for _, mark := range marks {
				if int(mark.Col) == column {
					text.WriteRune(mark.R)
				}
			}
		}
	}
	return strings.TrimSpace(text.String())
}
