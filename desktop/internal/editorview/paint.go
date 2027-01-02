package editorview

import (
	"math"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
)

const (
	// gutterPad is the room on each side of the line numbers, and textPad the room between
	// the gutter and the text.
	gutterPad = float32(12)
	textPad   = float32(8)
	// barWidth is the thickness of a scrollbar's thumb, and barMin its least length. See
	// scrollbar.go.
	barWidth = float32(5)
	barMin   = float32(24)
	// prepareMargin is how many lines past the screen the highlighter colors ahead.
	prepareMargin = 50
	// labelWidth is the most points one label of a line spans. Even at a display scale of
	// four its texture stays well inside the 16384 pixels the Windows renderer holds.
	labelWidth = float32(2048)
)

// Paint draws the view into area: the line numbers, the band of the caret's line, the
// selection, the colored text, the caret, the minimap and the scrollbars. It also declares the
// view's hits, so the view takes the pointer and the keyboard where it was painted.
func (v *View) Paint(canvas *gfx.Canvas, area gfx.Rect, look Look) {
	v.wheelCanvas = canvas
	v.clock = canvas.Now()
	v.whitespaceColor = look.Subtle
	font := v.font
	cellW, cellH := canvas.MonoCellSize(font.Size, font.Face)
	if cellW <= 0 || cellH <= 0 || area.Width <= 0 || area.Height <= 0 {
		return
	}
	// A line is at least a point high, however small the spacing is, so the rows the scroll is
	// divided into never have no height.
	lineH := max(float32(math.Round(float64(cellH*font.LineSpacing))), 1)
	// The scroll is in pixels, so it means a different place once the cell's size changes, as it
	// does when the font does. The paint keeps the reader's place: the column at the left edge of
	// the view stays there (here), and so does the row at the top (setWrapCols below, which also
	// lays a wrapped text out again for the new width of a cell). Before the first paint nothing
	// has been measured, so nothing moves.
	wasCellW, wasLineH := v.cellW, v.lineH
	wasPainted, wasAreaY, wasTextLeft, wasScrollX := v.painted, v.area.Y, v.textLeft, v.scrollX
	if wasCellW > 0 && wasCellW != cellW {
		v.scrollX = v.scrollX / wasCellW * cellW
	}
	if wasLineH <= 0 {
		wasLineH = lineH
	}
	v.cellW, v.cellH, v.lineH = cellW, cellH, lineH
	v.applyLook(look)
	lines := v.text.LineCount()
	digits := v.gutterDigits(lines)
	// The gutter is the numbers with their padding, then the optional blame annotation column,
	// then the icon column, then doc block toggles, then the fold arrows.
	numbersEnd := float32(digits)*cellW + 2*gutterPad
	if v.presentation.HideLineNumbers && !v.decor.labelled {
		numbersEnd = 2 * gutterPad
	}
	blameW := v.blameGutterColumn()
	gutter := numbersEnd + blameW + v.lineIconColumn() + v.docGutterColumn() + v.foldColumn()
	v.blame.left = area.X + numbersEnd
	v.blame.right = v.blame.left + blameW
	v.iconX = v.blame.right + lineIconInset
	v.numbersRight = area.X + numbersEnd
	v.docs.gutterX = v.blame.right + v.lineIconColumn()
	v.fold.x = v.docs.gutterX + v.docGutterColumn()
	v.fold.boxes = v.fold.boxes[:0]
	v.area = area
	v.textLeft = area.X + gutter + textPad + max(v.presentation.ContentPadLeft, 0)
	v.layoutParts(gutter)
	v.painted = true
	v.focused = canvas.Focused() == v.cfg.HitID
	cols := 0
	if v.wrap {
		// A cell is kept free at the right edge for the caret after a full row.
		cols = max(int((v.textRight-v.textLeft-cellW)/cellW), 1)
	}
	if len(v.docs.blocks) == 0 {
		v.setWrapCols(cols, wasLineH)
	} else {
		v.prepareDocBlocks(canvas, cols, wasPainted, wasLineH, wasAreaY, wasTextLeft, wasScrollX)
	}
	v.revealHiddenCaret()
	if v.reveal || v.decor.center != 0 {
		v.wheel = wheelMotion{}
	}
	if v.reveal {
		v.revealCaret()
		v.reveal = false
	}
	v.applyCenter()
	v.applyTypewriter(canvas)
	v.advanceWheel(canvas)
	v.clampScroll()
	v.settleRows(canvas)
	v.clampScroll()

	canvas.Fill(area, look.Background)
	cursor := gfx.PointerCursorText
	if v.hoverFold || v.hovered != nil || v.blame.hoverBlock >= 0 || v.gutter.hoverIcon {
		cursor = gfx.PointerCursorHand
	}
	canvas.HitWithOptions(v.cfg.HitID, area, v.cfg.Label, gfx.HitOptions{Role: gfx.RoleTerminal, Cursor: cursor})

	rows := v.rowCount()
	firstRow := min(v.contentRowAt(v.scroll), rows-1)
	lastRow := min(v.contentRowAt(v.scroll+area.Height), rows-1)
	firstDR := v.displayRowAt(firstRow)
	lastDR := v.displayRowAt(lastRow)
	firstLine, firstSub := firstDR.line, firstDR.sub
	lastLine := lastDR.line
	if lastDR.kind == displayDocBlock {
		lastLine = v.docs.active[lastDR.block].endLine
	}
	v.highlightRanges = v.highlightLineRanges(v.highlightRanges[:0], firstRow, lastRow)
	visibleRanges := len(v.highlightRanges)
	prepareFirst, prepareLast := max(firstRow-prepareMargin, 0), min(lastRow+prepareMargin, rows-1)
	if _, mapFirst, mapLast, ok := v.minimapRange(); ok {
		prepareFirst, prepareLast = min(prepareFirst, mapFirst), max(prepareLast, mapLast)
	}
	v.highlightRanges = v.highlightLineRanges(v.highlightRanges, prepareFirst, prepareLast)
	v.hl.PrepareRanges(v.highlightRanges[:visibleRanges], v.highlightRanges[visibleRanges:])

	selStart, selEnd := v.Selection()
	var symbolRanges []Range
	if v.symbolRevision == v.revision && v.symbolSelection == (Range{Start: selStart, End: selEnd}) {
		symbolRanges = v.symbolRanges
	}
	caretLine := v.text.LineOf(v.caret)
	clipRight := v.textRight
	if v.presentation.ContentPadRight > 0 && v.mm.rect.Width == 0 {
		clipRight = area.X + area.Width
		if !v.decor.noVerticalBar {
			clipRight -= barTrack
		}
	}
	textArea := gfx.Rect{X: area.X + gutter, Y: area.Y, Width: max(clipRight-area.X-gutter, 0), Height: area.Height}
	bottom := area.Y + area.Height
	v.numbers = v.numbers[:0]
	if len(v.decor.lineBacks) > 0 {
		// Under the host's own highlights, so an execution point or a diff stays readable.
		canvas.Clip(textArea)
		v.paintLineBands(canvas, v.decor.lineBacks, textArea.X, textArea.Width, firstLine, lastLine)
		canvas.Unclip()
	}
	v.paintHighlights(canvas, v.textRight, firstLine, lastLine)
	canvas.Clip(textArea)
	annotation := 0
	top := area.Y + v.rowTop(firstRow) - float32(firstSub)*v.lineH - v.scroll
	activeIdx := len(v.docs.active)
	if len(v.docs.paintedLinks) > 0 {
		v.docs.paintedLinks = v.docs.paintedLinks[:0]
	}
	if len(v.docs.active) > 0 {
		if firstDR.kind == displayDocBlock {
			activeIdx = firstDR.block
			top = area.Y + v.rowTop(v.docs.active[activeIdx].displayStartRow) - v.scroll
		} else {
			activeIdx = sort.Search(len(v.docs.active), func(i int) bool { return v.docs.active[i].endLine >= firstLine })
		}
	}
	linkBase := docLinkPartBase
	composeRow, composeAt, composeCells := v.compositionRoom()
	bracketPair := v.caretBracketPair(selStart, selEnd)
	guideUnit := 0
	var guideScopes []indentScopeGuide
	activeGuideScope := -1
	var fallbackGuide fallbackIndentGuide
	if v.presentation.IndentGuides {
		guideUnit, _ = v.IndentSettings()
		if v.indentGuideRevision == v.revision {
			guideScopes = v.indentGuideScopes
		}
		if len(guideScopes) > 0 {
			activeGuideScope = activeIndentScope(guideScopes, v.caret)
		}
		if activeGuideScope < 0 {
			fallbackGuide = v.fallbackActiveGuide(caretLine, guideUnit)
		}
	}
	var guideGap indentGuideGap
	guideInk := look.Foreground
	guideInk.Alpha *= 0.16
	focusOn := v.presentation.FocusMode
	focusStart, focusEnd := 0, 0
	if focusOn {
		focusStart, focusEnd = v.resolveFocusLines()
	}
	v.writing.rowDimAlpha = 1
	for line := firstLine; line <= lastLine; {
		if activeIdx < len(v.docs.active) && line >= v.docs.active[activeIdx].startLine {
			ab := v.docs.active[activeIdx]
			blockH := ab.height
			flow := v.docs.blocks[ab.blockIdx].flow
			if top+flow.Before+v.lineH > area.Y && !flow.Spacer {
				v.numbers = append(v.numbers, gutterNumber{line: ab.startLine, y: top + flow.Before})
			}
			dimmed := focusOn && (ab.endLine < focusStart || ab.startLine > focusEnd)
			v.paintDocBlock(canvas, textArea, look, ab, top, blockH, v.docBlockSelected(ab, selStart, selEnd), dimmed, &linkBase)
			top += blockH
			line = ab.endLine + 1
			activeIdx++
			continue
		}
		if next := v.fold.nextVisible(line); next != line {
			line = next
			continue
		}
		if focusOn && (line < focusStart || line > focusEnd) {
			v.writing.rowDimAlpha = focusDimAlpha
		} else {
			v.writing.rowDimAlpha = 1
		}
		l := v.ref(line)
		wraps := v.rowsOf(l)
		if len(wraps) == 0 {
			// A folded line: no rows, no number.
			line++
			continue
		}
		if top+v.lineH > area.Y {
			v.numbers = append(v.numbers, gutterNumber{line: line, y: top})
		}
		if line == caretLine && selStart == selEnd {
			canvas.Fill(gfx.Rect{X: textArea.X, Y: top, Width: textArea.Width, Height: float32(len(wraps)) * v.lineH}, look.CurrentLine)
		}
		selFrom, selTo := v.selectionCells(l, selStart, selEnd)
		if len(v.extra) > 0 {
			v.extraCells = v.extraSelectionCells(l, v.extraCells)
		}
		v.tokens = v.hl.LineForTheme(v.tokens[:0], line, v.theme)
		v.decor.colorLine = nil
		if len(v.decor.colors) > 0 {
			v.decor.colorLine, v.decor.colorBase = v.lineColors(l.start, l.start+l.size), l.start
		}
		lineHints := v.lineInlayHints(line)
		guideCells, guideScope, activeGuideDepth := 0, -1, 0
		if guideUnit > 0 {
			if len(guideScopes) > 0 {
				guideScope = indentScopeAtLine(guideScopes, line)
			}
			if guideScope < 0 {
				// Brace ranges cover their own block rows. Other rows still use indentation.
				guideCells = v.indentGuideCells(l, &guideGap)
			} else if outer := guideScopes[guideScope].outerColumn; outer > guideUnit {
				// Retain surrounding indentation to the left of the structural guides.
				guideCells = min(v.indentGuideCells(l, &guideGap), outer-1)
			}
			if line >= fallbackGuide.first && line <= fallbackGuide.last {
				activeGuideDepth = fallbackGuide.depth
			}
		}
		// rowLine already located the first visible row. Walking its preceding rows
		// makes repainting a deeply scrolled long line depend on its entire prefix.
		first := 0
		if line == firstLine && firstDR.kind == displayTextRow {
			first = firstSub
		}
		for k := first; k < len(wraps); k++ {
			row := wraps[k]
			y := top + float32(k)*v.lineH
			if y+v.lineH <= area.Y {
				continue
			}
			if y >= bottom {
				break
			}
			// A wrapped row shows its own columns, moved to the left edge; an unwrapped line
			// shows the columns scrolled into view.
			from, to, shift := row.cells, math.MaxInt, row.cells
			if k+1 < len(wraps) {
				to = wraps[k+1].cells
			}
			if !v.wrapping() {
				from, to = v.visibleCells()
			}
			if guideScope >= 0 {
				v.paintScopeGuides(canvas, guideScopes, guideScope, activeGuideScope, guideUnit, activeGuideDepth, from, to, shift, y, guideInk)
			}
			if guideCells >= guideUnit && guideUnit > 0 {
				v.paintIndentGuides(canvas, guideCells, guideUnit, activeGuideDepth, from, to, shift, y, guideInk)
			}
			v.paintInline(canvas, line, from, to, shift, y)
			end := l.size
			if k+1 < len(wraps) {
				end = wraps[k+1].at
			}
			p := v.part(l, row, end, from, to)
			if !v.preedit.Composing && (len(symbolRanges) > 0 || bracketPair[0] < bracketPair[1]) {
				v.paintContextHighlights(canvas, l, p, end, from, to, shift, y, look, symbolRanges, bracketPair)
			}
			lo, hi := selFrom, selTo
			if v.wrapping() {
				lo, hi = max(lo, row.cells), min(hi, to)
			}
			if hi > lo {
				left := v.textLeft + float32(lo-shift)*v.cellW - v.scrollX
				canvas.Fill(gfx.Rect{X: left, Y: y, Width: float32(hi-lo) * v.cellW, Height: v.lineH}, look.Selection)
			}
			if len(v.extra) > 0 {
				for _, cells := range v.extraCells {
					elo, ehi := cells[0], cells[1]
					if v.wrapping() {
						elo, ehi = max(elo, row.cells), min(ehi, to)
					}
					if ehi > elo {
						left := v.textLeft + float32(elo-shift)*v.cellW - v.scrollX
						canvas.Fill(gfx.Rect{X: left, Y: y, Width: float32(ehi-elo) * v.cellW, Height: v.lineH}, look.Selection)
					}
				}
			}
			v.paintSearchMatches(canvas, l, p, from, to, shift, y, look.Selection)
			if len(lineHints) > 0 {
				if line == caretLine && k == composeRow && composeCells > 0 {
					v.paintRowWithHints(canvas, p.text, p.row, end, k == len(wraps)-1, lineHints, look, from, min(to, composeAt), shift, y)
					v.paintRowWithHints(canvas, p.text, p.row, end, k == len(wraps)-1, lineHints, look, max(from, composeAt), to, shift-composeCells, y)
				} else {
					v.paintRowWithHints(canvas, p.text, p.row, end, k == len(wraps)-1, lineHints, look, from, to, shift, y)
				}
			} else if line == caretLine && k == composeRow && composeCells > 0 {
				// The input method draws the text being composed at the caret, over the
				// editor. The rest of the row moves right to make room for it, so no glyph
				// of the line shows through the composition.
				v.paintRow(canvas, p.text, p.base, p.row, from, min(to, composeAt), shift, y)
				v.paintRow(canvas, p.text, p.base, p.row, max(from, composeAt), to, shift-composeCells, y)
			} else {
				v.paintRow(canvas, p.text, p.base, p.row, from, to, shift, y)
			}
			v.paintMarkers(canvas, line, from, to, shift, y)
			v.paintHoveredLink(canvas, line, from, to, shift, y)
			if k == len(wraps)-1 && v.paintFoldBox(canvas, l, row, y, look) == 0 {
				v.paintAnnotation(canvas, l, row, y, look, &annotation)
			}
		}
		top += float32(len(wraps)) * v.lineH
		line++
	}
	v.writing.rowDimAlpha = 1
	if v.focused && v.preedit.Composing && v.docs.cb.Inline {
		// The platform draws marked text at TextInput.Bounds. When the active
		// projection reserves inline layout room via DocCompositionProjection,
		// use that exact rectangle; otherwise scale the fallback mask by the
		// rendered line height so large headings never bleed through.
		if r, ok := v.projectedCompositionRect(); ok {
			if r.Width <= 0 {
				scale := max(r.Height/max(v.lineH, 1), 1)
				r.Width = v.cellW * scale
				for _, ch := range v.preedit.Value {
					r.Width += float32(runeCells(ch, 0)) * v.cellW * scale
				}
			}
			canvas.Fill(r, look.Background)
		} else if r, ok := v.projectedCaret(v.caret); ok {
			scale := max(r.Height/max(v.lineH, 1), 1)
			r.Width = v.cellW * scale
			for _, ch := range v.preedit.Value {
				r.Width += float32(runeCells(ch, 0)) * v.cellW * scale
			}
			canvas.Fill(r, look.Background)
		}
	}
	if v.focused && !v.preedit.Composing && (v.vimBlock() || v.presentation.DisableCursorBlink || v.blinkOn(canvas)) {
		if len(v.extra) > 0 {
			for span := range v.fold.visibleSpans(firstLine, lastLine) {
				v.paintExtraCarets(canvas, look, span.First, span.Last)
			}
		}
		if r, ok := v.projectedCaret(v.caret); ok {
			caretH := max(r.Height, v.cellH)
			pad := min(max((caretH-v.cellH)*0.12, 0), 3)
			v.paintConfiguredCaretHeight(canvas, r.X, r.Y+pad, max(caretH-2*pad, v.cellH), look.Caret)
		} else if v.activeDocBlockAtLine(caretLine) < 0 {
			if x, y, ok := v.caretPoint(); ok {
				if v.vimBlock() {
					// The Vim modes draw the caret as a block over its character, solid, and let the
					// text show through it.
					block := look.Caret
					block.Alpha *= 0.6
					canvas.Fill(gfx.Rect{X: float32(math.Round(float64(x))), Y: y, Width: v.cellW, Height: v.lineH}, block)
				} else {
					v.paintConfiguredCaret(canvas, x, y, look.Caret)
				}
			}
		}
	}
	canvas.Unclip()

	// The numbers go over the gutter last, so text scrolled sideways never shows under them, and
	// inside a clip of their own, so a number scrolled half out of the view never shows over what
	// is above or below it. Each is a line on the cell grid with its right edge on the gutter's,
	// as the text is, so their digits stay in columns: a label aligned by its width would be
	// measured at the font's own advance, not the grid's, and drift off it.
	canvas.Clip(gfx.Rect{X: area.X, Y: area.Y, Width: gutter, Height: area.Height})
	v.paintGutterDecorations(canvas, area, look, firstLine, lastLine)
	v.paintLineBands(canvas, v.decor.lineBars, area.X+gutter-providerBarWidth, providerBarWidth, firstLine, lastLine)
	v.paintBlameGutter(canvas, area, look, caretLine)
	// Each column can seek straight to the next visible run, even when
	// the fold contains thousands of actions, comments or nested ranges.
	for span := range v.fold.visibleSpans(firstLine, lastLine) {
		v.paintLineIcons(canvas, area, look, span.First, span.Last)
		v.paintDocGutterIcons(canvas, area, look, span.First, span.Last)
		v.paintFoldArrows(canvas, area, look, span.First, span.Last)
	}
	style := gfx.TextStyle{Size: font.Size, Weight: font.Weight, Color: look.Subtle, Mono: true, MonoFace: font.Face}
	right := area.X + numbersEnd - gutterPad
	// Walk adjacent breakpoints in order and seek across gaps.
	points := v.gutter.breakpoints
	point := 0
	var sparse []string
	if !v.presentation.HideLineNumbers && !v.decor.labelled {
		sparse = v.numberText.sparseLabels(v.numbers)
	}
	for i, number := range v.numbers {
		if point < len(points) && points[point].Line < number.line {
			point = v.gutter.breakpointFrom(number.line)
		}
		if point < len(points) && points[point].Line == number.line {
			v.paintBreakpoint(canvas, look, points[point], area.X+gutterBarX+gutterBarWidth, area.X+numbersEnd, number.y)
			point++
			continue
		}
		if v.presentation.HideLineNumbers && !v.decor.labelled {
			continue
		}
		var label string
		if sparse != nil {
			label = sparse[i]
		} else {
			label = v.lineLabel(number.line)
		}
		n := len(label)
		if n == 0 {
			continue
		}
		style.Color = look.Subtle
		if number.line == caretLine {
			style.Color = look.Foreground
		} else if focusOn && (number.line < focusStart || number.line > focusEnd) {
			style.Color.Alpha *= focusDimAlpha
		}
		run := [1]gfx.TextRun{{Bytes: int32(n), Cells: int32(n), Color: style.Color, Weight: style.Weight}}
		rect := gfx.Rect{X: right - float32(n)*cellW, Y: number.y + (v.lineH-cellH)/2, Width: float32(n)*cellW + 1, Height: cellH}
		canvas.LabelRuns(label, rect, style, cellW, run[:])
	}
	canvas.Unclip()
	v.paintSticky(canvas, look, firstRow, lastRow)
	v.paintMinimap(canvas, look, selStart, selEnd)
	v.paintScrollbars(canvas, look)
	v.paintToggle(canvas, look)
	v.docs.editedThisFrame = false
}

// joinedLines is how many copied lines the view keeps for a text, joinedBytes the longest line
// it keeps and joinedLimit how many bytes of them it keeps in all: a screen holds a line or two
// that a leaf boundary cuts. A longer line is copied again each time it is read.
const (
	joinedLines = 256
	joinedBytes = 64 << 10
	joinedLimit = 1 << 20
)

// lineIn returns line of the text, which runs from byte start to byte end of it. A line in one
// leaf of the rope is part of the rope's memory; a line across leaves is copied, and the copy
// of a line no longer than joinedBytes is kept until the text changes, so a frame that shows
// the line again copies nothing. The view reads a longer line a part at a time instead (see
// longline.go).
func (v *View) lineIn(line, start, end int) string {
	if v.joinedRevision != v.revision {
		clear(v.joined)
		v.joinedRevision, v.joinedSize = v.revision, 0
	}
	if text, ok := v.joined[line]; ok {
		return text
	}
	text, copied := v.text.Substring(start, end)
	if copied && len(text) <= joinedBytes {
		if v.joined == nil {
			v.joined = make(map[int]string)
		} else if len(v.joined) >= joinedLines || v.joinedSize+len(text) > joinedLimit {
			clear(v.joined)
			v.joinedSize = 0
		}
		v.joined[line] = text
		v.joinedSize += len(text)
	}
	return text
}

// numberStep and numberSpan place the window of line numbers the gutter keeps as text: it
// starts at a multiple of numberStep and holds numberSpan numbers, as Viva's code editor keeps
// them, so a screen inside it formats nothing and scrolling moves it once in numberStep lines.
const (
	numberStep = 128
	numberSpan = 3 * numberStep
)

// lineNumbers keeps a continuous window of gutter labels and, when needed, the visible
// labels on either side of gaps too large for that window.
type lineNumbers struct {
	// from is the first line of the window, counted from 0.
	from int
	// text is the numbers of the window's lines, counted from 1, and ends where each ends in
	// text; buf is where text is formatted.
	text string
	ends []int32
	buf  []byte
	// sparse holds labels by ascending line for viewports one window cannot cover: the lines
	// in view now and recently, so scrolling back and forth formats nothing. spare is the
	// buffer the next frame merges into, labels the current frame's label for each row and
	// frame counts the frames that used sparse.
	sparse []cachedLineNumber
	spare  []cachedLineNumber
	labels []string
	frame  uint32
}

type cachedLineNumber struct {
	line  int
	label string
	// frame is the last frame that showed line.
	frame uint32
}

// sparseLabels supplies immutable labels, one per row, only when one aligned window cannot
// hold the visible lines. A label is matched by line rather than by row, so lines that move
// to other rows keep their strings. Lines out of view are kept while they fit in three times
// the rows, then those not shown in this or the previous frame are dropped, which bounds the
// cache by the viewport.
func (n *lineNumbers) sparseLabels(rows []gutterNumber) []string {
	if len(rows) == 0 || rows[len(rows)-1].line < rows[0].line-rows[0].line%numberStep+numberSpan {
		// The continuous window covers this viewport.
		n.sparse, n.spare, n.labels = nil, nil, nil
		return nil
	}
	n.frame++
	old, merged, labels := n.sparse, n.spare[:0], n.labels[:0]
	j := 0
	for _, row := range rows {
		for j < len(old) && old[j].line < row.line {
			merged = append(merged, old[j])
			j++
		}
		entry := cachedLineNumber{line: row.line, frame: n.frame}
		if j < len(old) && old[j].line == row.line {
			entry.label = old[j].label
			j++
		} else {
			entry.label = strconv.Itoa(row.line + 1)
		}
		merged = append(merged, entry)
		labels = append(labels, entry.label)
	}
	merged = append(merged, old[j:]...)
	if len(merged) > 3*len(rows) {
		kept := merged[:0]
		for _, entry := range merged {
			if n.frame-entry.frame <= 1 {
				kept = append(kept, entry)
			}
		}
		clear(merged[len(kept):])
		merged = kept
	}
	clear(old)
	n.sparse, n.spare, n.labels = merged, old[:0], labels
	return labels
}

// number is the number of line, counted from 0, as the gutter shows it: part of the window's
// text, moving the window to line when it does not hold it.
func (n *lineNumbers) number(line int) string {
	if line < n.from || line >= n.from+len(n.ends) {
		n.from = line - line%numberStep
		n.buf, n.ends = n.buf[:0], n.ends[:0]
		for k := range numberSpan {
			n.buf = strconv.AppendInt(n.buf, int64(n.from+k+1), 10)
			n.ends = append(n.ends, int32(len(n.buf)))
		}
		n.text = string(n.buf)
	}
	k := line - n.from
	start := int32(0)
	if k > 0 {
		start = n.ends[k-1]
	}
	return n.text[start:n.ends[k]]
}

// decimalDigits is how many digits n, at least 0, has in decimal.
func decimalDigits(n int) int {
	digits := 1
	for ; n >= 10; n /= 10 {
		digits++
	}
	return digits
}

// gutterNumber is a line number to paint: the line, and the top of its first row.
type gutterNumber struct {
	line int
	y    float32
}

// applyLook follows the immutable publication even if the mode and plain
// text did not change. The native bootstrap is used until discovery finishes.
func (v *View) applyLook(look Look) {
	if v.theme != nil && v.publishedTheme == look.Syntax && v.themeDark == look.Dark && v.themeFG == look.Foreground {
		return
	}
	v.themeDark, v.themeFG = look.Dark, look.Foreground
	v.publishedTheme = look.Syntax
	if look.Syntax != nil {
		v.theme = look.Syntax
		return
	}
	v.theme = syntax.BuildTheme(syntax.ThemeOptions{Dark: look.Dark, Scheme: syntax.SchemeLithe, Foreground: hexColor(look.Foreground)}, syntax.DefaultPalette())
}

// hexColor writes c as "#RRGGBB".
func hexColor(c gfx.Color) string {
	channel := func(f float32) uint32 { return uint32(math.Round(float64(min(max(f, 0), 1) * 255))) }
	value := channel(c.Red)<<16 | channel(c.Green)<<8 | channel(c.Blue)
	s := strconv.FormatUint(uint64(value), 16)
	for len(s) < 6 {
		s = "0" + s
	}
	return "#" + s
}

// uiColor turns a theme color into a canvas color.
func uiColor(c syntax.Color) gfx.Color {
	return gfx.Color{Red: float32(c>>16&0xff) / 255, Green: float32(c>>8&0xff) / 255, Blue: float32(c&0xff) / 255, Alpha: 1}
}

// selectionCells is the columns of l that the selection from selStart to selEnd covers; a line
// the selection runs past also gets its line break selected, one cell wide. Both are 0 when the
// selection misses the line.
func (v *View) selectionCells(l lineRef, selStart, selEnd int) (int, int) {
	start := l.start
	end := start + l.size
	if selStart == selEnd || selEnd < start || selStart > end {
		return 0, 0
	}
	from := v.cellsAt(l, max(selStart-start, 0))
	to := v.cellsAt(l, min(selEnd-start, l.size))
	if selEnd > end {
		to++
	}
	return from, to
}

// paintRow draws the columns from to to of a row of a line in its tokens' colors, which v.tokens
// holds; text is the line's bytes from byte base, as far as the paint needs them, the row starts
// at row, at or after base, and it is drawn shift columns to the left.
// Every character that is not ASCII is a run of its own at its own cell, so a wide or fallback
// glyph never moves the text after it off its column.
//
// A label shows part of the line as it is, so drawing a row copies nothing: a tab or another
// control character is a blank stretch of cells between two labels instead of spaces inside
// one, a character of no width ends the label before it, and a byte that is not UTF-8 is a
// label of its own that shows U+FFFD. Indentation therefore only moves where a row's label
// starts.
//
// Only the columns the view shows are drawn, starting at the first of them, the way Viva's own
// code editor draws a row, so a frame of the single line of a minified JSON file costs the
// width of the view, not the length of the line, and of such a line text is only those columns
// (see part in longline.go). The macOS renderer splits a label wider than
// a texture across textures, but the Windows one refuses a label texture wider than 16384
// pixels, so a view wider than labelWidth draws its columns as several labels side by side,
// each starting where the one before it ended.
func (v *View) paintRow(canvas *gfx.Canvas, text string, base int, row wrapRow, from, to, shift int, y float32) {
	stop := base + len(text)
	if row.at >= stop {
		return
	}
	limit := v.labelCells()
	v.runs = v.runs[:0]
	defaultStyle := v.theme.Default()
	textStyle := gfx.TextStyle{Size: v.font.Size, Weight: v.font.Weight, Color: uiColor(defaultStyle.Foreground), Mono: true, MonoFace: v.font.Face}
	ligatures := v.font.Ligatures
	// token is the last token that starts at or before the row.
	token := max(sort.Search(len(v.tokens), func(i int) bool { return int(v.tokens[i].Start) > row.at })-1, 0)
	cells := row.cells
	run := -1
	runASCII := false
	// label is the first column of the label being gathered, or -1 while there is none, and
	// labelEnd the column after its last character; labelAt and labelTo are the bytes of the
	// line it shows.
	label, labelEnd, labelAt, labelTo := -1, 0, base, base
	// colors are the provider colors of the line, and colorAt the first that ends after the row's
	// start; their offsets are the text's, base of the line's.
	colors, colorBase := v.decor.colorLine, v.decor.colorBase
	colorAt := 0
	if len(colors) > 0 {
		colorAt = sort.Search(len(colors), func(i int) bool { return int(colors[i].end)-colorBase > row.at })
	}
	// look is how the characters up to lookEnd draw: lookEnd is the next byte where a token or a
	// provider color starts or ends, so the style is resolved once per span, not per character.
	var look runLook
	lookEnd := -1
	for i := row.at; i < stop; {
		at := i
		r, size := utf8.DecodeRuneInString(text[i-base:])
		i += size
		width := runeCells(r, cells)
		if width == 0 {
			v.paintLabel(canvas, text[labelAt-base:labelTo-base], label, labelEnd, shift, y, textStyle)
			label = -1
			continue
		}
		if cells+width <= from {
			cells += width
			continue
		}
		if cells >= to {
			break
		}
		v.paintWhitespace(canvas, r, cells, width, shift, y)
		if r == '\t' || r < 0x20 {
			v.paintLabel(canvas, text[labelAt-base:labelTo-base], label, labelEnd, shift, y, textStyle)
			label = -1
			cells += width
			continue
		}
		invalid := r == utf8.RuneError && size == 1
		if label < 0 || invalid || cells+width-label > limit {
			v.paintLabel(canvas, text[labelAt-base:labelTo-base], label, labelEnd, shift, y, textStyle)
			label, labelAt, labelTo, run = cells, at, at, -1
		}
		if at >= lookEnd {
			look, lookEnd, token, colorAt = v.runLookAt(at, token, colors, colorAt, defaultStyle)
		}
		color, weight, italic := look.color, look.weight, look.italic
		ascii := r < 0x80
		if ascii && runASCII && run >= 0 &&
			v.runs[run].Color == color && v.runs[run].Weight == weight && v.runs[run].Italic == italic {
			v.runs[run].Bytes += int32(size)
			v.runs[run].Cells += int32(width)
			// Only a run of ASCII reaches this merge, and one of two cells or more is what the
			// renderer shapes as one line, so the font's ligatures show. A run of a single
			// character, or of any other, is never asked to.
			v.runs[run].Ligatures = ligatures && v.runs[run].Cells >= 2
		} else {
			bytes := size
			if invalid {
				bytes = len(replacementChar)
			}
			v.runs = append(v.runs, gfx.TextRun{
				Column: int32(cells - label), Bytes: int32(bytes), Cells: int32(width),
				Color: color, Weight: weight, Italic: italic, Underline: look.underline, Strike: look.strike,
			})
			run, runASCII = len(v.runs)-1, ascii
		}
		cells += width
		labelEnd, labelTo = cells, i
		if invalid {
			v.paintLabel(canvas, replacementChar, label, labelEnd, shift, y, textStyle)
			label = -1
		}
	}
	v.paintLabel(canvas, text[labelAt-base:labelTo-base], label, labelEnd, shift, y, textStyle)
}

// runLook is how one span of a row draws: its token's style with a provider's color laid over.
type runLook struct {
	color                     gfx.Color
	weight                    float32
	italic, underline, strike bool
}

// runLookAt resolves the look of the character at byte at of the line and the byte where it next
// changes. token and colorAt only move forward, as the row's characters do.
func (v *View) runLookAt(at, token int, colors []colorDecorationSpan, colorAt int, defaultStyle syntax.Style) (runLook, int, int, int) {
	for token+1 < len(v.tokens) && int(v.tokens[token+1].Start) <= at {
		token++
	}
	style := defaultStyle
	if token < len(v.tokens) {
		style = v.theme.Style(v.tokens[token].Name)
	}
	end := math.MaxInt
	if token+1 < len(v.tokens) {
		end = int(v.tokens[token+1].Start)
	}
	look := runLook{
		color: uiColor(style.Foreground), weight: v.font.Weight, italic: style.Font&syntax.Italic != 0,
		underline: style.Font&syntax.Underline != 0, strike: style.Font&syntax.Strikethrough != 0,
	}
	if style.Font&syntax.Bold != 0 {
		look.weight = max(look.weight, gfx.WeightBold)
	}
	base := v.decor.colorBase
	for colorAt < len(colors) && int(colors[colorAt].end)-base <= at {
		colorAt++
	}
	if colorAt < len(colors) {
		span := colors[colorAt]
		if start := int(span.start) - base; start <= at {
			pair := v.decor.colorPalette[span.color]
			look.color = pair.light
			if v.themeDark {
				look.color = pair.dark
			}
			end = min(end, int(span.end)-base)
		} else {
			end = min(end, start)
		}
	}
	if v.writing.rowDimAlpha > 0 && v.writing.rowDimAlpha < 1 {
		look.color.Alpha *= v.writing.rowDimAlpha
	}
	return look, end, token, colorAt
}

// replacementChar is what a byte that is not UTF-8 shows, as range over a string reads it.
const replacementChar = "\uFFFD"

// Diagnostic waves stay close to the text even when line spacing is enlarged.
const markerWaveHeight = float32(3)

// One period is immutable, so both geometry and paint reuse Viva's bounded
// glyph cache. Its filled strip is a thin wave, with no per-document path cache.
var markerWave = gfx.Icon{ViewBox: 4, ViewHeight: markerWaveHeight, Commands: []gfx.PathCommand{
	gfx.MoveTo(0, 0), gfx.LineTo(2, 2), gfx.LineTo(4, 0), gfx.LineTo(4, 1), gfx.LineTo(2, 3), gfx.LineTo(0, 1), gfx.ClosePath(),
}}

type markerWaveKey struct{ width, phase float32 }

// Cache only a small working set of short underlines. Unique or very long
// diagnostics fall back to the one shared period, keeping retained geometry bounded.
func (v *View) markerWaveGlyph(width, phase float32) (gfx.Icon, bool) {
	key := markerWaveKey{width, phase}
	if icon, ok := v.markerWaves[key]; ok {
		return icon, true
	}
	count := int(width) + 8
	if width > 512 || len(v.markerWaves) >= 32 || v.markerWaveCommands+count > 8192 {
		return gfx.Icon{}, false
	}
	points := make([]gfx.PathCommand, 0, count)
	height := func(x float32) float32 {
		p := float32(math.Mod(float64(x+phase), 4))
		if p > 2 {
			p = 4 - p
		}
		return p
	}
	points = append(points, gfx.MoveTo(0, height(0)))
	for x := 2 - float32(math.Mod(float64(phase), 2)); x < width; x += 2 {
		points = append(points, gfx.LineTo(x, height(x)))
	}
	points = append(points, gfx.LineTo(width, height(width)), gfx.LineTo(width, height(width)+1))
	for i := len(points) - 3; i >= 0; i-- {
		point := points[i].Point
		points = append(points, gfx.LineTo(point.X, point.Y+1))
	}
	points = append(points, gfx.ClosePath())
	icon := gfx.Icon{ViewBox: width, ViewHeight: markerWaveHeight, Commands: points}
	if v.markerWaves == nil {
		v.markerWaves = make(map[markerWaveKey]gfx.Icon)
	}
	v.markerWaves[key] = icon
	v.markerWaveCommands += len(points)
	return icon, true
}

// Hovered document links retain their straight two-point underline.
const markerThickness = 2

// paintMarkers underlines the diagnostics that fall inside one wrapped row.
//
// A marker is laid out on the cell grid like the text above it, so the underline
// stays under the characters it belongs to when the row is scrolled or wrapped.
func (v *View) paintMarkers(canvas *gfx.Canvas, line, from, to, shift int, y float32) {
	markers := v.markers[line]
	if len(markers) == 0 {
		return
	}
	hasHints := len(v.lineInlayHints(line)) > 0
	var l lineRef
	if hasHints {
		l = v.ref(line)
	}
	for _, marker := range markers {
		mStart, mEnd := marker.Start, marker.End
		if hasHints && marker.byteEnd > marker.byteStart {
			mStart = v.cellsAt(l, marker.byteStart)
			mEnd = v.cellsAt(l, marker.byteEnd)
		}
		start, end := max(mStart, from), min(mEnd, to)
		if end <= start {
			continue
		}
		left := v.textLeft + float32(start-shift)*v.cellW - v.scrollX
		width := float32(end-start) * v.cellW
		top := y + min((v.lineH+v.cellH)/2-0.5, v.lineH-markerWaveHeight)
		// Phase belongs to document cells, so sideways scrolling and wrapping
		// clip the same wave instead of making it crawl under the characters.
		phase := float32(math.Mod(float64(float32(start)*v.cellW), 4))
		if glyph, ok := v.markerWaveGlyph(width, phase); ok {
			canvas.DrawIcon(glyph, gfx.Rect{X: left, Y: top, Width: width, Height: markerWaveHeight}, markerColor(marker.Severity))
			continue
		}
		for x := -phase; x < width; x += 4 {
			bounds := gfx.Rect{X: left + x, Y: top, Width: 4, Height: markerWaveHeight}
			if x >= 0 && x+4 <= width {
				canvas.DrawIcon(markerWave, bounds, markerColor(marker.Severity))
			} else {
				// Only the two edge tiles need geometric clipping. Interior tiles
				// reuse Viva's immutable glyph mesh instead of retessellating paths.
				clip := gfx.IconClip{Bounds: gfx.Rect{X: max(-x, 0), Width: min(4, width-x) - max(-x, 0), Height: markerWaveHeight}}
				canvas.DrawIconTransformed(markerWave, bounds, markerColor(marker.Severity), gfx.IconTransform{Clip: &clip})
			}
		}
	}
}

// markerColor is the colour of one severity. These are the editor's own diagnostic
// colours rather than theme entries: a theme may restyle syntax, but a problem has
// to stay recognisable in every theme.
func markerColor(severity MarkerSeverity) gfx.Color {
	switch severity {
	case MarkerError:
		return gfx.RGB24(0xD13B3B)
	case MarkerWarning:
		return gfx.RGB24(0xC07A00)
	default:
		return gfx.RGB24(0x3B76D1)
	}
}

// paintLabel draws the runs gathered for a row from column start to column end as one label of
// value, shift columns to the left, and empties them for the next label.
func (v *View) paintLabel(canvas *gfx.Canvas, value string, start, end, shift int, y float32, style gfx.TextStyle) {
	if len(v.runs) == 0 {
		return
	}
	width := float32(math.Ceil(float64(float32(end-start)*v.cellW))) + 1
	rect := gfx.Rect{X: v.textLeft + float32(start-shift)*v.cellW - v.scrollX, Y: y + (v.lineH-v.cellH)/2, Width: width, Height: v.cellH}
	canvas.LabelRuns(value, rect, style, v.cellW, v.runs)
	v.runs = v.runs[:0]
}

// labelCells is how many columns one label of a line holds at most: as many as fit in
// labelWidth.
func (v *View) labelCells() int {
	return max(int(labelWidth/v.cellW), 1)
}

// visibleCells is the range of columns, from the first to the one after the last, that the
// view shows of a line at its sideways scroll. It starts textPad early, because the text
// scrolled left shows in the pad between the gutter and textLeft.
func (v *View) visibleCells() (int, int) {
	left := v.scrollX - textPad
	right := v.scrollX + v.textRight - v.textLeft
	return max(int(left/v.cellW), 0), max(int(math.Ceil(float64(right/v.cellW))), 0)
}

// compositionRoom is where an input-method composition sits while one is active: the
// caret's wrapped row, the caret's cell in its line and how many cells the composed
// text takes. The cell count is zero when nothing is being composed.
func (v *View) compositionRoom() (row, at, cells int) {
	if !v.preedit.Composing || v.preedit.Value == "" {
		return 0, 0, 0
	}
	l, rows, k := v.caretPlace()
	if len(rows) == 0 {
		return 0, 0, 0
	}
	for _, r := range v.preedit.Value {
		cells += runeCells(r, 0)
	}
	return k, v.cellsAt(l, v.caret-l.start), cells
}

// caretPoint is the top left corner of the caret. The third result is false
// when the caret's line is hidden by a fold and has no laid-out rows.
func (v *View) caretPoint() (float32, float32, bool) {
	if r, ok := v.projectedCaret(v.caret); ok {
		return r.X, r.Y, true
	}
	l, rows, k := v.caretPlace()
	if len(rows) == 0 {
		return 0, 0, false
	}
	cells := v.cellsAt(l, v.caret-l.start) - rows[k].cells
	return v.textLeft + float32(cells)*v.cellW - v.scrollX, v.area.Y + v.rowTop(v.lineRow(l.line)+k) - v.scroll, true
}

// blinkOn says whether the caret shows in this frame, and asks for the frame that turns it
// over: it is solid for a period after it moved and then blinks.
func (v *View) blinkOn(canvas *gfx.Canvas) bool {
	elapsed := v.clock - v.blinkFrom
	if elapsed < 0 {
		v.blinkFrom, elapsed = v.clock, 0
	}
	phase := elapsed / blinkPeriod
	canvas.RequestFrameIn(blinkPeriod - elapsed%blinkPeriod)
	return phase%2 == 0
}

// revealCaret scrolls the least that brings the caret's row and column into view.
func (v *View) revealCaret() {
	l, rows, k := v.caretPlace()
	if len(rows) == 0 {
		return
	}
	top := v.rowTop(v.lineRow(l.line) + k)
	bottom := top + v.lineH
	if r, ok := v.projectedCaret(v.caret); ok {
		top = r.Y - v.area.Y + v.scroll
		bottom = top + max(r.Height, v.lineH)
	}
	if top < v.scroll {
		v.scroll = top
	} else if bottom > v.scroll+v.rowsHeight() {
		v.scroll = bottom - v.rowsHeight()
	}
	if v.wrapping() {
		return
	}
	width := v.textRight - v.textLeft
	x := float32(v.cellsAt(l, v.caret-l.start)) * v.cellW
	margin := 4 * v.cellW
	if x < v.scrollX {
		v.scrollX = max(x-margin, 0)
	} else if x+v.cellW > v.scrollX+width {
		v.scrollX = x + v.cellW + margin - width
	}
}

// clampScroll keeps the scroll in range: down until the last row is at the bottom, and sideways
// as far as its widest line, and not at all while the text wraps.
func (v *View) clampScroll() {
	v.scroll = min(max(v.scroll, 0), v.maxScroll())
	v.scrollX = min(max(v.scrollX, 0), v.maxScrollX())
}

// linkOpenEnd is the column a hovered link underlines to on every line but its last: past any row.
const linkOpenEnd = 1 << 30

// paintHoveredLink underlines the hovered document link on one wrapped row. Its underline is the
// link's colour, one marker thick, under the characters the link covers on this line.
func (v *View) paintHoveredLink(canvas *gfx.Canvas, line, from, to, shift int, y float32) {
	link := v.hovered
	if link == nil || line < link.StartLine || line > link.EndLine {
		return
	}
	var l lineRef
	if line == link.StartLine || line == link.EndLine {
		l = v.ref(line)
	}
	start, end := 0, linkOpenEnd
	if line == link.StartLine {
		start = link.StartColumn
		if bOff, ok := v.ByteOffset(line, link.StartColumn); ok {
			start = v.cellsAt(l, bOff-l.start)
		}
	}
	if line == link.EndLine {
		end = link.EndColumn
		if bOff, ok := v.ByteOffset(line, link.EndColumn); ok {
			end = v.cellsAt(l, bOff-l.start)
		}
	}
	start, end = max(start, from), min(end, to)
	if end <= start {
		return
	}
	canvas.Fill(gfx.Rect{
		X:      v.textLeft + float32(start-shift)*v.cellW - v.scrollX,
		Y:      y + v.lineH - markerThickness,
		Width:  float32(end-start) * v.cellW,
		Height: markerThickness,
	}, gfx.RGB24(0x3B76D1))
}

// highlightLineRanges walks display rows, jumping over folded and rendered documentation
// blocks. Hidden source lines never displace visible tokens from the bounded cache.
func (v *View) highlightLineRanges(dst []syntax.LineRange, first, last int) []syntax.LineRange {
	if first > last {
		return dst
	}
	if !v.hasActiveDocBlocks() {
		from, _ := v.rowLine(first)
		through, _ := v.rowLine(last)
		for span := range v.fold.visibleSpans(from, through) {
			dst = append(dst, syntax.LineRange{First: span.First, Last: span.Last})
		}
		return dst
	}
	start := len(dst)
	for row := first; row <= last; {
		dr := v.displayRowAt(row)
		if dr.kind == displayDocBlock {
			block := v.docs.active[dr.block]
			row = max(row+1, block.displayStartRow+block.rows)
			continue
		}
		if n := len(dst); n > start && dr.line <= dst[n-1].Last+1 {
			dst[n-1].Last = dr.line
		} else {
			dst = append(dst, syntax.LineRange{First: dr.line, Last: dr.line})
		}
		row = max(row+1, v.lineRowEnd(dr.line))
	}
	return dst
}
