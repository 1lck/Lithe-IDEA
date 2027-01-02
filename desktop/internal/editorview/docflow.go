package editorview

import (
	"math"
	"sort"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

// DocBlockFlow places one block in a flowing document, in which rendered
// blocks take their own pixel height instead of whole editor rows. It only
// applies while DocBlockCallbacks.Flow is set.
type DocBlockFlow struct {
	// Spacer marks source lines that only separate blocks. They take Height
	// pixels, hold no text, and the caret steps over them. A caret put on one
	// by an edit shows the line again.
	Spacer bool
	Height float32
	// Before is the room above the block's content, which the host may paint.
	Before float32
	// InsetLeft and InsetRight narrow the block's text column.
	InsetLeft, InsetRight float32
}

// DocBlockLayout is a block about to be laid out. The host may change Style and
// the entries of Doc.Blocks, which are restored after the layout.
type DocBlockLayout struct {
	StartLine  int
	Width      float32
	Doc        *markdown.Document
	Style      *components.MarkdownStyle
	Projection DocProjection
}

// DocBlockPaint describes a block to DocBlockCallbacks.PaintBlock. Bounds
// covers the full text column and the room above the block. Content is where
// the block's own layout is painted.
type DocBlockPaint struct {
	StartLine, EndLine int
	Bounds, Content    gfx.Rect
	View               *components.MarkdownView
	Doc                *markdown.Document
	Projection         DocProjection
	Spacer, Dimmed     bool
	// Over is false before the text is painted and true after it.
	Over bool
}

const (
	docFlowMaxBytes   = 2 << 20
	docFlowMaxEntries = 192
)

// rowTop is the content y of the top of a display row. Rows are lineH tall
// except for the blocks of a flowing document.
func (v *View) rowTop(row int) float32 {
	y := float32(row) * v.lineH
	if !v.docs.cb.Flow {
		return y
	}
	y += v.presentation.ContentPadTop
	a := v.docs.active
	i := sort.Search(len(a), func(k int) bool { return a[k].displayStartRow >= row })
	if i < len(a) && a[i].displayStartRow == row {
		return y + a[i].shift
	}
	if i > 0 {
		y += a[i-1].shift + a[i-1].height - float32(a[i-1].rows)*v.lineH
	}
	return y
}

// contentRowAt is the display row at content y. Like a plain division it is not
// limited to the rows there are.
func (v *View) contentRowAt(y float32) int {
	lineH := max(v.lineH, 1)
	if !v.docs.cb.Flow {
		return int(y / lineH)
	}
	y -= v.presentation.ContentPadTop
	if y < 0 {
		return 0
	}
	a := v.docs.active
	i := sort.Search(len(a), func(k int) bool {
		return float32(a[k].displayStartRow)*lineH+a[k].shift+a[k].height > y
	})
	if i < len(a) && y >= float32(a[i].displayStartRow)*lineH+a[i].shift {
		return a[i].displayStartRow
	}
	shift := float32(0)
	first := 0
	if i > 0 {
		shift = a[i-1].shift + a[i-1].height - float32(a[i-1].rows)*lineH
		first = a[i-1].displayStartRow + a[i-1].rows
	}
	row := max(int((y-shift)/lineH), first)
	if i < len(a) {
		row = min(row, a[i].displayStartRow-1)
	}
	return row
}

// contentHeight is how tall all the rows are together.
func (v *View) contentHeight() float32 {
	h := float32(v.rowCount()) * v.lineH
	if !v.docs.cb.Flow {
		return h
	}
	if n := len(v.docs.active); n > 0 {
		last := v.docs.active[n-1]
		h += last.shift + last.height - float32(last.rows)*v.lineH
	}
	return h + v.presentation.ContentPadTop + v.presentation.ContentPadBottom
}

// flowHeight is the painted height of a measured block.
func (v *View) flowHeight(e *docBlockEntry) float32 {
	if !v.docs.cb.Flow {
		return float32(e.measuredRows) * v.lineH
	}
	if e.flow.Spacer {
		return max(e.flow.Height, 0)
	}
	return e.flow.Before + e.measuredHeight
}

// setFlow applies a candidate's placement.
func (e *docBlockEntry) setFlow(f DocBlockFlow) {
	if e.flow.InsetLeft != f.InsetLeft || e.flow.InsetRight != f.InsetRight {
		e.measuredWidth = 0
	}
	e.flow = f
	if f.Spacer {
		e.measuredRows = 1
	}
}

// DocCaretSnapper is an optional interface implemented by DocProjections that
// hide a block's markers for good. SnapCaret moves a block-local offset inside
// a hidden marker to the text it belongs to.
type DocCaretSnapper interface {
	SnapCaret(source int) int
}

// snapHiddenMarker keeps a caret out of the markers a flowing document hides.
func (v *View) snapHiddenMarker(at int) int {
	i := v.activeDocBlockAtLine(v.text.LineOf(at))
	if i < 0 {
		return at
	}
	ab := v.docs.active[i]
	snapper, ok := v.docs.blocks[ab.blockIdx].projection.(DocCaretSnapper)
	if !ok {
		return at
	}
	start := v.text.LineStart(ab.startLine)
	return start + min(max(snapper.SnapCaret(at-start), 0), v.lineEnd(ab.endLine)-start)
}

// TextOffsetNear resolves a caret target at to where text can go, as seen from
// from: past the blank lines between blocks and out of hidden markers.
func (v *View) TextOffsetNear(from, at int) int {
	at = min(max(at, 0), v.text.Len())
	if !v.docs.cb.Flow {
		return at
	}
	return v.snapHiddenMarker(v.skipSpacers(from, at))
}

// spacerAt reports the spacer block hiding a source line, or -1.
func (v *View) spacerAt(line int) int {
	if !v.docs.cb.Flow {
		return -1
	}
	i := v.activeDocBlockAtLine(line)
	if i < 0 || !v.docs.blocks[v.docs.active[i].blockIdx].flow.Spacer {
		return -1
	}
	return i
}

// skipSpacers moves a caret target that lands between two blocks on to the
// next place text can go, in the direction the caret is travelling.
func (v *View) skipSpacers(from, to int) int {
	at := to
	for range 64 {
		i := v.spacerAt(v.text.LineOf(at))
		if i < 0 {
			return at
		}
		ab := v.docs.active[i]
		if to < from {
			if ab.startLine <= v.fold.hiddenPrefix {
				return from
			}
			at = v.lineEnd(ab.startLine - 1)
			continue
		}
		if ab.endLine+1 >= v.text.LineCount() {
			return from
		}
		at = v.text.LineStart(ab.endLine + 1)
	}
	return at
}

// flowSpacerHit resolves a press between two blocks to the nearer one.
func (v *View) flowSpacerHit(row int, y float32) int {
	rows := v.rowCount()
	isSpacer := func(r int) bool {
		dr := v.displayRowAt(r)
		return dr.kind == displayDocBlock && v.docs.blocks[v.docs.active[dr.block].blockIdx].flow.Spacer
	}
	if row < 0 || row >= rows || !isSpacer(row) {
		return row
	}
	above, below := row, row
	for above >= 0 && isSpacer(above) {
		above--
	}
	for below < rows && isSpacer(below) {
		below++
	}
	if above < 0 && below >= rows {
		return row
	}
	if below >= rows {
		return above
	}
	if above < 0 {
		return below
	}
	mid := (v.rowTop(above+1) + v.rowTop(below)) / 2
	if y < mid {
		return above
	}
	return below
}

// pageFlow moves the view and the caret by one page of pixels.
func (v *View) pageFlow(dir int, extend bool) {
	page := max(v.area.Height-v.lineH, v.lineH) * float32(dir)
	y := v.rowTop(v.caretRow())
	goalX := v.goalX
	if goalX < 0 {
		goalX = v.textLeft
		if x, _, ok := v.caretPoint(); ok {
			goalX = x
		}
	}
	target := min(max(v.contentRowAt(y+page), 0), max(v.rowCount()-1, 0))
	v.scroll += page
	v.moveVerticalToRow(target, dir, goalX, extend)
	v.clampScroll()
}

// layoutFlowBlock lets the host restyle one block for its layout. The document
// it edits is only borrowed: the block is restored afterwards, because editing
// projections still describe the source.
func (v *View) layoutFlowBlock(canvas *gfx.Canvas, e *docBlockEntry, style components.MarkdownStyle, width float32) float32 {
	if !v.docs.cb.Flow {
		return e.view.Layout(canvas, style, &e.doc, width)
	}
	width = max(width-e.flow.InsetLeft-e.flow.InsetRight, 40)
	if v.docs.cb.LayoutBlock == nil || len(e.doc.Blocks) == 0 {
		return e.view.Layout(canvas, style, &e.doc, width)
	}
	v.docs.savedBlocks = append(v.docs.savedBlocks[:0], e.doc.Blocks...)
	v.docs.cb.LayoutBlock(canvas, DocBlockLayout{
		StartLine: e.startLine, Width: width, Doc: &e.doc, Style: &style, Projection: e.projection,
	})
	height := e.view.Layout(canvas, style, &e.doc, width)
	e.doc.Blocks = append(e.doc.Blocks[:0], v.docs.savedBlocks...)
	clear(v.docs.savedBlocks)
	return height
}

func (v *View) paintFlowBlock(canvas *gfx.Canvas, ab activeDocBlock, top float32, dimmed, over bool) {
	if !v.docs.cb.Flow || v.docs.cb.PaintBlock == nil {
		return
	}
	e := &v.docs.blocks[ab.blockIdx]
	x, width := v.textLeft-v.scrollX, v.docContentWidth()
	v.docs.cb.PaintBlock(canvas, DocBlockPaint{
		StartLine: ab.startLine, EndLine: ab.endLine,
		Bounds: gfx.Rect{X: x, Y: top, Width: width, Height: ab.height},
		Content: gfx.Rect{
			X: x + e.flow.InsetLeft, Y: top + e.flow.Before,
			Width:  max(width-e.flow.InsetLeft-e.flow.InsetRight, 0),
			Height: max(ab.height-e.flow.Before, 0),
		},
		View: e.view, Doc: &e.doc, Projection: e.projection, Spacer: e.flow.Spacer, Dimmed: dimmed, Over: over,
	})
}

func flowHeightKey(rows int, height float32) int {
	return rows<<32 | int(math.Float32bits(height))
}

// flowAnchorOffset keeps a scroll position inside a block whose height may
// have changed. A flowing document also keeps the room above its first block.
func (v *View) flowAnchorOffset(offset, height float32) float32 {
	if v.docs.cb.Flow {
		return min(offset, height)
	}
	return min(max(offset, 0), height)
}
