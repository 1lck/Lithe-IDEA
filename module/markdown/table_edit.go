package main

import (
	"runtime"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

// Match the parsed grid against the original bytes, keeping the alignment
// row, padding and line endings outside the editable cell ranges.
// Keep inlineProjection as a named field rather than embedding it so paragraph-only
// optional interfaces (DocCompositionProjection, DocVisualStepper,
// DocSelectionBalancer) are not accidentally promoted onto table blocks.
type tableProjection struct {
	inline  inlineProjection
	columns int
	quote   int
	cells   []locatorSpan
	align   []markdown.Align
}

// skipQuotePrefix advances past up to quote leading blockquote markers ('>'
// with optional surrounding spaces) on a single table line.
func skipQuotePrefix(line string, quote int) int {
	if quote <= 0 {
		return 0
	}
	i := 0
	for q := 0; q < quote; q++ {
		j := i
		for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
		if j >= len(line) || line[j] != '>' {
			break
		}
		j++
		if j < len(line) && line[j] == ' ' {
			j++
		}
		i = j
	}
	return i
}

// tableQuotePrefix extracts the leading blockquote marker prefix (e.g. "> ")
// from the first line of a raw table block.
func tableQuotePrefix(raw string) string {
	first := raw
	if nl := strings.IndexByte(first, '\n'); nl >= 0 {
		first = first[:nl]
	}
	first = strings.TrimSuffix(first, "\r")
	i := 0
	for {
		j := i
		for j < len(first) && (first[j] == ' ' || first[j] == '\t') {
			j++
		}
		if j >= len(first) || first[j] != '>' {
			break
		}
		j++
		if j < len(first) && first[j] == ' ' {
			j++
		}
		i = j
	}
	return first[:i]
}

func tableRanges(src string, cols int) []locatorSpan {
	return tableRangesQuoted(src, cols, 0)
}

func tableRangesQuoted(src string, cols, quote int) []locatorSpan {
	if cols <= 0 || len(src) > maxLiveBlockBytes {
		return nil
	}
	var cells []locatorSpan
	base, row := 0, 0
	for raw := range strings.SplitSeq(src, "\n") {
		if row != 1 {
			line := strings.TrimSuffix(raw, "\r")
			start := skipQuotePrefix(line, quote)
			start += len(line[start:]) - len(strings.TrimLeft(line[start:], " \t"))
			hasLeadPipe := start < len(line) && line[start] == '|'
			if hasLeadPipe {
				start++
			}
			first := len(cells)
			for i := start; i <= len(line); i++ {
				if i < len(line) && line[i] == '\\' {
					i++
					continue
				}
				if i < len(line) && line[i] != '|' {
					continue
				}
				part := line[start:i]
				value := strings.TrimSpace(part)
				if value == "" && i == len(line) && (hasLeadPipe || len(cells)-first == cols) {
					break
				}
				left := strings.Index(part, value)
				if value == "" {
					left = min(1, len(part))
					if left > 0 && part[0] != ' ' && part[0] != '\t' {
						left = 0
					}
				}
				at := base + start + left
				cells = append(cells, locatorSpan{at, at + len(value)})
				if len(cells) > maxInlineRuns {
					return nil
				}
				start = i + 1
			}
			if len(cells)-first != cols {
				return nil
			}
		}
		base += len(raw) + 1
		row++
	}
	return cells
}

func newTableProjection(doc *markdown.Document, src string, refDefs string) *tableProjection {
	if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != markdown.Table || doc.Source() != src {
		return nil
	}
	b := doc.Blocks[0]
	parsed := doc.Cells(&b)
	ranges := tableRangesQuoted(src, b.Columns, b.Quote)
	if len(ranges) == 0 || len(ranges) != len(parsed) {
		return nil
	}
	t := &tableProjection{
		inline: inlineProjection{
			source:        src,
			block:         b,
			quoteGroup:    -1,
			leadPrefixGrp: -1,
			active:        -2,
			compCaret:     -1,
			runs:          make([]inlineRun, 0, len(parsed)*2),
		},
		columns: b.Columns, quote: b.Quote, cells: ranges, align: make([]markdown.Align, b.Columns),
	}
	for i, cell := range parsed {
		if i < b.Columns {
			t.align[i] = cell.Align
		}
		span := ranges[i]
		if !t.inline.appendInlineCell(span.start, span.end, refDefs) {
			return nil
		}
		if len(t.inline.runs) > maxInlineRuns {
			return nil
		}
	}
	if !t.inline.applyInlineHighlights() {
		return nil
	}
	if len(t.inline.runs) > maxInlineRuns {
		return nil
	}
	t.SetCaret(doc, -1)
	return t
}

func (t *tableProjection) bytes() int {
	return t.inline.bytes() + int(unsafe.Sizeof(*t)-unsafe.Sizeof(t.inline)) +
		cap(t.cells)*int(unsafe.Sizeof(locatorSpan{})) + cap(t.align)*int(unsafe.Sizeof(markdown.Align(0))) +
		len(t.cells)*int(unsafe.Sizeof(locatorPart{}))
}

func (t *tableProjection) SetCaret(doc *markdown.Document, caret int) bool {
	if !t.inline.updateActive(caret) {
		return false
	}
	t.rebuildTableDoc(doc)
	return true
}

func (t *tableProjection) SetComposition(doc *markdown.Document, caret int, text string) bool {
	if text == "" {
		caret = -1
	}
	if caret == t.inline.compCaret && text == t.inline.compText {
		return false
	}
	t.inline.compCaret = caret
	t.inline.compText = text
	if caret >= 0 {
		t.inline.updateActive(caret)
	}
	t.rebuildTableDoc(doc)
	return true
}

func (t *tableProjection) CompositionRange() (int, int, bool) {
	return t.inline.CompositionRange()
}

func (t *tableProjection) rebuildTableDoc(doc *markdown.Document) {
	rows := make([][]markdown.TableCell, len(t.cells)/t.columns)
	cells := make([]markdown.TableCell, len(t.cells))
	out := make([]markdown.Span, 0, len(t.inline.runs)+len(t.cells)+4)
	if t.inline.parts == nil {
		t.inline.parts = make([]locatorPart, 0, cap(out))
	}
	l := liveLocator{parts: t.inline.parts[:0]}
	t.inline.compVisStart, t.inline.compVisEnd = 0, 0
	compInserted := t.inline.compText == "" || t.inline.compCaret < 0
	emitCompIfDue := func(srcOffset int) {
		if compInserted || t.inline.compCaret > srcOffset {
			return
		}
		spacer := compositionSpacer(t.inline.compText)
		t.inline.compVisStart = l.visible
		out = l.appendSpan(out, t.inline.compCaret, t.inline.compCaret, markdown.Span{Text: spacer})
		t.inline.compVisEnd = l.visible
		compInserted = true
	}

	j := 0
	for i, c := range t.cells {
		if i%t.columns == 0 {
			rows[i/t.columns] = cells[i : i+t.columns]
		}
		// MarkdownView joins cells with a space and rows with LF.
		if i > 0 {
			l.visible++
		}
		first := len(out)
		for j < len(t.inline.runs) && t.inline.runs[j].start < c.end {
			r := t.inline.runs[j]
			emitCompIfDue(r.start)
			if r.span.Image != "" {
				// Keep inline images and inline math rendered inside table cells
				// (zero-jump); edit via the anchored inline inspector.
				out = l.appendSpan(out, r.start, r.end, r.span)
				j++
				continue
			}
			switch r.kind {
			case runDelim:
				if t.inline.isGroupActive(r.group) {
					out = l.appendSpan(out, r.start, r.body, markdown.Span{Text: t.inline.source[r.start:r.body], Style: syntaxStyle})
				}
			case runEscape:
				if j == t.inline.active {
					out = l.appendSpan(out, r.start, r.body, markdown.Span{Text: t.inline.source[r.start:r.body], Style: syntaxStyle})
					emitCompIfDue(r.body)
					out = l.appendSpan(out, r.body, r.end, r.span)
				} else {
					out = l.appendSpan(out, r.body, r.end, r.span)
				}
			case runText:
				if !compInserted && t.inline.compCaret > r.body && t.inline.compCaret < r.end {
					left := r.span
					left.Text = t.inline.source[r.body:t.inline.compCaret]
					out = l.appendSpan(out, r.body, t.inline.compCaret, left)
					emitCompIfDue(t.inline.compCaret)
					right := r.span
					right.Text = t.inline.source[t.inline.compCaret:r.end]
					out = l.appendSpan(out, t.inline.compCaret, r.end, right)
				} else {
					out = l.appendSpan(out, r.body, r.end, r.span)
				}
			case runBreak:
				out = l.appendBreak(out, t.inline.source, r, j+1 == len(t.inline.runs) || t.inline.runs[j+1].start >= c.end)
			default:
				out = l.appendInline(out, t.inline.source, r, t.inline.isRunActive(j))
			}
			j++
		}
		if !compInserted && t.inline.compCaret >= c.start && t.inline.compCaret <= t.paddingEnd(c.end) {
			emitCompIfDue(t.inline.compCaret)
		}
		if first == len(out) {
			// Supply a text-bearing piece so Viva can hit-test empty cells.
			out = l.appendPlaceholder(out, c.start, "\u2003")
		}
		cells[i] = markdown.TableCell{Align: t.align[i%t.columns], Spans: out[first:]}
	}
	t.inline.parts = l.parts
	doc.Reset()
	doc.AppendTable(0, t.columns, rows)
}

// The parser trims a space typed at the end of a cell until the next word
// arrives. Keep the caret and navigation in that cell during this interval.
func (t *tableProjection) paddingEnd(at int) int {
	for at < len(t.inline.source) && (t.inline.source[at] == ' ' || t.inline.source[at] == '\t') {
		at++
	}
	return at
}

func (t *tableProjection) VisibleOffset(source int) int {
	if len(t.inline.parts) == 0 {
		return 0
	}
	if start, _, ok := t.inline.CompositionRange(); ok && source == t.inline.compCaret {
		return start
	}
	for _, p := range t.inline.parts {
		if p.placeholder && source <= t.paddingEnd(p.source.end) {
			return p.visible.start
		}
		if p.source.start == p.source.end && source >= p.source.end {
			continue
		}
		if source <= p.source.end {
			if p.source.end-p.source.start == p.visible.end-p.visible.start {
				return p.visible.start + max(0, source-p.source.start)
			}
			if source <= p.source.start {
				return p.visible.start
			}
			return p.visible.end
		}
		if source <= t.paddingEnd(p.source.end) {
			return p.visible.end
		}
	}
	return t.inline.parts[len(t.inline.parts)-1].visible.end
}
func (t *tableProjection) SourceOffset(visible int, upstream bool) int {
	if len(t.inline.parts) == 0 {
		return 0
	}
	for i, p := range t.inline.parts {
		if visible == p.visible.end && !upstream && i+1 < len(t.inline.parts) && t.inline.parts[i+1].visible.start == visible {
			continue
		}
		if visible <= p.visible.end {
			return p.source.start + min(max(0, visible-p.visible.start), p.source.end-p.source.start)
		}
	}
	return t.inline.parts[len(t.inline.parts)-1].source.end
}

func (w *previewWindow) activeTableCell() (block liveBlock, grid *tableProjection, base, cellIdx, rowIdx, colIdx int, ok bool) {
	v, l := w.sourceView, w.live
	if v == nil || l == nil || w.mode != modePreview {
		return liveBlock{}, nil, 0, 0, 0, 0, false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if src.LineOf(end) != line {
		return liveBlock{}, nil, 0, 0, 0, 0, false
	}
	i := l.lowerBound(line)
	if i >= len(l.blocks) {
		return liveBlock{}, nil, 0, 0, 0, 0, false
	}
	b := l.blocks[i]
	if b.kind != markdown.Table || line < b.first || b.hash == 0 || !v.DocBlockRendered(b.first) {
		return liveBlock{}, nil, 0, 0, 0, 0, false
	}
	grid, _ = v.DocProjectionAt(line).(*tableProjection)
	if grid == nil || grid.columns <= 0 {
		return liveBlock{}, nil, 0, 0, 0, 0, false
	}
	base = src.LineStart(b.first)
	for index, cell := range grid.cells {
		if start >= base+cell.start && end <= base+grid.paddingEnd(cell.end) {
			return b, grid, base, index, index / grid.columns, index % grid.columns, true
		}
	}
	return liveBlock{}, nil, 0, 0, 0, 0, false
}

func (w *previewWindow) tableKey(e gfx.KeyEvent) bool {
	switch e.Key {
	case gfx.KeyTab, gfx.KeyEnter, gfx.KeyLeft, gfx.KeyRight, gfx.KeyBackspace, gfx.KeyDelete, gfx.KeyHome, gfx.KeyEnd, gfx.KeyUp, gfx.KeyDown:
	default:
		return false
	}
	b, grid, base, index, _, _, ok := w.activeTableCell()
	if !ok {
		return false
	}
	v := w.sourceView
	src := v.TextSnapshot()
	start, end := v.Selection()
	anchor, caret := v.SelectionOffsets()
	cell := grid.cells[index]
	cellStart, cellEnd := base+cell.start, base+cell.end
	primary := gfx.ModifierControl
	if runtime.GOOS == "darwin" {
		primary = gfx.ModifierMeta
	}
	mods := e.Modifiers
	shift := mods&gfx.ModifierShift != 0
	edge := runtime.GOOS == "darwin" && mods&gfx.ModifierMeta != 0
	word := mods&gfx.ModifierAlt != 0 || (runtime.GOOS != "darwin" && mods&gfx.ModifierControl != 0)

	// Protect pipe separators from modified deletes and intra-cell selection extensions.
	switch e.Key {
	case gfx.KeyBackspace:
		if w.isReadOnly() {
			return true
		}
		if start != end {
			return false
		}
		if start <= cellStart {
			if index == 0 {
				for _, c := range grid.cells {
					if c.end > c.start {
						return true
					}
				}
				return w.deleteActiveTable()
			}
			at := base + grid.cells[index-1].end
			return v.SetSelection(at, at)
		}
		if edge || mods == primary {
			return w.replaceSource(cellStart, start, "", cellStart, cellStart)
		}
		if word {
			lineBase := src.LineStart(src.LineOf(start))
			raw := strings.TrimSuffix(src.Line(src.LineOf(start)), "\r")
			del := start
			for del > cellStart {
				r, sz := utf8.DecodeLastRuneInString(raw[:del-lineBase])
				if r != ' ' && r != '\t' {
					break
				}
				del -= sz
			}
			for del > cellStart {
				r, sz := utf8.DecodeLastRuneInString(raw[:del-lineBase])
				if r == ' ' || r == '\t' {
					break
				}
				del -= sz
			}
			return w.replaceSource(del, start, "", del, del)
		}
		return false
	case gfx.KeyDelete:
		if w.isReadOnly() {
			return true
		}
		if start != end {
			return false
		}
		if end >= cellEnd {
			return true
		}
		if edge || mods == primary {
			return w.replaceSource(end, cellEnd, "", end, end)
		}
		if word {
			lineBase := src.LineStart(src.LineOf(end))
			raw := strings.TrimSuffix(src.Line(src.LineOf(end)), "\r")
			del := end
			for del < cellEnd {
				r, sz := utf8.DecodeRuneInString(raw[del-lineBase : cellEnd-lineBase])
				if r != ' ' && r != '\t' {
					break
				}
				del += sz
			}
			for del < cellEnd {
				r, sz := utf8.DecodeRuneInString(raw[del-lineBase : cellEnd-lineBase])
				if r == ' ' || r == '\t' {
					break
				}
				del += sz
			}
			return w.replaceSource(end, del, "", end, end)
		}
		return false
	case gfx.KeyHome:
		if shift {
			return v.SetSelection(anchor, cellStart)
		}
		return v.SetSelection(cellStart, cellStart)
	case gfx.KeyEnd:
		if shift {
			return v.SetSelection(anchor, cellEnd)
		}
		return v.SetSelection(cellEnd, cellEnd)
	case gfx.KeyLeft:
		if edge {
			if shift {
				return v.SetSelection(anchor, cellStart)
			}
			return v.SetSelection(cellStart, cellStart)
		}
		if shift {
			if caret <= cellStart {
				return true
			}
			lineBase := src.LineStart(src.LineOf(caret))
			raw := strings.TrimSuffix(src.Line(src.LineOf(caret)), "\r")
			_, sz := utf8.DecodeLastRuneInString(raw[:caret-lineBase])
			return v.SetSelection(anchor, max(cellStart, caret-max(sz, 1)))
		}
		if mods != 0 {
			return false
		}
		if start != end {
			return false
		}
		if start != cellStart {
			return false
		}
		if index == 0 {
			if b.first > w.fmLines {
				at := v.TextOffsetNear(start, trimCR(src, src.LineEnd(b.first-1)))
				return v.SetSelection(at, at)
			}
			return true
		}
		at := base + grid.cells[index-1].end
		return v.SetSelection(at, at)
	case gfx.KeyRight:
		if edge {
			if shift {
				return v.SetSelection(anchor, cellEnd)
			}
			return v.SetSelection(cellEnd, cellEnd)
		}
		if shift {
			if caret >= cellEnd {
				return true
			}
			lineBase := src.LineStart(src.LineOf(caret))
			raw := strings.TrimSuffix(src.Line(src.LineOf(caret)), "\r")
			_, sz := utf8.DecodeRuneInString(raw[caret-lineBase : cellEnd-lineBase])
			return v.SetSelection(anchor, min(cellEnd, caret+max(sz, 1)))
		}
		if mods != 0 {
			return false
		}
		if start != end {
			return false
		}
		if end < cellEnd {
			return false
		}
		if index+1 == len(grid.cells) {
			if b.last+1 < src.LineCount() {
				at := v.TextOffsetNear(start, src.LineStart(b.last+1))
				return v.SetSelection(at, at)
			}
			return true
		}
		at := base + grid.cells[index+1].start
		return v.SetSelection(at, at)
	}

	if e.Key == gfx.KeyEnter && mods == gfx.ModifierShift {
		const br = "<br />"
		return !w.isReadOnly() && w.replaceSource(start, end, br, start+len(br), start+len(br))
	}
	if mods != 0 && !(e.Key == gfx.KeyTab && mods == gfx.ModifierShift) {
		return false
	}
	next := index + 1
	switch e.Key {
	case gfx.KeyUp:
		next = index - grid.columns
	case gfx.KeyDown, gfx.KeyEnter:
		next = index + grid.columns
	case gfx.KeyTab:
		if mods == gfx.ModifierShift {
			next = index - 1
		}
	}
	if next < 0 {
		if e.Key == gfx.KeyUp && b.first > w.fmLines {
			at := v.TextOffsetNear(start, trimCR(src, src.LineEnd(b.first-1)))
			return v.SetSelection(at, at)
		}
		return true
	}
	if next >= len(grid.cells) {
		if e.Key == gfx.KeyDown || e.Key == gfx.KeyEnter {
			if w.leaveLastBlock() {
				return true
			}
			if b.last+1 < src.LineCount() {
				at := v.TextOffsetNear(start, src.LineStart(b.last+1))
				return v.SetSelection(at, at)
			}
			return true
		}
		if w.isReadOnly() {
			return true
		}
		at := trimCR(src, src.LineEnd(b.last))
		prefix := tableQuotePrefix(src.Line(b.first))
		row := w.newline() + prefix + "|" + strings.Repeat("  |", grid.columns)
		caret := at + len(w.newline()) + len(prefix) + 2 + 4*(next-len(grid.cells))
		return w.replaceSource(at, at, row, caret, caret)
	}
	target := grid.cells[next]
	if e.Key == gfx.KeyUp || e.Key == gfx.KeyDown {
		// The arrows move the caret. Tab and Enter select what they come to.
		at := min(base+target.start+max(caret-cellStart, 0), base+target.end)
		for at > base+target.start && !utf8.RuneStart(src.ByteAt(at)) {
			at--
		}
		return v.SetSelection(at, at)
	}
	v.SetSelection(base+target.start, base+target.end)
	return true
}

// escapeTableTextInput sanitizes pipes and newlines typed or pasted inside a
// live table cell, and expands multi-cell TSV or Markdown table pastes across
// the table grid in a single undoable edit.
func (w *previewWindow) escapeTableTextInput(start, end int, text string) bool {
	if w.isReadOnly() {
		return false
	}
	_, grid, base, index, _, _, ok := w.activeTableCell()
	if !ok {
		return false
	}
	cell := grid.cells[index]
	if start < base+cell.start || end > base+grid.paddingEnd(cell.end) {
		return false
	}
	if pasted := parsePastedTableGrid(text); len(pasted) > 1 || (len(pasted) == 1 && len(pasted[0]) > 1) {
		return w.mutateActiveTable(func(raw string, cols, rIdx, cIdx int, nl string) (string, int, bool) {
			next, nextCols, changed := tablePasteGrid(raw, cols, rIdx, cIdx, pasted, nl)
			if !changed {
				return "", 0, false
			}
			endRow := rIdx + len(pasted) - 1
			endCol := min(cIdx+len(pasted[len(pasted)-1])-1, nextCols-1)
			return next, tableCellCaretOffset(next, nextCols, endRow, endCol), true
		})
	}
	if text == "|" && start > base+cell.start && isEscapedAt(grid.inline.source, start-base) {
		return false
	}
	sanitized := sanitizeTableCellText(text)
	if sanitized == text {
		return false
	}
	return w.replaceSource(start, end, sanitized, start+len(sanitized), start+len(sanitized))
}

// parsePastedTableGrid parses tab-separated (spreadsheet TSV) or Markdown
// pipe-table text into a 2D grid of cell strings. Returns nil for single-cell
// plain text.
func parsePastedTableGrid(text string) [][]string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	trimmed := strings.TrimRight(normalized, "\n")
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	if strings.ContainsRune(trimmed, '\t') {
		grid := make([][]string, 0, len(lines))
		for _, line := range lines {
			cols := strings.Split(line, "\t")
			for i := range cols {
				cols[i] = sanitizeTableCellText(strings.TrimSpace(cols[i]))
			}
			grid = append(grid, cols)
		}
		return grid
	}
	if len(lines) < 2 {
		return nil
	}
	// Check for Markdown pipe-table paste (every non-empty line contains '|').
	var grid [][]string
	for idx, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" || !strings.ContainsRune(s, '|') {
			return nil
		}
		cells := splitTableRowCells(s)
		if len(cells) < 2 {
			return nil
		}
		// Skip the alignment separator row if pasting a full Markdown table.
		if idx == 1 && isMarkdownTableSeparatorRow(cells) {
			continue
		}
		for i := range cells {
			cells[i] = sanitizeTableCellText(cells[i])
		}
		grid = append(grid, cells)
	}
	if len(grid) == 0 {
		return nil
	}
	return grid
}

func isMarkdownTableSeparatorRow(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		s := strings.Trim(strings.TrimSpace(c), ":")
		if len(s) < 1 || strings.Trim(s, "-") != "" {
			return false
		}
	}
	return true
}

func tablePasteGrid(raw string, cols, startRow, startCol int, pasted [][]string, nl string) (string, int, bool) {
	rows := parseTableRows(raw, cols)
	if len(rows) < 2 || len(pasted) == 0 {
		return "", cols, false
	}
	prefix := tableQuotePrefix(raw)
	maxCols := cols
	for _, pr := range pasted {
		if need := startCol + len(pr); need > maxCols {
			maxCols = min(need, 16)
		}
	}
	if maxCols > cols {
		for i := range rows {
			for len(rows[i]) < maxCols {
				val := ""
				if i == 1 {
					val = "---"
				}
				rows[i] = append(rows[i], val)
			}
		}
	}
	for dr, pr := range pasted {
		logicalRow := startRow + dr
		physRow := logicalRow
		if logicalRow >= 1 {
			physRow = logicalRow + 1 // skip alignment separator row
		}
		for len(rows) <= physRow {
			rows = append(rows, make([]string, maxCols))
		}
		for dc, val := range pr {
			c := startCol + dc
			if c >= maxCols {
				break
			}
			rows[physRow][c] = val
		}
	}
	return joinTableRowsPrefixed(rows, prefix, nl), maxCols, true
}

func sanitizeTableCellText(text string) string {
	var b strings.Builder
	b.Grow(len(text) + 4)
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\r':
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
			b.WriteString("<br>")
		case '\n':
			b.WriteString("<br>")
		case '|':
			if !isEscapedAt(text, i) {
				b.WriteString(`\|`)
			} else {
				b.WriteByte('|')
			}
		default:
			b.WriteByte(text[i])
		}
	}
	return b.String()
}

// splitTableRowCells splits a Markdown pipe-table row into individual trimmed
// cell contents while respecting backslash-escaped pipes (`\|`).
func splitTableRowCells(line string) []string {
	s := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	if strings.HasPrefix(s, "|") {
		s = s[1:]
	}
	if strings.HasSuffix(s, "|") && !isEscapedAt(s, len(s)-1) {
		s = s[:len(s)-1]
	}
	var cells []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] == '\\' {
			i++
			continue
		}
		if i < len(s) && s[i] != '|' {
			continue
		}
		cells = append(cells, strings.TrimSpace(s[start:i]))
		start = i + 1
	}
	return cells
}

func formatTableRow(cells []string) string {
	var b strings.Builder
	b.WriteByte('|')
	for _, c := range cells {
		b.WriteByte(' ')
		b.WriteString(c)
		b.WriteString(" |")
	}
	return b.String()
}

func tableAlignSeparator(align markdown.Align) string {
	switch align {
	case markdown.AlignCenter:
		return ":---:"
	case markdown.AlignRight:
		return "---:"
	default:
		return "---"
	}
}

func parseTableRows(raw string, cols int) [][]string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	if len(lines) < 2 {
		return nil
	}
	quote := strings.Count(tableQuotePrefix(raw), ">")
	rows := make([][]string, 0, len(lines))
	for _, line := range lines {
		if quote > 0 {
			line = line[skipQuotePrefix(line, quote):]
		}
		cells := splitTableRowCells(line)
		for len(cells) < cols {
			cells = append(cells, "")
		}
		if len(cells) > cols {
			cells = cells[:cols]
		}
		rows = append(rows, cells)
	}
	return rows
}

func joinTableRows(rows [][]string, nl string) string {
	return joinTableRowsPrefixed(rows, "", nl)
}

func joinTableRowsPrefixed(rows [][]string, prefix, nl string) string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = prefix + formatTableRow(r)
	}
	return strings.Join(out, nl)
}

func tableSetColumnAlign(raw string, cols, col int, align markdown.Align, nl string) (string, bool) {
	rows := parseTableRows(raw, cols)
	if len(rows) < 2 || col < 0 || col >= cols {
		return "", false
	}
	rows[1][col] = tableAlignSeparator(align)
	return joinTableRowsPrefixed(rows, tableQuotePrefix(raw), nl), true
}

func tableInsertRow(raw string, cols, afterRow int, nl string) (string, int, bool) {
	rows := parseTableRows(raw, cols)
	if len(rows) < 2 {
		return "", 0, false
	}
	prefix := tableQuotePrefix(raw)
	insertPhys := 2
	if afterRow >= 1 {
		insertPhys = min(afterRow+2, len(rows))
	}
	blank := make([]string, cols)
	rows = append(rows[:insertPhys], append([][]string{blank}, rows[insertPhys:]...)...)
	joined := joinTableRowsPrefixed(rows, prefix, nl)
	off := 0
	for i := 0; i < insertPhys; i++ {
		off += len(prefix) + len(formatTableRow(rows[i])) + len(nl)
	}
	return joined, off + len(prefix) + 2, true
}

func tableDeleteRow(raw string, cols, rowIdx int, nl string) (string, bool) {
	rows := parseTableRows(raw, cols)
	if len(rows) <= 2 || rowIdx < 0 || rowIdx+1 >= len(rows) {
		return "", false // The only row stays.
	}
	phys := rowIdx + 1
	if rowIdx == 0 {
		// The row below becomes the header.
		rows[0], phys = rows[2], 2
	}
	rows = append(rows[:phys], rows[phys+1:]...)
	return joinTableRowsPrefixed(rows, tableQuotePrefix(raw), nl), true
}

func tableInsertColumn(raw string, cols, afterCol int, headerLabel, nl string) (string, bool) {
	rows := parseTableRows(raw, cols)
	if len(rows) < 2 || cols >= 16 {
		return "", false
	}
	idx := min(max(afterCol+1, 0), cols)
	for i := range rows {
		val := ""
		if i == 0 {
			val = headerLabel
		} else if i == 1 {
			val = "---"
		}
		r := rows[i]
		rows[i] = append(r[:idx], append([]string{val}, r[idx:]...)...)
	}
	return joinTableRowsPrefixed(rows, tableQuotePrefix(raw), nl), true
}

func tableDeleteColumn(raw string, cols, col int, nl string) (string, bool) {
	rows := parseTableRows(raw, cols)
	if len(rows) < 2 || cols <= 1 || col < 0 || col >= cols {
		return "", false
	}
	for i := range rows {
		rows[i] = append(rows[i][:col], rows[i][col+1:]...)
	}
	return joinTableRowsPrefixed(rows, tableQuotePrefix(raw), nl), true
}

// tableResize cuts or extends a table to rows by cols, with its header row
// counted.
func tableResize(raw string, cols, toRows, toCols int, nl string) (string, bool) {
	rows := parseTableRows(raw, cols)
	if len(rows) < 2 || toRows < 1 || toCols < 1 || toCols > 16 {
		return "", false
	}
	for len(rows) < toRows+1 {
		rows = append(rows, nil)
	}
	rows = rows[:toRows+1]
	for i, r := range rows {
		for len(r) < toCols {
			cell := ""
			if i == 1 {
				cell = "---"
			}
			r = append(r, cell)
		}
		rows[i] = r[:toCols]
	}
	return joinTableRowsPrefixed(rows, tableQuotePrefix(raw), nl), true
}

func (w *previewWindow) resizeActiveTable(toRows, toCols int) bool {
	return w.mutateActiveTable(func(raw string, cols, rowIdx, colIdx int, nl string) (string, int, bool) {
		next, ok := tableResize(raw, cols, toRows, toCols, nl)
		if !ok {
			return "", 0, false
		}
		return next, tableCellCaretOffset(next, toCols, rowIdx, colIdx), true
	})
}

func (w *previewWindow) mutateActiveTable(fn func(raw string, cols, rowIdx, colIdx int, nl string) (next string, relCaret int, ok bool)) bool {
	if w.isReadOnly() {
		return false
	}
	b, grid, base, _, rowIdx, colIdx, ok := w.activeTableCell()
	if !ok {
		return false
	}
	src := w.sourceView.TextSnapshot()
	to := trimCR(src, src.LineEnd(b.last))
	raw, _ := src.Substring(base, to)
	nl := w.newline()
	next, relCaret, changed := fn(raw, grid.columns, rowIdx, colIdx, nl)
	if !changed {
		return false
	}
	caret := base + min(max(relCaret, 0), len(next))
	return w.replaceSource(base, to, next, caret, caret)
}

func tableCellCaretOffset(raw string, cols, rowIdx, colIdx int) int {
	quote := strings.Count(tableQuotePrefix(raw), ">")
	cells := tableRangesQuoted(raw, cols, quote)
	if len(cells) == 0 || cols <= 0 {
		return 2
	}
	rows := len(cells) / cols
	rowIdx = min(max(rowIdx, 0), rows-1)
	colIdx = min(max(colIdx, 0), cols-1)
	return cells[rowIdx*cols+colIdx].start
}

func (w *previewWindow) setTableColumnAlign(align markdown.Align) bool {
	return w.mutateActiveTable(func(raw string, cols, rowIdx, colIdx int, nl string) (string, int, bool) {
		next, ok := tableSetColumnAlign(raw, cols, colIdx, align, nl)
		if !ok {
			return "", 0, false
		}
		return next, tableCellCaretOffset(next, cols, rowIdx, colIdx), true
	})
}

func (w *previewWindow) addTableRowBelow() bool {
	return w.mutateActiveTable(func(raw string, cols, rowIdx, _ int, nl string) (string, int, bool) {
		next, _, ok := tableInsertRow(raw, cols, rowIdx, nl)
		if !ok {
			return "", 0, false
		}
		return next, tableCellCaretOffset(next, cols, rowIdx+1, 0), true
	})
}

func (w *previewWindow) deleteActiveTableRow() bool {
	return w.mutateActiveTable(func(raw string, cols, rowIdx, colIdx int, nl string) (string, int, bool) {
		next, ok := tableDeleteRow(raw, cols, rowIdx, nl)
		if !ok {
			return "", 0, false
		}
		// The row that moves up, or the new last one. The offset is clamped.
		return next, tableCellCaretOffset(next, cols, rowIdx, colIdx), true
	})
}

func (w *previewWindow) addTableColumnRight() bool {
	return w.mutateActiveTable(func(raw string, cols, rowIdx, colIdx int, nl string) (string, int, bool) {
		label := tr(w.lang, "slash.column")
		next, ok := tableInsertColumn(raw, cols, colIdx, label, nl)
		if !ok {
			return "", 0, false
		}
		return next, tableCellCaretOffset(next, cols+1, rowIdx, colIdx+1), true
	})
}

func (w *previewWindow) deleteActiveTableColumn() bool {
	return w.mutateActiveTable(func(raw string, cols, rowIdx, colIdx int, nl string) (string, int, bool) {
		next, ok := tableDeleteColumn(raw, cols, colIdx, nl)
		if !ok {
			return "", 0, false
		}
		return next, tableCellCaretOffset(next, cols-1, rowIdx, max(colIdx-1, 0)), true
	})
}

func (w *previewWindow) deleteActiveTable() bool {
	b, _, base, _, _, _, ok := w.activeTableCell()
	if !ok {
		return false
	}
	if i := w.live.lowerBound(b.first); i > 0 {
		switch w.live.blocks[i-1].kind {
		case markdown.Code, markdown.Table, markdown.Rule:
			// The caret cannot go on after the block above, so an empty
			// paragraph takes the table's place.
			src := w.sourceView.TextSnapshot()
			return w.replaceSource(base, trimCR(src, src.LineEnd(b.last)), "", base, base)
		}
	}
	return w.deleteBlock(b.first, b.last)
}
