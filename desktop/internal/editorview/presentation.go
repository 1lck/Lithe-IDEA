package editorview

import (
	"slices"
	"sort"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
)

// Presentation contains native drawing choices already resolved by the owner.
// Its zero value preserves the existing appearance for embedded editor consumers.
type Presentation struct {
	HideLineNumbers    bool
	ShowWhitespace     bool
	CursorStyle        string
	DisableCursorBlink bool
	IndentGuides       bool
	IndentGuideColors  []string
	FocusMode          bool
	TypewriterMode     bool
	ContentPadLeft     float32
	ContentPadRight    float32
	// ContentPadTop and ContentPadBottom scroll with a flowing document.
	ContentPadTop, ContentPadBottom float32
}

func (v *View) SetPresentation(value Presentation) {
	prev := v.presentation
	if !slices.Equal(v.presentation.IndentGuideColors, value.IndentGuideColors) {
		v.indentGuideColors = v.indentGuideColors[:0]
		for _, hex := range value.IndentGuideColors {
			if color, ok := syntax.ParseColor(hex); ok {
				value := uiColor(color)
				value.Alpha = 0.45
				v.indentGuideColors = append(v.indentGuideColors, value)
			}
		}
	}
	v.presentation = value
	if prev.FocusMode != value.FocusMode {
		v.writing.focusValid = false
	}
	if !prev.TypewriterMode && value.TypewriterMode {
		v.writing.typewriterPaused = false
		if v.focused {
			v.writing.typewriterPending = true
		}
	} else if prev.TypewriterMode && !value.TypewriterMode {
		v.writing.typewriterPaused = false
		v.writing.typewriterPending = false
		v.writing.typewriterMotion = wheelAxis{}
		if v.painted {
			v.clampScroll()
		}
	}
}

// SetSearchMatches installs Core's ordered byte ranges for this exact revision.
// A text edit invalidates their paint immediately, before a new worker can answer.
func (v *View) SetSearchMatches(matches []Range) {
	v.searchRanges = append(v.searchRanges[:0], matches...)
	v.searchRevision = v.revision
}

func (v *View) ClearSearchMatches() { v.searchRanges = nil }

func (v *View) paintSearchMatches(canvas *gfx.Canvas, l lineRef, p part, from, to, shift int, y float32, color gfx.Color) {
	if v.searchRevision != v.revision || len(v.searchRanges) == 0 {
		return
	}
	start, end := l.start+p.base, l.start+p.base+len(p.text)
	first := sort.Search(len(v.searchRanges), func(i int) bool { return v.searchRanges[i].End >= start })
	color.Alpha *= 0.45
	for i := first; i < len(v.searchRanges) && v.searchRanges[i].Start <= end; i++ {
		match := v.searchRanges[i]
		lo, hi := v.selectionCells(l, match.Start, match.End)
		if match.Start == match.End {
			lo = v.cellsAt(l, match.Start-l.start)
			hi = lo + 1
		}
		lo, hi = max(lo, from), min(hi, to)
		if hi <= lo {
			continue
		}
		x := v.textLeft + float32(lo-shift)*v.cellW - v.scrollX
		canvas.Fill(gfx.Rect{X: x, Y: y, Width: float32(hi-lo) * v.cellW, Height: v.lineH}, color)
	}
}

// paintProjectedMatches marks the matches in a rendered block. They go over the
// block, since a code block and a table paint their own background.
func (v *View) paintProjectedMatches(canvas *gfx.Canvas, area gfx.Rect, ab activeDocBlock, e *docBlockEntry, color gfx.Color) {
	if v.searchRevision != v.revision || len(v.searchRanges) == 0 || e.projection == nil || e.view == nil {
		return
	}
	start, end := v.text.LineStart(ab.startLine), v.lineEnd(ab.endLine)
	first := sort.Search(len(v.searchRanges), func(i int) bool { return v.searchRanges[i].End > start })
	color.Alpha *= 0.45
	for _, match := range v.searchRanges[first:] {
		if match.Start >= end {
			return
		}
		from := e.projection.VisibleOffset(max(match.Start, start) - start)
		to := e.projection.VisibleOffset(min(match.End, end) - start)
		left, ok := e.view.CaretAt(from)
		if !ok || to <= from {
			continue // in hidden source, such as the address of a link
		}
		fill := func(right gfx.Rect) {
			top, bottom := max(left.Y, area.Y), min(left.Bottom(), area.Bottom())
			if right.X > left.X && bottom > top {
				canvas.Fill(gfx.Rect{X: left.X, Y: top, Width: right.X - left.X, Height: bottom - top}, color)
			}
		}
		last := left
		for at := from + 1; at <= to; at++ {
			caret, ok := e.view.CaretAt(at)
			if !ok {
				break
			}
			if caret.Y != left.Y {
				fill(last)
				left = caret
			}
			last = caret
		}
		fill(last)
	}
}

func (v *View) paintConfiguredCaret(canvas *gfx.Canvas, x, y float32, color gfx.Color) {
	v.paintConfiguredCaretHeight(canvas, x, y, v.lineH, color)
}

func (v *View) paintConfiguredCaretHeight(canvas *gfx.Canvas, x, y, height float32, color gfx.Color) {
	if height <= 0 {
		height = v.lineH
	}
	rect := gfx.Rect{X: float32(int(x + 0.5)), Y: y, Width: 2, Height: height}
	switch v.presentation.CursorStyle {
	case "block":
		rect.Width = v.cellW
		color.Alpha *= 0.6
	case "underline":
		rect.Width = v.cellW
		rect.Y += height - 2
		rect.Height = 2
	}
	canvas.Fill(rect, color)
}

func (v *View) paintWhitespace(canvas *gfx.Canvas, r rune, cells, width, shift int, y float32) {
	if !v.presentation.ShowWhitespace || (r != ' ' && r != '\t') {
		return
	}
	color := v.whitespaceColor
	if v.writing.rowDimAlpha > 0 && v.writing.rowDimAlpha < 1 {
		color.Alpha *= v.writing.rowDimAlpha
	}
	x := v.textLeft + float32(cells-shift)*v.cellW - v.scrollX
	if r == ' ' {
		canvas.Fill(gfx.Rect{X: x + v.cellW/2 - 0.75, Y: y + v.lineH/2 - 0.75, Width: 1.5, Height: 1.5}, color)
	} else {
		canvas.Fill(gfx.Rect{X: x + 2, Y: y + v.lineH/2, Width: max(float32(width)*v.cellW-4, 1), Height: 1}, color)
		canvas.Fill(gfx.Rect{X: x + float32(width)*v.cellW - 4, Y: y + v.lineH/2 - 2, Width: 1, Height: 5}, color)
	}
}
