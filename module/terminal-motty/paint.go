package main

import (
	"time"
	"unicode/utf8"

	"lithe.local/mottyterminal/internal/term"
)

const (
	// Viva capi/paint.go and capi/contract.go, per paint callback.
	maxPaintOps  = 1024
	maxPaintText = 64 << 10
	// At most 500 visible rows. Keep each row intact for stable identity.
	maxGridLines = 500
	maxGridRuns  = 32768
	// Kept free in every layer for what lies over the text: the cursor's
	// outline, the link underline, the scrollbar and the next frame request.
	tailOps = 16
)

type pixelRect struct{ x, y, w, h float32 }

// canvas takes one layer's drawing, in logical pixels of the panel.
type canvas interface {
	rect(r pixelRect, color rgba) int
	gridLine(item uint64, x, y, width float32, runs []run, data []byte) int
	frameIn(delay time.Duration) int
}

const (
	gridItalic = 1 << iota
	gridUnderline
	gridStrike
	gridLigatures
)

// A row has at most 1000 cells and 32 marks. Offsets refer to owned UTF-8,
// never to Motty's borrowed cells or a previous paint callback's context.
type run struct {
	left, right uint16 // half-open cell coordinates
	start, end  uint16 // byte range, empty for backgrounds
	color       rgba
	bold        bool
	ascii       bool // one byte for each cell, so the run can be cut anywhere
	flags       uint8
}

type paintRow struct {
	item    uint64
	version uint32
	fills   []run
	labels  []run
	data    []byte
}

// As in termview, only plain ASCII can share a shaped run. A fallback
// glyph or a base with combining marks gets its own exact cell span, but
// all runs in the row still go through the same grid submission.
func (p *paintRow) gridCell(left, right uint16, c term.Cell, st style, marks []term.Mark, ligatures bool) {
	var flags uint8
	if c.Attr&term.Italic != 0 {
		flags |= gridItalic
	}
	if c.Attr&term.Underline != 0 {
		flags |= gridUnderline
	}
	if c.Attr&term.Strike != 0 {
		flags |= gridStrike
	}
	blank := c.R == 0 || c.Attr&term.Hidden != 0 || (c.R == ' ' && len(marks) == 0)
	if blank {
		if flags&(gridUnderline|gridStrike) == 0 {
			return // the next run has its own absolute column
		}
		c.R, marks = ' ', nil // preserve decoration, never expose hidden text
	}
	ascii := right == left+1 && c.R >= ' ' && c.R < 127 && len(marks) == 0
	if n := len(p.labels); ascii && n > 0 {
		last := &p.labels[n-1]
		if last.ascii && last.right == left && last.color == st.ink && last.bold == st.bold && last.flags&^gridLigatures == flags {
			p.data = append(p.data, byte(c.R))
			last.right, last.end = right, uint16(len(p.data))
			if ligatures {
				last.flags |= gridLigatures
			}
			return
		}
	}
	start := uint16(len(p.data))
	p.data = utf8.AppendRune(p.data, c.R)
	if blank && right-left == 2 {
		p.data = append(p.data, ' ')
	}
	for _, mark := range marks {
		p.data = utf8.AppendRune(p.data, mark.R)
	}
	p.labels = append(p.labels, run{left: left, right: right, start: start, end: uint16(len(p.data)),
		color: st.ink, bold: st.bold, ascii: ascii, flags: flags})
}

func (p *paintRow) build(row term.Row, l *look) {
	p.item, p.version = row.ID, row.Version
	p.fills, p.labels, p.data = p.fills[:0], p.labels[:0], p.data[:0]
	mark := 0
	// Used includes erased cells carrying a background. Nothing beyond it
	// needs even a style lookup, including on a freshly recycled line.
	for x, c := range row.Cells[:row.Used] {
		if c.Attr&term.WideTail != 0 {
			continue
		}
		left, right := uint16(x), uint16(x+1)
		if c.Attr&term.WideHead != 0 {
			right++
		}
		st := l.cell(c)
		if st.fill[3] != 0 && st.fill != l.ground {
			if n := len(p.fills); n > 0 && p.fills[n-1].right == left && p.fills[n-1].color == st.fill {
				p.fills[n-1].right = right
			} else {
				p.fills = append(p.fills, run{left: left, right: right, color: st.fill})
			}
		}
		first := mark
		for mark < len(row.Marks) && int(row.Marks[mark].Col) == x {
			mark++
		}
		p.gridCell(left, right, c, st, row.Marks[first:mark], l.ligatures)
	}
}

type strip struct {
	row  int // of the screen
	runs []run
	data []byte
}

type paintFrame struct {
	version    uint64
	cols       int
	reverse    bool
	look       look
	cache      map[uint64]*paintRow
	rows       []*paintRow
	free       []*paintRow
	strips     []strip
	layers     []int // first strip of each paint callback
	firstLabel int   // index in strips where text labels begin
	cursor     cursorPaint
	cut        []run // scratch for a row cut at the cursor or the view's edges
}

// Prepare once at declaration. Cache by identity, not y: scrolling usually
// moves every row, but only the newly written rows need encoding. Retain no
// history and recycle the buffers of rows that scrolled out of the viewport.
func (s *session) prepare() *paintFrame {
	s.follow()
	f := &s.frame
	if f.cache != nil && f.version == s.screen.Version() {
		return f
	}
	cols, rows := s.screen.Size()
	reverse := s.screen.Modes().ReverseVideo
	if f.cache == nil || f.cols != cols || len(f.rows) != rows || f.reverse != reverse {
		*f = paintFrame{cols: cols, reverse: reverse, look: s.look,
			cache: make(map[uint64]*paintRow, rows), rows: make([]*paintRow, rows)}
		if reverse {
			f.look = s.look.reversed()
		}
	}
	f.version = s.screen.Version()
	for y := range f.rows {
		row := s.screen.Row(y)
		p := f.cache[row.ID]
		if p != nil {
			delete(f.cache, row.ID)
		}
		f.rows[y] = p
	}
	for _, p := range f.cache {
		f.free = append(f.free, p)
	}
	clear(f.cache)
	for y, p := range f.rows {
		row := s.screen.Row(y)
		if p == nil {
			if n := len(f.free); n > 0 {
				p, f.free = f.free[n-1], f.free[:n-1]
			} else {
				p = new(paintRow)
			}
			f.rows[y] = p
		}
		if p.item != row.ID || p.version != row.Version {
			p.build(row, &f.look)
		}
		f.cache[row.ID] = p
	}
	f.plan()
	return f
}

// Keep rectangles together instead of interleaving the renderer's shapes
// and labels. Even a maximally fragmented row fits one callback per pass.
// Overflow adds another layer, never a truncated fallback.
func (f *paintFrame) plan() {
	clear(f.strips)
	f.strips = f.strips[:0]
	f.layers = append(f.layers[:0], 0)
	ops, size, lines, spans := 1, 0, 0, 0 // the backdrop
	next := func() {
		f.layers = append(f.layers, len(f.strips))
		ops, size, lines, spans = 0, 0, 0, 0
	}
	const limit = maxPaintOps - tailOps
	for y, row := range f.rows {
		if len(row.fills) == 0 {
			continue
		}
		if ops+len(row.fills) > limit {
			next()
		}
		f.strips = append(f.strips, strip{row: y, runs: row.fills})
		ops += len(row.fills)
	}
	// The selection and a block cursor lie between the fills and the text, with
	// at most one rectangle for each row and one for the cursor.
	f.firstLabel = len(f.strips)
	if ops += len(f.rows) + 1; ops+3 > limit { // and the first row of text
		next()
		ops = len(f.rows) + 1
	}
	for y, row := range f.rows {
		if len(row.labels) == 0 {
			continue
		}
		// One dispatch is charged for each row, and one mono measurement for the
		// layer. The cursor may cut a run into three.
		count := len(row.labels) + 2
		if ops+2 > limit || size+len(row.data) > maxPaintText || spans+count > maxGridRuns || lines == maxGridLines {
			next()
		}
		if lines == 0 {
			ops++
		}
		f.strips = append(f.strips, strip{y, row.labels, row.data})
		ops++
		lines++
		size += len(row.data)
		spans += count
	}
}

// labels is a row's text as it shows now: without what word wrap off scrolled
// out of the view, and in the ground's color under a block cursor. The cached
// row stays whole, so moving the cursor or the view encodes nothing.
func (s *session) labels(line strip) ([]run, []byte) {
	f := &s.frame
	from, to := 0, f.cols
	if s.flow.unwrapped {
		from, to, _ = s.flow.window(line.row, 0, f.cols)
	}
	on, off := -1, -1
	if f.cursor.inverts() && f.cursor.at.Y == line.row {
		on, off = s.cursorSpan(f.cursor)
	}
	if from <= 0 && to >= f.cols && on < 0 {
		return line.runs, line.data
	}
	cut := f.cut[:0]
	add := func(r run, left, right int, color rgba) {
		left, right = max(left, int(r.left)), min(right, int(r.right))
		if left >= right {
			return
		}
		if r.ascii {
			r.start, r.end = r.start+uint16(left)-r.left, r.start+uint16(right)-r.left
			r.left, r.right = uint16(left), uint16(right)
		} else if left != int(r.left) || right != int(r.right) {
			return // half a wide character at the edge of the view
		}
		r.color = color
		cut = append(cut, r)
	}
	for _, r := range line.runs {
		if off <= int(r.left) || on >= int(r.right) {
			add(r, from, to, r.color)
			continue
		}
		if !r.ascii {
			add(r, from, to, f.look.solid)
			continue
		}
		add(r, from, min(to, on), r.color)
		add(r, max(from, on), min(to, off), f.look.solid)
		add(r, max(from, off), to, r.color)
	}
	f.cut = cut
	if len(cut) == 0 {
		return nil, nil
	}
	return cut, line.data[cut[0].start:cut[len(cut)-1].end]
}

func (s *session) paint(dst canvas, at moment, width, height float32) int {
	s.prepare()
	for i := range s.frame.layers {
		if rc := s.paintLayer(dst, at, width, height, i); rc != ok {
			return rc
		}
	}
	return ok
}

func (s *session) paintLayer(dst canvas, at moment, width, height float32, layer int) int {
	f := &s.frame
	if layer == 0 {
		f.cursor = s.placeCursor(at)
		if rc := dst.rect(pixelRect{0, 0, width, height}, f.look.ground); rc != ok {
			return rc
		}
	}
	last := layer+1 == len(f.layers)
	start, end := f.layers[layer], len(f.strips)
	if !last {
		end = f.layers[layer+1]
	}
	if start < f.firstLabel {
		for _, line := range f.strips[start:min(end, f.firstLabel)] {
			for _, r := range line.runs {
				if area, visible := s.cells(line.row, int(r.left), int(r.right)); visible {
					if rc := dst.rect(area, r.color); rc != ok {
						return rc
					}
				}
			}
		}
	}
	// The layer the text begins in, or the last one of a screen without any.
	if start <= f.firstLabel && (last || end > f.firstLabel) {
		if rc := s.paintUnderText(dst); rc != ok {
			return rc
		}
	}
	for i := max(start, f.firstLabel); i < end; i++ {
		line := f.strips[i]
		runs, data := s.labels(line)
		if len(runs) == 0 {
			continue
		}
		// The layout clips the whole canvas. Allow a little space for
		// overhang like termview, without rasterizing unused columns.
		cols := min(f.cols, int(runs[len(runs)-1].right)+1)
		x, y := s.origin(line.row)
		if rc := dst.gridLine(f.rows[line.row].item, x, y, float32(cols)*f.look.cellW+1, runs, data); rc != ok {
			return rc
		}
	}
	if !last {
		return ok
	}
	if rc := s.paintHoverLink(dst); rc != ok {
		return rc
	}
	if rc := s.paintCursor(dst, &f.look, f.cursor); rc != ok {
		return rc
	}
	if rc := s.paintScrollbar(dst, width, height); rc != ok {
		return rc
	}
	if f.cursor.next > 0 {
		return dst.frameIn(f.cursor.next)
	}
	return ok
}

// paintUnderText draws the selection and the block cursor between the
// program's backgrounds and the text.
func (s *session) paintUnderText(dst canvas) int {
	f := &s.frame
	if s.selection.selected {
		for y := range f.rows {
			from, to, selected := s.selection.span(s.screen.LineNumber(y), s.screen.Row(y), f.cols)
			if !selected {
				continue
			}
			if area, visible := s.cells(y, from, to); visible {
				if rc := dst.rect(area, f.look.selection); rc != ok {
					return rc
				}
			}
		}
	}
	if f.cursor.inverts() {
		from, to := s.cursorSpan(f.cursor)
		if area, visible := s.cells(f.cursor.at.Y, from, to); visible {
			return dst.rect(area, f.look.cursor)
		}
	}
	return ok
}
