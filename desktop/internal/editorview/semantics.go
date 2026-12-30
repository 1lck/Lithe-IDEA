package editorview

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
)

// PositionAt is the zero-based line and UTF-16 column of the character edge
// nearest the window point (x, y). The second result is false before the view
// has painted, when it has no geometry to map the point through.
func (v *View) PositionAt(x, y float32) (line, column int, ok bool) {
	if !v.painted {
		return 0, 0, false
	}
	offset := v.offsetAt(x, y)
	line = v.text.LineOf(offset)
	return line, v.utf16Units(v.text.LineStart(line), offset), true
}

// CharAt is the zero-based line and UTF-16 column of the character whose
// glyph cell contains the window point (x, y). Unlike PositionAt, it returns
// false when the point is outside the text area, on the gutter, on a virtual
// inlay hint or doc block, past the end of a line, or below the last line.
func (v *View) CharAt(x, y float32) (line, column int, ok bool) {
	if !v.painted || v.cellW <= 0 || v.lineH <= 0 {
		return 0, 0, false
	}
	if x < v.textLeft || x >= v.textRight || y < v.area.Y || y >= v.area.Y+v.area.Height {
		return 0, 0, false
	}
	row := int(math.Floor(float64((y - v.area.Y + v.scroll) / v.lineH)))
	if row < 0 || row >= v.rowCount() {
		return 0, 0, false
	}
	dr := v.displayRowAt(row)
	if dr.kind == displayDocBlock {
		return 0, 0, false
	}
	cells := (x - v.textLeft + v.scrollX) / v.cellW
	if cells < 0 {
		return 0, 0, false
	}
	l := v.ref(dr.line)
	rows := v.rowsOf(l)
	if len(rows) == 0 {
		return 0, 0, false
	}
	sub := min(max(dr.sub, 0), len(rows)-1)
	from := rows[sub].at
	to := l.size
	if sub+1 < len(rows) {
		to = rows[sub+1].at
	}
	byteCol, hit := v.charColumnInRow(l, from, to, rows[sub].cells, float32(rows[sub].cells)+cells)
	if !hit {
		return 0, 0, false
	}
	return dr.line, v.utf16Units(l.start, l.start+byteCol), true
}

func (v *View) charColumnInRow(l lineRef, from, to, startCells int, targetCells float32) (int, bool) {
	if !l.long {
		if hints := v.lineInlayHints(l.line); len(hints) > 0 {
			for _, hint := range hints {
				if hint.byteCol < from || hint.cell < startCells {
					continue
				}
				if hint.byteCol >= to {
					break
				}
				if targetCells < float32(hint.cell) {
					return charColumnInSlice(l.text, from, hint.byteCol, startCells, targetCells)
				}
				if targetCells < float32(hint.cell+hint.cells) {
					return 0, false
				}
				from, startCells = hint.byteCol, hint.cell+hint.cells
			}
		}
		return charColumnInSlice(l.text, from, to, startCells, targetCells)
	}
	at, sum := from, startCells
	if stop := v.stopAt(l, to-1, int(max(targetCells, 0))); stop.at > from {
		at, sum = stop.at, stop.cells
	}
	col, hit := 0, false
	v.text.Chunks(l.start+at, l.start+to, func(chunk string) bool {
		for i := 0; i < len(chunk); {
			r, size := rune(chunk[i]), 1
			if r >= utf8.RuneSelf {
				r, size = utf8.DecodeRuneInString(chunk[i:])
			}
			if r == '\r' && at == l.size-1 {
				return false
			}
			w := runeCells(r, sum)
			if targetCells >= float32(sum) && targetCells < float32(sum+w) {
				col, hit = at, true
				return false
			}
			sum += w
			at += size
			i += size
		}
		return true
	})
	return col, hit
}

func charColumnInSlice(text string, from, to, startCells int, targetCells float32) (int, bool) {
	at := startCells
	for i, r := range text[from:to] {
		i += from
		if r == '\r' && i == len(text)-1 {
			return 0, false
		}
		w := runeCells(r, at)
		if targetCells >= float32(at) && targetCells < float32(at+w) {
			return i, true
		}
		at += w
	}
	return 0, false
}

// CaretRect is the caret's cell in window coordinates, for placing a popup next
// to it. The second result is false before the view has painted or when the
// caret's line is hidden by a fold.
func (v *View) CaretRect() (gfx.Rect, bool) {
	if r, ok := v.projectedCaret(v.caret); ok {
		return r, true
	}
	if !v.painted || v.cellW <= 0 || v.lineH <= 0 {
		return gfx.Rect{}, false
	}
	x, y, ok := v.caretPoint()
	if !ok {
		return gfx.Rect{}, false
	}
	return gfx.Rect{X: x, Y: y, Width: v.cellW, Height: v.lineH}, true
}

// SelectionBounds spans visible display rows, including soft wraps, in window coordinates.
// Only the two ends are measured, independent of how many lines the selection covers.
func (v *View) SelectionBounds() (gfx.Rect, bool) {
	if !v.painted || v.lineH <= 0 || v.anchor == v.caret || v.dragging {
		return gfx.Rect{}, false
	}
	start, end := v.Selection()
	startLine := v.ref(v.text.LineOf(start))
	endLine := v.ref(v.text.LineOf(end))
	startRows := v.rowsOf(startLine)
	endRows := v.rowsOf(endLine)
	if len(startRows) == 0 || len(endRows) == 0 {
		return gfx.Rect{}, false
	}
	x, _, ok := v.caretPoint()
	if !ok {
		return gfx.Rect{}, false
	}
	top := max(v.area.Y, v.area.Y+float32(v.lineRow(startLine.line)+rowIndex(startRows, start-startLine.start))*v.lineH-v.scroll)
	bottom := min(v.area.Bottom(), v.area.Y+float32(v.lineRow(endLine.line)+rowIndex(endRows, end-endLine.start)+1)*v.lineH-v.scroll)
	if r, ok := v.projectedCaret(start); ok {
		top = max(v.area.Y, r.Y)
	}
	if r, ok := v.projectedCaret(end); ok {
		bottom = min(v.area.Bottom(), r.Bottom())
	}
	return gfx.Rect{X: x, Y: top, Height: bottom - top}, bottom > top
}

// ByteOffset resolves a zero-based LSP line and UTF-16 column against the live
// text. A column past the line clamps to its end and a column inside a surrogate
// pair snaps to the start of that rune, which is the position LSP itself names.
func (v *View) ByteOffset(line, utf16Column int) (int, bool) {
	if line < 0 || line >= v.text.LineCount() {
		return 0, false
	}
	start, end := v.text.LineStart(line), v.text.LineEnd(line)
	offset := start
	remaining := max(utf16Column, 0)
	v.text.Chunks(start, end, func(chunk string) bool {
		for len(chunk) > 0 && remaining > 0 {
			r, size := utf8.DecodeRuneInString(chunk)
			units := 1
			if r > 0xffff {
				units = 2
			}
			if units > remaining {
				return false
			}
			remaining -= units
			offset += size
			chunk = chunk[size:]
		}
		return remaining > 0
	})
	return offset, true
}

// SelectionUTF16 is the selection as zero-based start and end positions with UTF-16
// columns. The second result is false when nothing is selected.
func (v *View) SelectionUTF16() (startLine, startColumn, endLine, endColumn int, ok bool) {
	start, end := v.Selection()
	if start == end {
		return 0, 0, 0, 0, false
	}
	startLine = v.text.LineOf(start)
	endLine = v.text.LineOf(end)
	startColumn = v.utf16Units(v.text.LineStart(startLine), start)
	endColumn = v.utf16Units(v.text.LineStart(endLine), end)
	return startLine, startColumn, endLine, endColumn, true
}

// IndentSettings is the indentation the editor inserts for Tab: the indent unit detected
// from the document (a tab, or four spaces when spaces lead or nothing indents). A
// tab-indented document reports the editor's tab stop width as the tab size.
func (v *View) IndentSettings() (size int, insertSpaces bool) {
	switch v.indentUnit {
	case "\t":
		return tabSize, false
	case "":
		return tabSize, true
	}
	return len(v.indentUnit), true
}

// TextSnapshot returns immutable text without copying the document on the UI thread.
func (v *View) TextSnapshot() rope.Rope { return v.text }

// TextChange is a native editor replacement prepared off the window thread.
// Core has already validated the semantic edit; this only avoids replacing
// unchanged text when applying its result to the view.
type TextChange struct {
	start, end int
	text       string
	caret      int
}

// PrepareTextChange finds the changed span with the editor's existing rope diff.
// It may scan the document and must run away from the window thread.
func PrepareTextChange(before rope.Rope, text string, caret int) TextChange {
	after := rope.FromString(text)
	start, end, afterEnd := rope.Diff(before, after)
	return TextChange{start: start, end: end, text: strings.Clone(text[start:afterEnd]), caret: caret}
}

// ApplyTextChange applies a prepared replacement as one undoable edit. The
// caller verifies the document revision still matches the snapshot.
func (v *View) ApplyTextChange(change TextChange) bool {
	if v.preedit.Composing {
		return false
	}
	v.edit(change.start, change.end, change.text, editOther)
	offset := min(max(change.caret, 0), v.text.Len())
	for offset > 0 && offset < v.text.Len() && !utf8.RuneStart(v.text.ByteAt(offset)) {
		offset--
	}
	v.anchor, v.caret = offset, offset
	v.lastKind = editOther
	v.moved()
	return true
}

// SetSemantic lays a language server's semantic tokens, which describe text, over the syntax
// colors. It is safe to call off the window thread: the tokens are sorted and converted before
// the highlighter's lock is taken. It reports false, laying nothing, when the view's text is no
// longer text, so an answer for an edited document never colors the new one.
func (v *View) SetSemantic(text rope.Rope, legend *syntax.SemanticLegend, tokens []syntax.SemanticToken) bool {
	return v.hl.SetSemantic(text, legend, tokens)
}

// PrepareSemantic converts tokens for text on a worker, for SetPreparedSemantic to apply on the
// window thread.
func PrepareSemantic(text rope.Rope, legend *syntax.SemanticLegend, tokens []syntax.SemanticToken) syntax.PreparedSemantic {
	return syntax.PrepareSemantic(text, legend, tokens)
}

// SetPreparedSemantic applies tokens prepared by PrepareSemantic. It takes no time in proportion
// to the tokens, and reports false, laying nothing, when the view's text is no longer the text
// they were prepared for.
func (v *View) SetPreparedSemantic(prepared syntax.PreparedSemantic) bool {
	return v.hl.SetPreparedSemantic(prepared)
}

// ClearSemantic drops the semantic colors, as when the language server stops.
func (v *View) ClearSemantic() { v.hl.ClearSemantic() }

// SyntaxLine appends the tokens of line, lexical and semantic, to dst. It is for tests and
// diagnostics: painting reads the same tokens through the highlighter directly.
func (v *View) SyntaxLine(dst []syntax.Token, line int) []syntax.Token { return v.hl.Line(dst, line) }

// SetIndentUnit sets what Tab inserts from now on: a tab ("\t") or a run of spaces. Any other
// value is ignored, so a caller cannot leave the view with an unusable unit.
func (v *View) SetIndentUnit(unit string) {
	if unit == "\t" || (unit != "" && strings.Trim(unit, " ") == "") {
		v.indentUnit = unit
	}
}
