package editorview

import (
	"math"
	"sort"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/vivaui/viva/gfx"
)

// Line highlights, line labels and the scroll of the view, for a host that shows two views side
// by side and keeps them in step, as a diff viewer does: it tints the lines that changed, numbers
// each side's lines as they were in its version of the file, and scrolls one side to match the
// other. Like the gutter decorations, the highlights in view are found by binary search and a
// paint allocates nothing for them. Lines are zero-based.

// LineHighlight tints the lines from StartLine to EndLine, both included, across the gutter and
// the text, under the caret's line band and the text.
//
// A Boundary highlight is a rule one point high at the top of StartLine instead, for a place
// between two lines, such as where the other side of a diff has lines this side has not. Its
// EndLine is ignored, and its StartLine may be the line count: the bottom of the last line.
type LineHighlight struct {
	StartLine, EndLine int
	Color              gfx.Color
	Boundary           bool
}

// InlineHighlight tints the characters of Line from UTF-16 column Start to End, End excluded,
// over the line's highlight and under the selection and the text, as a diff marks the words of a
// changed line that differ from the other side. Columns count UTF-16 code units, the unit Core
// reports them in.
type InlineHighlight struct {
	Line, Start, End int
	Color            gfx.Color
}

// inlineSpan is an InlineHighlight laid out on the cell grid of its line when it was set: the
// cells from from to to, to excluded.
type inlineSpan struct {
	line, from, to int
	color          gfx.Color
}

// decorState is what the host set: the highlights, the labels that replace the line numbers,
// and a line to scroll to the middle of the view.
type decorState struct {
	highlights []LineHighlight
	focus      LineHighlight
	// maxEnd[i] is the largest line any of highlights[:i+1] reaches, so the first highlight that
	// can touch a line is found by search.
	maxEnd []int
	// inline is the inline highlights in cells, sorted by line.
	inline []inlineSpan
	// colors are the provider foreground overrides, prepared off-thread, sorted and disjoint by
	// absolute byte offset; colorPalette holds the light and dark colors they index. colorLine
	// is the colors of the line being painted, and colorBase that line's first byte, valid only
	// within Paint.
	colors       []colorDecorationSpan
	colorPalette []colorPair
	colorLine    []colorDecorationSpan
	colorBase    int
	// lineBacks and lineBars are the provider line backgrounds and gutter bars, prepared
	// off-thread, each sorted and disjoint; linePalette holds the colors they index.
	lineBacks   []lineBand
	lineBars    []lineBand
	linePalette []colorPair
	// labelled says labels replace the line numbers, and labelCells is the widest of them.
	labelled   bool
	labels     []string
	labelCells int
	// center is the line, plus one, that the next paint scrolls to the middle of the view; 0
	// asks for nothing.
	center int
	// noVerticalBar leaves the vertical scrollbar out.
	noVerticalBar bool
}

// SetLineHighlights replaces the line highlights. They are kept sorted by StartLine; one with a
// negative start or a transparent color is dropped. The slice is copied.
func (v *View) SetLineHighlights(highlights []LineHighlight) {
	d := &v.decor
	d.highlights = d.highlights[:0]
	for _, h := range highlights {
		if h.StartLine < 0 || h.Color.Alpha == 0 {
			continue
		}
		if h.Boundary || h.EndLine < h.StartLine {
			h.EndLine = h.StartLine
		}
		d.highlights = append(d.highlights, h)
	}
	sort.SliceStable(d.highlights, func(i, j int) bool { return d.highlights[i].StartLine < d.highlights[j].StartLine })
	d.maxEnd = d.maxEnd[:0]
	reach := -1
	for _, h := range d.highlights {
		reach = max(reach, h.EndLine)
		d.maxEnd = append(d.maxEnd, reach)
	}
}

// SetFocusedLineHighlight sets one transient band over the indexed line highlights.
// A zero value clears the band. Moving it never rebuilds the highlight index.
func (v *View) SetFocusedLineHighlight(h LineHighlight) {
	if h.StartLine < 0 || h.EndLine < h.StartLine || h.Boundary {
		h = LineHighlight{}
	}
	v.decor.focus = h
}

// SetInlineHighlights replaces the inline highlights. Each is laid out on the cells of its line
// as the text is now, so the paint does no work that grows with the length of a line; a host
// that changes the text sets them again. One with a transparent color, a line past the text, a
// range that covers no character, or a column past its line or inside a surrogate pair is
// dropped, and so is one on a line longer than a paint reads whole, which a diff never compares
// word by word. The slice is not kept.
func (v *View) SetInlineHighlights(highlights []InlineHighlight) {
	d := &v.decor
	d.inline = d.inline[:0]
	lines := v.text.LineCount()
	for _, h := range highlights {
		if h.Color.Alpha == 0 || h.Line < 0 || h.Line >= lines || h.Start < 0 || h.End <= h.Start {
			continue
		}
		l := v.ref(h.Line)
		if l.long {
			continue
		}
		start, ok := rope.UTF16ByteOffset(l.text, h.Start)
		if !ok {
			continue
		}
		end, ok := rope.UTF16ByteOffset(l.text, h.End)
		if !ok {
			continue
		}
		from, to := cellsOf(l.text, start), cellsOf(l.text, end)
		if to <= from {
			continue
		}
		d.inline = append(d.inline, inlineSpan{line: h.Line, from: from, to: to, color: h.Color})
	}
	sort.SliceStable(d.inline, func(i, j int) bool { return d.inline[i].line < d.inline[j].line })
}

// paintInline fills the inline highlights of line that fall inside one row: the cells from from
// to to of the line, drawn shift columns to the left, at y.
func (v *View) paintInline(canvas *gfx.Canvas, line, from, to, shift int, y float32) {
	spans := v.decor.inline
	if len(spans) == 0 {
		return
	}
	for i := sort.Search(len(spans), func(i int) bool { return spans[i].line >= line }); i < len(spans) && spans[i].line == line; i++ {
		s := spans[i]
		lo, hi := max(s.from, from), min(s.to, to)
		if hi <= lo {
			continue
		}
		canvas.Fill(gfx.Rect{X: v.textLeft + float32(lo-shift)*v.cellW - v.scrollX, Y: y, Width: float32(hi-lo) * v.cellW, Height: v.lineH}, s.color)
	}
}

// SetLineLabels shows labels[i] in the gutter in place of the number of line i. A label is ASCII,
// one cell a byte; an empty label, or a line past the end of labels, shows none. The gutter is as
// wide as the widest label. Nil shows the line numbers again. The slice is copied, and the labels
// must not change after they are handed over: the canvas keeps them across frames.
func (v *View) SetLineLabels(labels []string) {
	d := &v.decor
	if labels == nil {
		d.labelled, d.labels, d.labelCells = false, nil, 0
		return
	}
	d.labelled = true
	d.labels = append(d.labels[:0], labels...)
	d.labelCells = 0
	for _, label := range labels {
		d.labelCells = max(d.labelCells, len(label))
	}
}

// lineLabel is what the gutter shows for line: its label while labels are set, else its number.
func (v *View) lineLabel(line int) string {
	d := &v.decor
	if !d.labelled {
		return v.numberText.number(line)
	}
	if line < len(d.labels) {
		return d.labels[line]
	}
	return ""
}

// gutterDigits is how many cells the gutter's labels take: the widest label while labels are
// set, else the digits of the last line's number, and at least two either way.
func (v *View) gutterDigits(lines int) int {
	if v.decor.labelled {
		return max(v.decor.labelCells, 2)
	}
	return max(decimalDigits(lines), 2)
}

// ScrollOffset is how far the text is scrolled, in pixels: sideways and down.
func (v *View) ScrollOffset() (x, y float32) { return v.scrollX, v.scroll }

// SetScrollOffset scrolls the text to x and y, in pixels. Once the view was painted the offsets
// are kept in range at once; before, the first paint keeps them in range. Calling it cancels any
// pending caret reveal or line centering so restored scroll offsets survive the first paint.
func (v *View) SetScrollOffset(x, y float32) {
	if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) || x < 0 {
		x = 0
	}
	if math.IsNaN(float64(y)) || math.IsInf(float64(y), 0) || y < 0 {
		y = 0
	}
	v.wheel = wheelMotion{}
	v.scrollX, v.scroll = x, y
	v.reveal = false
	v.decor.center = 0
	v.pauseTypewriter()
	if v.painted {
		v.clampScroll()
	}
}

// LineHeight is the height of a row in the last paint, in pixels; 0 before the first paint.
func (v *View) LineHeight() float32 { return v.lineH }

// TextLeft is the window x where the text column begins in the last paint, after the gutter;
// 0 before the first paint.
func (v *View) TextLeft() float32 { return v.textLeft }

// TextRight is the window x where the text column ends in the last paint;
// 0 before the first paint.
func (v *View) TextRight() float32 { return v.textRight }

// DocBlockBounds returns the painted window bounds of an active rendered doc block
// starting on startLine, or false when that block is not currently rendered.
func (v *View) DocBlockBounds(startLine int) (gfx.Rect, bool) {
	if !v.painted || v.lineH <= 0 {
		return gfx.Rect{}, false
	}
	v.ensureActiveDocBlocks()
	abIdx := v.activeDocBlockByStartLine(startLine)
	if abIdx < 0 {
		return gfx.Rect{}, false
	}
	ab := v.docs.active[abIdx]
	entry := &v.docs.blocks[ab.blockIdx]
	if entry.measuredHeight <= 0 {
		return gfx.Rect{}, false
	}
	top := v.area.Y + v.rowTop(ab.displayStartRow) - v.scroll + v.docPaddingY() + entry.flow.Before
	return gfx.Rect{
		X:      v.textLeft + v.docInsetX() + entry.flow.InsetLeft - v.scrollX,
		Y:      top,
		Width:  max(v.docContentWidth()-entry.flow.InsetLeft-entry.flow.InsetRight, 0),
		Height: entry.measuredHeight,
	}, true
}

// LineTop is the window y of the top of line's first row, at the last paint's place and the
// current scroll. A line at or past the line count is the bottom of the last line.
func (v *View) LineTop(line int) float32 {
	row := 0
	switch {
	case line >= v.text.LineCount():
		row = v.rowCount()
	case line > 0:
		row = v.lineRow(line)
	}
	y := v.area.Y + v.rowTop(row) - v.scroll
	if v.docs.cb.Flow && line < v.text.LineCount() {
		if i := v.activeDocBlockAtLine(line); i >= 0 {
			y += v.docs.blocks[v.docs.active[i].blockIdx].flow.Before
		}
	}
	return y
}

// LineAt is the line at window y, at the current scroll. It reports false before the first paint
// and for a y above the first row or below the last.
func (v *View) LineAt(y float32) (int, bool) {
	if !v.painted || v.lineH <= 0 {
		return 0, false
	}
	at := y - v.area.Y + v.scroll
	if at < 0 {
		return 0, false
	}
	row := v.contentRowAt(at)
	if row >= v.rowCount() {
		return 0, false
	}
	line, _ := v.rowLine(row)
	return line, true
}

// CenterLine asks the next paint to scroll line to the middle of the view, as far as the scroll
// reaches. It replaces a CenterLine not painted yet, and the paint does it after it brought the
// caret into view, so it wins over that.
func (v *View) CenterLine(line int) {
	v.pauseTypewriter()
	v.decor.center = max(line, 0) + 1
}

// applyCenter does what CenterLine asked, in a paint that measured the rows.
func (v *View) applyCenter() {
	d := &v.decor
	if d.center == 0 {
		return
	}
	line := min(d.center-1, v.text.LineCount()-1)
	d.center = 0
	v.scroll = v.rowTop(v.lineRow(line)) + v.lineH/2 - v.rowsHeight()/2
}

// paintHighlights fills the highlights that reach the lines firstLine to lastLine, across the
// gutter and the text, from the area's left edge to right.
func (v *View) paintHighlights(canvas *gfx.Canvas, right float32, firstLine, lastLine int) {
	d := &v.decor
	focus := d.focus
	showFocus := focus.Color.Alpha != 0 && focus.StartLine <= lastLine && focus.EndLine >= firstLine
	if len(d.highlights) == 0 && !showFocus {
		return
	}
	area := v.area
	lines := v.text.LineCount()
	width := right - area.X
	canvas.Clip(gfx.Rect{X: area.X, Y: area.Y, Width: width, Height: area.Height})
	// A boundary at the top of the line after the last in view is the bottom of the view.
	hi := sort.Search(len(d.highlights), func(i int) bool { return d.highlights[i].StartLine > lastLine+1 })
	lo := sort.Search(hi, func(i int) bool { return d.maxEnd[i] >= firstLine })
	for _, h := range d.highlights[lo:hi] {
		if h.EndLine < firstLine {
			continue
		}
		if h.Boundary {
			y := v.LineTop(h.StartLine)
			if h.StartLine >= lines {
				// The bottom of the last line: the rule is drawn inside the line, not under it.
				y--
			}
			canvas.Fill(gfx.Rect{X: area.X, Y: y, Width: width, Height: 1}, h.Color)
			continue
		}
		v.paintLineBand(canvas, width, lines, h)
	}
	if showFocus {
		v.paintLineBand(canvas, width, lines, focus)
	}
	canvas.Unclip()
}

func (v *View) paintLineBand(canvas *gfx.Canvas, width float32, lines int, h LineHighlight) {
	if h.StartLine >= lines {
		return
	}
	top := v.LineTop(h.StartLine)
	bottom := v.area.Y + v.rowTop(v.lineRowEnd(min(h.EndLine, lines-1))) - v.scroll
	canvas.Fill(gfx.Rect{X: v.area.X, Y: top, Width: width, Height: bottom - top}, h.Color)
}

// BindWithoutMinimap is Bind for a view that never shows the minimap, as a side of a diff: the
// minimap and the button that shows it are left out of the hits, so the scrollbar offers no such
// button. Parts 0 and 1 of the scope stay free for the host.
func (v *View) BindWithoutMinimap(hit gfx.ID, parts gfx.Scope) {
	v.Bind(hit, parts)
	v.cfg.MinimapID, v.cfg.MinimapToggleID = gfx.ID{}, gfx.ID{}
	v.minimap = false
}

// HideVerticalBar leaves the vertical scrollbar out, for a view another view's bar scrolls, as
// the before side of a diff that follows the after side: the text reaches the right edge, and the
// wheel and the keys still scroll it.
func (v *View) HideVerticalBar() { v.decor.noVerticalBar = true }

// ShowContent replaces the text of a host-built view, such as a diff side or preview: unlike
// Reload it clears undo/redo history and does not report an edit to OnEdit, since the user did
// not edit the text. The scroll stays; the caret stays at its byte offset, kept in range.
func (v *View) ShowContent(content Content) {
	if v.preedit.Composing {
		return
	}
	v.writing = writingState{focusRangeFunc: v.writing.focusRangeFunc}
	v.replaceContent(content, false)
}
