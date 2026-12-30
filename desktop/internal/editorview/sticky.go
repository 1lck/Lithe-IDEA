package editorview

import (
	"cmp"
	"slices"
	"sort"

	"github.com/vivaui/viva/gfx"
)

// StickyLayout holds only screen placement data, never a second copy of the source.
// Build it once per symbol response, outside the window thread; scrolling only looks up a row.
// Each outer-to-inner scope keeps its own ordered spans. Nested scopes may have the same
// selection line when the server places annotations between an outer range and its selection.
type StickyLayout struct {
	spans []LineSpan
	root  *stickyNode
}

type stickyNode struct {
	span     LineSpan
	children []*stickyNode
}

func buildStickyTree(nodes *[]*stickyNode, span LineSpan) bool {
	children := *nodes
	i := sort.Search(len(children), func(i int) bool { return children[i].span.Last >= span.First })
	if i < len(children) && children[i].span.First <= span.Last {
		if children[i].span == span {
			return false // The server can report one scope more than once.
		}
		if children[i].span.First <= span.First && span.Last <= children[i].span.Last {
			return buildStickyTree(&children[i].children, span)
		}
		return false // Keep crossing or out-of-order ranges out of the parent chain.
	}
	*nodes = slices.Insert(children, i, &stickyNode{span: span})
	return true
}

func stickyPath(root *stickyNode, line int, path *[3]LineSpan, depth int) int {
	if root == nil {
		return depth
	}
	if root.span.First >= 0 {
		if line <= root.span.First || line > root.span.Last {
			return depth
		}
		if depth == len(path) {
			return depth
		}
		path[depth] = root.span
		depth++
	}
	if depth == len(path) {
		return depth
	}
	i := sort.Search(len(root.children), func(i int) bool { return root.children[i].span.Last >= line })
	if i < len(root.children) && line > root.children[i].span.First {
		return stickyPath(root.children[i], line, path, depth)
	}
	return depth
}

// NewStickyLayout takes ownership of the declaration spans (inclusive, zero-based).
// Place the outermost span first, including when a server sends a flat list.
func NewStickyLayout(spans []LineSpan) *StickyLayout {
	if len(spans) == 0 {
		return nil
	}
	slices.SortFunc(spans, func(a, b LineSpan) int {
		if a.First != b.First {
			return cmp.Compare(a.First, b.First)
		}
		return cmp.Compare(b.Last, a.Last)
	})
	layout := &StickyLayout{spans: make([]LineSpan, 0, len(spans)), root: &stickyNode{span: LineSpan{First: -1, Last: -1}}}
	for _, span := range spans {
		if span.First < 0 || span.Last <= span.First {
			continue
		}
		if buildStickyTree(&layout.root.children, span) {
			layout.spans = append(layout.spans, span)
		}
	}
	if len(layout.spans) == 0 {
		return nil
	}
	return layout
}

type stickyState struct {
	layout   *StickyLayout
	revision int
	rows     int
}

// SetStickyLayout binds the current document's placement data to this view only.
func (v *View) SetStickyLayout(layout *StickyLayout, revision int) {
	if v.sticky.layout != layout || v.sticky.revision != revision {
		v.sticky = stickyState{layout: layout, revision: revision}
	}
}

// StickyHit keeps a press or hover on the header from reaching the obscured text,
// fold controls or gutter. Existing selections can still drag through it.
func (v *View) StickyHit(x, y float32) bool {
	return v.sticky.rows > 0 && v.sticky.revision == v.revision && !v.dragging &&
		x >= v.area.X && x < v.textRight && y >= v.area.Y && y < v.area.Y+float32(v.sticky.rows)*v.lineH
}

func (v *View) paintSticky(canvas *gfx.Canvas, look Look, firstRow, lastRow int) {
	s := &v.sticky
	s.rows = 0
	if s.layout == nil || s.revision != v.revision || firstRow == 0 || v.decor.labelled || v.preedit.Composing || v.HasExtraCarets() {
		return
	}
	// Leave the majority of even a very short editor available to the document.
	limit := min(3, int(v.area.Height/(3*v.lineH)), lastRow-firstRow+1)
	if limit <= 0 || v.textRight <= v.textLeft {
		return
	}
	selStart, selEnd := v.Selection()
	// A fractional scroll leaves two source rows partially under each header slot.
	_, caretY, hasCaret := v.caretPoint()
	partial := v.scroll > float32(firstRow)*v.lineH
	visibleFrom, visibleTo := v.visibleCells()
	oldColors, oldBase := v.decor.colorLine, v.decor.colorBase
	lastHeader := -1
	for slot := 0; slot < limit; slot++ {
		line := v.displayRowAt(firstRow + slot).line
		var path [3]LineSpan
		if stickyPath(s.layout.root, line, &path, 0) <= slot {
			break
		}
		span := path[slot]
		header := span.First
		if header <= lastHeader || span.Last >= v.text.LineCount() || v.fold.hides(header) || v.lineRow(header) >= firstRow {
			break
		}
		y := v.area.Y + float32(slot)*v.lineH
		if hasCaret && caretY < y+v.lineH && caretY+v.lineH > y {
			break
		}
		if selStart != selEnd {
			last := line
			if partial && firstRow+slot < lastRow {
				last = v.displayRowAt(firstRow + slot + 1).line
			}
			if selStart <= v.text.LineEnd(last) && selEnd > v.text.LineStart(line) {
				break
			}
		}
		lastHeader = header
		canvas.Fill(gfx.Rect{X: v.area.X, Y: y, Width: v.textRight - v.area.X, Height: v.lineH}, look.Background)
		canvas.Clip(gfx.Rect{X: v.textLeft - textPad, Y: y, Width: v.textRight - v.textLeft + textPad, Height: v.lineH})
		l := v.ref(header)
		part := v.part(l, wrapRow{}, l.size, visibleFrom, visibleTo)
		v.tokens = v.hl.LineForTheme(v.tokens[:0], header, v.theme)
		v.decor.colorLine, v.decor.colorBase = v.lineColors(l.start, l.start+l.size), l.start
		v.paintRow(canvas, part.text, part.base, part.row, visibleFrom, visibleTo, 0, y)
		v.decor.colorLine, v.decor.colorBase = oldColors, oldBase
		canvas.Unclip()
		s.rows++
	}
	if s.rows > 0 {
		ink := look.Subtle
		ink.Alpha *= 0.4
		canvas.Fill(gfx.Rect{X: v.area.X, Y: v.area.Y + float32(s.rows)*v.lineH - 1, Width: v.textRight - v.area.X, Height: 1}, ink)
	}
}
