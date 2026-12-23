package main

import (
	"strings"
	"unicode/utf8"

	"lithe.local/mottyterminal/internal/term"
)

const (
	cellWidth  = 10
	cellHeight = 22
	// Viva capi/paint.go and capi/contract.go, per paint callback.
	maxPaintOps  = 1024
	maxPaintText = 64 << 10
	// At most 500 visible rows. Keep each row intact for stable identity.
	maxGridLines = 500
	maxGridRuns  = 32768
)

type rgb = [3]uint8

var (
	foreground          = rgb{222, 230, 240}
	background          = rgb{23, 29, 39}
	selectionColor      = rgb{48, 86, 138}
	linkUnderlineColor  = rgb{133, 188, 255}
	scrollbarTrackColor = rgb{34, 42, 54}
	scrollbarThumbColor = rgb{112, 126, 148}
	palette             = [16]rgb{
		{24, 28, 36}, {237, 103, 110}, {141, 203, 130}, {232, 190, 98},
		{101, 159, 232}, {188, 139, 211}, {94, 198, 202}, {203, 211, 220},
		{106, 116, 132}, {255, 132, 135}, {167, 228, 153}, {255, 218, 132},
		{133, 188, 255}, {216, 165, 245}, {134, 222, 224}, {255, 255, 255},
	}
)

func resolve(c term.Color, fallback rgb) rgb {
	switch c.Kind() {
	case term.TrueColor:
		r, g, b := c.Components()
		return rgb{r, g, b}
	case term.PaletteColor:
		r, g, b := term.Resolve(c.Index(), &palette)
		return rgb{r, g, b}
	}
	return fallback
}

type canvas interface {
	rect(x, y, w, h int, color rgb) int
	text(x, y, w int, color rgb, bold bool, data []byte) int
}

type gridCanvas interface {
	canvas
	gridLine(item uint64, y, width int, runs []run, data []byte) int
}

const (
	gridItalic = 1 << iota
	gridUnderline
	gridStrike
	gridLigatures
)

type style struct {
	fg, bg rgb
	bold   bool
}

func cellStyle(c term.Cell, reverse bool) style {
	fg, bg := resolve(c.FG, foreground), resolve(c.BG, background)
	if reverse != (c.Attr&term.Inverse != 0) {
		fg, bg = bg, fg
	}
	return style{fg, bg, c.Attr&term.Bold != 0}
}

// A row has at most 1000 cells and 32 marks. Offsets refer to owned UTF-8,
// never to Motty's borrowed cells or a previous paint callback's context.
type run struct {
	left, right uint16 // half-open cell coordinates
	start, end  uint16 // byte range, empty for backgrounds
	color       rgb
	bold        bool
	flags       uint8
	dim         bool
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
func (p *paintRow) gridCell(left, right uint16, c term.Cell, st style, marks []term.Mark) {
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
	dim := c.Attr&term.Dim != 0
	ascii := right == left+1 && c.R >= ' ' && c.R < 127 && len(marks) == 0
	if n := len(p.labels); ascii && n > 0 {
		last := &p.labels[n-1]
		if last.right == left && last.color == st.fg && last.bold == st.bold && last.dim == dim &&
			last.flags&^gridLigatures == flags && (last.flags&gridLigatures != 0 || last.end-last.start == 1) {
			p.data = append(p.data, byte(c.R))
			last.right, last.end, last.flags = right, uint16(len(p.data)), flags|gridLigatures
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
		color: st.fg, bold: st.bold, flags: flags, dim: dim})
}

func (p *paintRow) build(row term.Row, reverse bool, bg rgb, grid bool) {
	p.item, p.version = row.ID, row.Version
	p.fills, p.labels, p.data = p.fills[:0], p.labels[:0], p.data[:0]
	var prev style
	var prevWide, prevOver bool
	mark := 0
	// Used includes erased cells carrying a background. Nothing beyond it
	// needs even a style lookup, including on a freshly recycled line.
	for x, c := range row.Cells[:row.Used] {
		if c.Attr&term.WideTail != 0 {
			continue
		}
		wide := c.Attr&term.WideHead != 0
		left, right := uint16(x), uint16(x+1)
		if wide {
			right++
		}
		st := cellStyle(c, reverse)
		if st.bg != bg {
			if n := len(p.fills); n > 0 && p.fills[n-1].right == left && p.fills[n-1].color == st.bg {
				p.fills[n-1].right = right
			} else {
				p.fills = append(p.fills, run{left: left, right: right, color: st.bg})
			}
		}
		first := mark
		for mark < len(row.Marks) && int(row.Marks[mark].Col) == x {
			mark++
		}
		if grid {
			p.gridCell(left, right, c, st, row.Marks[first:mark])
			continue
		}
		if c.R == 0 || c.Attr&term.Hidden != 0 || (c.R == ' ' && first == mark) {
			continue
		}
		// Re-anchor after gaps, style and width changes. Viva's proportional
		// spaces must not position the next column or a double-width run.
		// The pinned macOS UI font can advance farther than 10 px for
		// these single-cell letters (notably m/W). A long label of them
		// would clip whole trailing characters. Anchor those individually,
		// and periodically reset the origin for narrower proportional runs.
		over := !wide && (c.R > 127 || strings.ContainsRune("%&@CDGHMNOQUWmw", c.R) ||
			(st.bold && strings.ContainsRune("04689ABKRVXY", c.R)))
		n := len(p.labels)
		if n == 0 || p.labels[n-1].right != left || st != prev || wide != prevWide || over || prevOver ||
			right-p.labels[n-1].left > 16 {
			p.labels = append(p.labels, run{left: left, start: uint16(len(p.data)), color: st.fg, bold: st.bold})
		}
		prev, prevWide, prevOver = st, wide, over
		p.data = utf8.AppendRune(p.data, c.R)
		for _, m := range row.Marks[first:mark] {
			p.data = utf8.AppendRune(p.data, m.R)
		}
		label := &p.labels[len(p.labels)-1]
		label.right, label.end = right, uint16(len(p.data))
	}
}

type strip struct {
	y    int
	runs []run
	data []byte
}

type paintFrame struct {
	version    uint64
	cols       int
	reverse    bool
	base       style
	cache      map[uint64]*paintRow
	rows       []*paintRow
	free       []*paintRow
	strips     []strip
	layers     []int // first strip of each paint callback
	firstLabel int   // index in strips where text labels begin
}

// Prepare once at declaration. Cache by identity, not y: scrolling usually
// moves every row, but only the newly written rows need encoding. Retain no
// history and recycle the buffers of rows that scrolled out of the viewport.
func (s *session) prepare() *paintFrame {
	f := &s.frame
	if f.cache != nil && f.version == s.screen.Version() {
		return f
	}
	cols, rows := s.screen.Size()
	reverse := s.screen.Modes().ReverseVideo
	if f.cols != cols || len(f.rows) != rows || f.reverse != reverse {
		*f = paintFrame{cols: cols, reverse: reverse, base: cellStyle(term.Cell{}, reverse),
			cache: make(map[uint64]*paintRow, rows), rows: make([]*paintRow, rows)}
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
			p.build(row, reverse, f.base.bg, s.grid)
		}
		f.cache[row.ID] = p
	}
	f.plan(s.grid)
	return f
}

// Keep rectangles together instead of interleaving the renderer's shapes
// and labels. Even a maximally fragmented row fits one callback per pass.
// Overflow adds another layer, never a plain-text or truncated fallback.
func (f *paintFrame) plan(grid bool) {
	clear(f.strips)
	f.strips = f.strips[:0]
	f.layers = append(f.layers[:0], 0)
	ops, size, lines, spans := 1, 0, 0, 0 // backdrop; reserve one op for the cursor
	add := func(y int, runs []run, data []byte) {
		if len(runs) == 0 {
			return
		}
		cost, count := len(runs), 0
		if grid && len(data) > 0 {
			// A single grid dispatch is charged per row, plus one
			// mono measurement for the layer's first row.
			cost, count = 1, len(runs)
			if lines == 0 {
				cost++
			}
		}
		if ops+cost > maxPaintOps-1 || size+len(data) > maxPaintText ||
			spans+count > maxGridRuns || lines == maxGridLines {
			f.layers = append(f.layers, len(f.strips))
			ops, size, lines, spans = 0, 0, 0, 0
			if count != 0 {
				cost = 2
			}
		}
		f.strips = append(f.strips, strip{y * cellHeight, runs, data})
		ops += cost
		size += len(data)
		if count != 0 {
			lines++
			spans += count
		}
	}
	for y, row := range f.rows {
		add(y, row.fills, nil)
	}
	f.firstLabel = len(f.strips)
	for y, row := range f.rows {
		add(y, row.labels, row.data)
	}
}

func (s *session) paint(dst canvas, width, height int) int {
	s.prepare()
	for i := range s.frame.layers {
		if rc := s.paintLayer(dst, width, height, i); rc != 0 {
			return rc
		}
	}
	return 0
}

func (s *session) paintLayer(dst canvas, width, height, layer int) int {
	f := &s.frame
	if layer == 0 {
		if rc := dst.rect(0, 0, width, height, f.base.bg); rc != 0 {
			return rc
		}
	}
	last := layer+1 == len(f.layers)
	end := len(f.strips)
	if !last {
		end = f.layers[layer+1]
	}
	start := f.layers[layer]
	selectionDrawn := false
	drawSelection := func() int {
		selectionDrawn = true
		return s.paintSelection(dst, width, height)
	}
	for i := start; i < end; i++ {
		if i == f.firstLabel && !selectionDrawn {
			if rc := drawSelection(); rc != 0 {
				return rc
			}
		}
		line := f.strips[i]
		if line.y >= height {
			continue
		}
		if s.grid && len(line.data) > 0 {
			// The layout clips the whole canvas. Allow a little space for
			// overhang like termview, without rasterizing unused columns.
			cols := min(f.cols, int(line.runs[len(line.runs)-1].right)+1)
			item := f.rows[line.y/cellHeight].item
			if rc := dst.(gridCanvas).gridLine(item, line.y, cols*cellWidth+1, line.runs, line.data); rc != 0 {
				return rc
			}
			continue
		}
		for _, r := range line.runs {
			x, w := int(r.left)*cellWidth, int(r.right-r.left)*cellWidth
			if x >= width {
				break
			}
			var rc int
			if r.end == 0 {
				rc = dst.rect(x, line.y, w, cellHeight, r.color)
			} else {
				rc = dst.text(x, line.y, w, r.color, r.bold, line.data[r.start:r.end])
			}
			if rc != 0 {
				return rc
			}
		}
	}
	if last && f.firstLabel == len(f.strips) && !selectionDrawn {
		if rc := drawSelection(); rc != 0 {
			return rc
		}
	}
	if last {
		if rc := s.paintHoverLink(dst, width, height); rc != 0 {
			return rc
		}
		cursor := s.screen.Cursor()
		if cursor.Visible && s.view.focused && !s.ended {
			x, y := cursor.X*cellWidth, cursor.Y*cellHeight
			var rc int
			if cursor.Style == term.CursorBar {
				rc = dst.rect(x, y, 2, cellHeight, f.base.fg)
			} else {
				// Use an underline for block too, so the glyph stays legible.
				rc = dst.rect(x, y+cellHeight-2, cellWidth, 2, f.base.fg)
			}
			if rc != 0 {
				return rc
			}
		}
		if rc := s.paintScrollbar(dst, width, height); rc != 0 {
			return rc
		}
	}
	return 0
}
