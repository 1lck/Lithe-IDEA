package main

import (
	"strings"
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
	cells   []locatorSpan
	align   []markdown.Align
}

func tableRanges(src string, cols int) []locatorSpan {
	if cols <= 0 || len(src) > maxLiveBlockBytes {
		return nil
	}
	var cells []locatorSpan
	base, row := 0, 0
	for raw := range strings.SplitSeq(src, "\n") {
		if row != 1 {
			line := strings.TrimSuffix(raw, "\r")
			start := len(line) - len(strings.TrimLeft(line, " \t"))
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
	if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != markdown.Table || doc.Blocks[0].Quote != 0 || doc.Source() != src {
		return nil
	}
	b := doc.Blocks[0]
	parsed := doc.Cells(&b)
	ranges := tableRanges(src, b.Columns)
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
		columns: b.Columns, cells: ranges, align: make([]markdown.Align, b.Columns),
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
				sp := r.span
				if j == t.inline.active {
					sp.Image = ""
					sp.Style = markdown.Mono | syntaxStyle
					sp.Text = t.inline.source[r.start:r.end]
				}
				out = l.appendSpan(out, r.start, r.end, sp)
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
			out = l.appendSpan(out, c.start, c.start, markdown.Span{Text: "\u2003"})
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
	for _, p := range t.inline.parts {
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

func (w *previewWindow) tableKey(e gfx.KeyEvent) bool {
	if e.Modifiers != 0 && !(e.Key == gfx.KeyTab && e.Modifiers == gfx.ModifierShift) {
		return false
	}
	switch e.Key {
	case gfx.KeyTab, gfx.KeyEnter, gfx.KeyLeft, gfx.KeyRight, gfx.KeyBackspace, gfx.KeyDelete, gfx.KeyHome, gfx.KeyEnd, gfx.KeyUp, gfx.KeyDown:
	default:
		return false
	}
	v, l := w.sourceView, w.live
	if l == nil {
		return false
	}
	start, end := v.Selection()
	src := v.TextSnapshot()
	line := src.LineOf(start)
	i := l.lowerBound(line)
	if i == len(l.blocks) {
		return false
	}
	b := l.blocks[i]
	if b.kind != markdown.Table || line < b.first || b.hash == 0 || !v.DocBlockRendered(b.first) {
		return false
	}
	base := src.LineStart(b.first)
	grid, _ := v.DocProjectionAt(line).(*tableProjection)
	if grid == nil {
		return false
	}
	for index, cell := range grid.cells {
		if start < base+cell.start || end > base+grid.paddingEnd(cell.end) {
			continue
		}
		next := index + 1
		switch e.Key {
		case gfx.KeyBackspace:
			return w.isReadOnly() || (start == end && start == base+cell.start)
		case gfx.KeyDelete:
			return w.isReadOnly() || (start == end && end >= base+cell.end)
		case gfx.KeyHome:
			return v.SetSelection(base+cell.start, base+cell.start)
		case gfx.KeyEnd:
			return v.SetSelection(base+cell.end, base+cell.end)
		case gfx.KeyLeft, gfx.KeyRight:
			if start != end {
				return false
			}
			if e.Key == gfx.KeyLeft {
				if start != base+cell.start {
					return false
				}
				if index == 0 {
					return true
				}
				at := base + grid.cells[index-1].end
				return v.SetSelection(at, at)
			}
			if end < base+cell.end {
				return false
			}
			if next == len(grid.cells) {
				return true
			}
			at := base + grid.cells[next].start
			return v.SetSelection(at, at)
		case gfx.KeyUp:
			next = index - grid.columns
		case gfx.KeyDown, gfx.KeyEnter:
			next = index + grid.columns
		case gfx.KeyTab:
			if e.Modifiers == gfx.ModifierShift {
				next = index - 1
			}
		}
		if next < 0 {
			if e.Key == gfx.KeyUp && b.first > 0 {
				at := trimCR(src, src.LineEnd(b.first-1))
				return v.SetSelection(at, at)
			}
			return true
		}
		if next >= len(grid.cells) {
			if e.Key == gfx.KeyDown {
				if b.last+1 < src.LineCount() {
					at := src.LineStart(b.last + 1)
					return v.SetSelection(at, at)
				}
				return true
			}
			if w.isReadOnly() {
				return true
			}
			at := trimCR(src, src.LineEnd(b.last))
			row := w.newline() + "|" + strings.Repeat("   |", grid.columns)
			caret := at + len(w.newline()) + 2 + 4*(next-len(grid.cells))
			return w.replaceSource(at, at, row, caret, caret)
		}
		target := grid.cells[next]
		v.SetSelection(base+target.start, base+target.end)
		return true
	}
	return false
}

// Viva splits rows before parsing inline code, so even a pipe between
// backticks needs a table escape. Keep the escape and pipe in one edit.
func (w *previewWindow) escapeTablePipeInput(start, end int) bool {
	v, l := w.sourceView, w.live
	if v == nil || l == nil || w.mode != modePreview || w.isReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	line := src.LineOf(start)
	if src.LineOf(end) != line {
		return false
	}
	i := l.lowerBound(line)
	if i >= len(l.blocks) {
		return false
	}
	b := l.blocks[i]
	if b.kind != markdown.Table || line < b.first || b.hash == 0 || !v.DocBlockRendered(b.first) {
		return false
	}
	grid, _ := v.DocProjectionAt(line).(*tableProjection)
	if grid == nil {
		return false
	}
	base := src.LineStart(b.first)
	for _, cell := range grid.cells {
		if start < base+cell.start || end > base+grid.paddingEnd(cell.end) {
			continue
		}
		if start > base+cell.start && isEscapedAt(grid.inline.source, start-base) {
			return false
		}
		return w.replaceSource(start, end, `\|`, start+2, start+2)
	}
	return false
}
