// Block gutter handle, turn-into conversion, move, duplicate, delete and task
// checkbox toggling adapted from MarkStack cmd/markstack/gutter_{handle,move}.go.
// Copyright 2026 MarkStack Contributors. Apache-2.0, see LICENSE.markstack.

package main

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

const blockGutterReserve float32 = 46

type blockGutterState struct {
	hoverValid    bool
	hoverLine     int
	menuOpen      bool
	menuStartLine int
	menuEndLine   int

	// Real pointer drag-to-reorder on the ⋮⋮ handle (adapted from MarkStack gutter_move.go).
	dragging      bool
	dragMoved     bool
	dragStartY    float32
	dragPoint     gfx.Point
	dragStartLine int
	dragEndLine   int
	dragTarget    int // 0-based live block index
	dragAfter     bool
	dragLabel     string
	handleInput   ui.Handlers
}

var (
	taskLineRe   = regexp.MustCompile(`^([ \t]*(?:>[ \t]*)*[-+*][ \t]+)\[([ xX])\]([ \t]+|$)`)
	stripBlockRe = regexp.MustCompile(`^([ \t]*)(?:#{1,6}[ \t]+|[-+*][ \t]+\[[ xX]\][ \t]+|[-+*][ \t]+|[0-9]{1,9}[.)][ \t]+|>[ \t]*)`)
	alertTagRe   = regexp.MustCompile(`^[ \t]*>[ \t]*\[!(?:NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*$`)
)

func (w *previewWindow) closeWritingPopovers() {
	w.gutter.menuOpen = false
	w.gutter.dragging = false
	w.gutter.dragMoved = false
	w.formatTurnOpen = false
	w.formatLinkOpen = false
	w.codeLangOpen = false
	w.alertPickerOpen = false
	w.inspectorOpen = false
}

func (w *previewWindow) ensureGutterDragHandlers() {
	if w.gutter.handleInput.Pointer != nil {
		return
	}
	w.gutter.handleInput = ui.Handlers{
		Role:   gfx.RoleButton,
		Cursor: gfx.PointerCursorHand,
		Pointer: func(e gfx.PointerEvent) gfx.EventResult {
			switch e.Kind {
			case gfx.PointerDown:
				if e.Button != gfx.PointerButtonPrimary {
					return gfx.EventResult{}
				}
				startLine, endLine, ok := w.currentGutterBlockSpan()
				if !ok {
					return gfx.EventResult{}
				}
				w.gutter.dragging = true
				w.gutter.dragMoved = false
				w.gutter.dragStartY = e.Y
				w.gutter.dragPoint = gfx.Point{X: e.X, Y: e.Y}
				w.gutter.dragStartLine = startLine
				w.gutter.dragEndLine = endLine
				w.gutter.dragTarget = -1
				w.gutter.dragLabel = w.blockPreviewLabel(startLine)
				return gfx.EventResult{Handled: true, Repaint: true}
			case gfx.PointerMove:
				if !w.gutter.dragging {
					return gfx.EventResult{}
				}
				w.gutter.dragPoint = gfx.Point{X: e.X, Y: e.Y}
				if !w.gutter.dragMoved && (e.Y-w.gutter.dragStartY > 5 || w.gutter.dragStartY-e.Y > 5) {
					w.gutter.dragMoved = true
					w.gutter.menuOpen = false
				}
				if w.gutter.dragMoved {
					if v := w.sourceView; v != nil && w.sourceArea.Height > 80 {
						const edgeZone float32 = 40
						const scrollStep float32 = 16
						sx, sy := v.ScrollOffset()
						if e.Y < w.sourceArea.Y+edgeZone {
							v.SetScrollOffset(sx, max(0, sy-scrollStep))
						} else if e.Y > w.sourceArea.Bottom()-edgeZone {
							v.SetScrollOffset(sx, sy+scrollStep)
						}
					}
					w.updateDragTarget(e.Y)
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			case gfx.PointerUp:
				if !w.gutter.dragging {
					return gfx.EventResult{}
				}
				moved := w.gutter.dragMoved
				fromStart, fromEnd := w.gutter.dragStartLine, w.gutter.dragEndLine
				targetIdx, after := w.gutter.dragTarget, w.gutter.dragAfter
				w.gutter.dragging = false
				w.gutter.dragMoved = false
				w.gutter.dragTarget = -1
				if !moved {
					w.gutter.menuOpen = !w.gutter.menuOpen
					w.gutter.menuStartLine = fromStart
					w.gutter.menuEndLine = fromEnd
				} else if targetIdx >= 0 {
					w.reorderBlockToLiveIndex(fromStart, fromEnd, targetIdx, after)
				}
				w.wakes.Invalidate()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{}
		},
	}
}

func (w *previewWindow) currentGutterBlockSpan() (int, int, bool) {
	v := w.sourceView
	if v == nil {
		return 0, 0, false
	}
	targetLine := -1
	if w.gutter.menuOpen {
		targetLine = w.gutter.menuStartLine
	} else if w.gutter.hoverValid && w.gutter.hoverLine >= w.fmLines {
		targetLine = w.gutter.hoverLine
	} else {
		// Writing stays free of controls. They wait for the pointer.
		return 0, 0, false
	}
	return w.dragBlockSpan(targetLine)
}

// dragBlockSpan returns the inclusive line range to drag/act on for targetLine.
// For list items, it automatically includes any nested child list items and
// indented continuation paragraphs so a parent bullet moves with its subtree.
func (w *previewWindow) dragBlockSpan(line int) (int, int, bool) {
	first, last, ok := w.activeBlockSpan(line)
	if !ok {
		return 0, 0, false
	}
	l := w.live
	if l == nil || len(l.blocks) == 0 {
		return first, last, true
	}
	idx := l.lowerBound(first)
	if idx >= len(l.blocks) || l.blocks[idx].first != first || l.blocks[idx].kind != markdown.Item {
		return first, last, true
	}
	baseLevel := l.blocks[idx].level
	baseIndent := l.blocks[idx].indent
	baseQuote := l.blocks[idx].quote
	for j := idx + 1; j < len(l.blocks); j++ {
		next := l.blocks[j]
		if next.quote != baseQuote {
			break
		}
		if next.kind == markdown.Item && next.level > baseLevel {
			last = next.last
			continue
		}
		if next.indent > baseIndent && next.kind != markdown.Heading {
			last = next.last
			continue
		}
		break
	}
	return first, last, true
}

func (w *previewWindow) blockPreviewLabel(startLine int) string {
	v := w.sourceView
	if v == nil {
		return ""
	}
	src := v.TextSnapshot()
	if startLine < 0 || startLine >= src.LineCount() {
		return ""
	}
	line := strings.TrimSpace(strings.TrimSuffix(src.Line(startLine), "\r"))
	cleaned := strings.TrimSpace(stripBlockRe.ReplaceAllString(line, ""))
	if cleaned == "" {
		cleaned = line
	}
	return cleaned
}

func (w *previewWindow) updateDragTarget(y float32) {
	v, l := w.sourceView, w.live
	if v == nil || l == nil || len(l.blocks) == 0 {
		w.gutter.dragTarget = -1
		return
	}
	best := -1
	bestAfter := false
	for i, b := range l.blocks {
		if b.first < w.fmLines {
			continue
		}
		top := v.LineTop(b.first)
		bottom := v.LineTop(b.last + 1)
		mid := (top + bottom) * 0.5
		if y <= mid {
			best = i
			bestAfter = false
			break
		}
		best = i
		bestAfter = true
	}
	w.gutter.dragTarget = best
	w.gutter.dragAfter = bestAfter
}

func (w *previewWindow) reorderBlockToLiveIndex(fromStart, fromEnd, targetIdx int, after bool) bool {
	v, l := w.sourceView, w.live
	if v == nil || v.ReadOnly() || l == nil || targetIdx < 0 || targetIdx >= len(l.blocks) {
		return false
	}
	target := l.blocks[targetIdx]
	if target.first >= fromStart && target.last <= fromEnd {
		return false
	}
	src := v.TextSnapshot()
	if fromStart < w.fmLines || fromEnd >= src.LineCount() || target.first < w.fmLines || target.last >= src.LineCount() {
		return false
	}
	fromA := src.LineStart(fromStart)
	toA := trimCR(src, src.LineEnd(fromEnd))
	blockText, _ := src.Substring(fromA, toA)
	if blockText == "" {
		return false
	}
	nl := w.newline()
	// Preserve tight single-newline spacing when reordering items within a tight list.
	sep := nl + nl
	fromBlk := w.flowBlock(fromStart)
	if fromBlk != nil && fromBlk.kind == markdown.Item && target.kind == markdown.Item && fromBlk.quote == target.quote {
		tight := false
		if target.last+1 < src.LineCount() && strings.TrimSpace(src.Line(target.last+1)) != "" {
			tight = true
		} else if target.first > w.fmLines && strings.TrimSpace(src.Line(target.first-1)) != "" {
			tight = true
		}
		if tight {
			sep = nl
		}
	}
	renumber := l.sameOrderedList(fromBlk, &target)
	movingDown := target.first > fromEnd || (target.first == fromStart && after)
	if movingDown {
		// Move block after (or before) a lower target block in one atomic edit.
		delEnd := src.LineEnd(fromEnd)
		for delEnd < src.Len() && (src.ByteAt(delEnd) == '\r' || src.ByteAt(delEnd) == '\n') {
			delEnd++
		}
		insertAt := src.LineStart(target.first)
		if after {
			insertAt = trimCR(src, src.LineEnd(target.last))
		}
		if insertAt <= delEnd {
			return false
		}
		middle, _ := src.Substring(delEnd, insertAt)
		var replaced string
		var caret int
		if after {
			replaced = middle + sep + blockText
			caret = fromA + len(middle) + len(sep)
		} else {
			replaced = strings.TrimRight(middle, "\r\n") + sep + blockText + sep
			caret = fromA + len(strings.TrimRight(middle, "\r\n")) + len(sep)
		}
		if renumber {
			before, _ := src.Substring(fromA, insertAt)
			replaced = renumberOrderedSpan(before, replaced, src.Line(fromStart), nl)
		}
		w.gutter.hoverValid = false
		return w.replaceSource(fromA, insertAt, replaced, caret, caret)
	}
	// Moving up before (or after) an upper target block in one atomic edit.
	insertAt := src.LineStart(target.first)
	if after {
		insertAt = trimCR(src, src.LineEnd(target.last))
	}
	if insertAt >= fromA {
		return false
	}
	delStart := fromA
	for delStart > insertAt && (src.ByteAt(delStart-1) == '\n' || src.ByteAt(delStart-1) == '\r') {
		delStart--
	}
	middle, _ := src.Substring(insertAt, delStart)
	var replaced string
	var caret int
	if after {
		replaced = sep + blockText + middle
		caret = insertAt + len(sep)
	} else {
		replaced = blockText + sep + strings.TrimLeft(middle, "\r\n")
		caret = insertAt
	}
	if renumber {
		before, _ := src.Substring(insertAt, toA)
		replaced = renumberOrderedSpan(before, replaced, src.Line(fromStart), nl)
	}
	w.gutter.hoverValid = false
	return w.replaceSource(insertAt, toA, replaced, caret, caret)
}

// sameOrderedList reports whether two items belong to one numbered list.
func (l *liveEditor) sameOrderedList(a, b *liveBlock) bool {
	if a == nil || a.kind != markdown.Item || b.kind != markdown.Item || !a.ordered || !b.ordered || a.level != b.level || a.quote != b.quote {
		return false
	}
	for i := l.lowerBound(min(a.first, b.first)); i < len(l.blocks) && l.blocks[i].first < max(a.first, b.first); i++ {
		between := &l.blocks[i]
		if !between.inList() || between.quote != a.quote ||
			between.kind == markdown.Item && (between.level < a.level || between.level == a.level && !between.ordered) {
			return false
		}
	}
	return true
}

// splitOrderedMarker cuts an ordered item's line around its number.
func splitOrderedMarker(line string) (prefix string, number int, rest string, ok bool) {
	body := strings.TrimLeft(line, " \t>")
	digits := len(body) - len(strings.TrimLeft(body, "0123456789"))
	if digits == 0 || digits > 9 || digits+1 >= len(body) || body[digits] != '.' && body[digits] != ')' ||
		body[digits+1] != ' ' && body[digits+1] != '\t' {
		return "", 0, "", false
	}
	number, _ = strconv.Atoi(body[:digits])
	return line[:len(line)-len(body)], number, body[digits:], true
}

// renumberOrderedSpan gives the items of a reordered stretch of a list the
// numbers that stretch had before. A list that repeats one number keeps it.
func renumberOrderedSpan(before, after, item, nl string) string {
	prefix, _, _, ok := splitOrderedMarker(item)
	if !ok {
		return after
	}
	var numbers []int
	for line := range strings.SplitSeq(before, nl) {
		if at, number, _, ok := splitOrderedMarker(line); ok && at == prefix {
			numbers = append(numbers, number)
		}
	}
	if len(numbers) < 2 || numbers[0] == numbers[1] {
		return after
	}
	lines := strings.Split(after, nl)
	next := numbers[0]
	for i, line := range lines {
		if at, _, rest, ok := splitOrderedMarker(line); ok && at == prefix {
			lines[i] = at + strconv.Itoa(next) + rest
			next++
		}
	}
	return strings.Join(lines, nl)
}

func (w *previewWindow) updateBlockGutterHover(pt gfx.Point) {
	if w.mode != modePreview || w.sourceView == nil || w.readOnly || w.liveTooLarge() {
		if w.gutter.hoverValid {
			w.gutter.hoverValid = false
			w.gutter.hoverLine = 0
			w.wakes.Invalidate()
		}
		return
	}
	line, ok := w.sourceView.LineAt(pt.Y)
	if !ok || line < w.fmLines {
		if w.gutter.hoverValid {
			w.gutter.hoverValid = false
			w.gutter.hoverLine = 0
			w.wakes.Invalidate()
		}
		return
	}
	if !w.gutter.hoverValid || line != w.gutter.hoverLine {
		w.gutter.hoverValid = true
		w.gutter.hoverLine = line
		w.wakes.Invalidate()
	}
}

// activeBlockSpan resolves the 0-based inclusive line range for the block
// containing line using the live block index when available.
func (w *previewWindow) activeBlockSpan(line int) (int, int, bool) {
	v := w.sourceView
	if v == nil {
		return 0, 0, false
	}
	src := v.TextSnapshot()
	lines := src.LineCount()
	if line < w.fmLines || line >= lines {
		return 0, 0, false
	}
	if l := w.live; l != nil && len(l.blocks) > 0 {
		i := l.lowerBound(line)
		if i < len(l.blocks) && l.blocks[i].first <= line && line <= l.blocks[i].last {
			first := max(l.blocks[i].first, w.fmLines)
			last := min(l.blocks[i].last, lines-1)
			return first, last, first <= last
		}
	}
	return line, line, true
}

func (w *previewWindow) tryToggleTaskAtPoint(pt gfx.Point) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() || w.liveTooLarge() {
		return false
	}
	line, ok := v.LineAt(pt.Y)
	if !ok || line < w.fmLines || !w.proseLine(line) {
		return false
	}
	b := w.flowBlock(line)
	if b == nil || b.first != line || !b.task {
		return false
	}
	// A little around the box, but not the text: a press there is for the caret.
	text := v.TextLeft() + b.insetLeft()
	if v.TextLeft() <= 0 || pt.X < text-flowListStep || pt.X > text-2 {
		return false
	}
	return w.toggleTaskOnLine(line)
}

func (w *previewWindow) toggleTaskOnLine(line int) bool {
	v := w.sourceView
	if v == nil || w.isReadOnly() || v.IsComposing() {
		return false
	}
	src := v.TextSnapshot()
	if line < 0 || line >= src.LineCount() {
		return false
	}
	raw := strings.TrimSuffix(src.Line(line), "\r")
	m := taskLineRe.FindStringSubmatchIndex(raw)
	if m == nil {
		return false
	}
	markStart := src.LineStart(line) + m[4]
	markEnd := src.LineStart(line) + m[5]
	next := "x"
	if raw[m[4]:m[5]] == "x" || raw[m[4]:m[5]] == "X" {
		next = " "
	}
	anchor, caret := v.SelectionOffsets()
	return w.replaceSource(markStart, markEnd, next, anchor, caret)
}

func (w *previewWindow) declareBlockGutter(look windowLook) {
	v := w.sourceView
	if w.mode != modePreview || v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() ||
		w.liveTooLarge() || w.slash != nil || w.contentsOpen || w.sourceArea.Width < 220 {
		w.gutter.menuOpen = false
		return
	}
	textLeft := v.TextLeft()
	if textLeft-w.sourceArea.X < 44 {
		w.gutter.menuOpen = false
		return
	}
	w.ensureGutterDragHandlers()
	startLine, endLine, ok := w.currentGutterBlockSpan()
	if !ok {
		w.gutter.menuOpen = false
		return
	}
	if w.gutter.dragging {
		startLine, endLine = w.gutter.dragStartLine, w.gutter.dragEndLine
	}
	y := v.LineTop(startLine)
	if bounds, ok := v.DocBlockBounds(startLine); ok && bounds.Height > 0 {
		firstLineH := w.bodyLineHeight()
		if blk := w.flowBlock(startLine); blk != nil && blk.kind == markdown.Heading {
			t := headingType[min(max(blk.level, 1), 6)]
			firstLineH = w.around.bodyFontSize() * t.size * t.line
		}
		y = bounds.Y + max(0, (firstLineH-22)*0.5)
	}
	if y < w.sourceArea.Y-4 || y > w.sourceArea.Bottom()-24 {
		return
	}
	gutterRect := ui.Rect{
		X:      max(w.sourceArea.X+2, textLeft-44),
		Y:      max(w.sourceArea.Y, y),
		Width:  40,
		Height: 24,
	}
	c := look.Colors
	ui.Key("markdown-block-gutter")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: gutterRect}).Children(func() {
		ui.Row().Fill().Gap(2).Items(ui.Center).Children(func() {
			addLabel := tr(w.lang, "block.add")
			ui.Part("block-add")
			addBtn := ui.ButtonBase(addLabel).Size(18, 22).Center().Shrink(0).Radius(4).
				Hover(ui.Look{}.Background(c.Hover)).
				Pressed(ui.Look{}.Background(c.Active)).
				Focus(ui.Look{}.Ring(2, c.Accent)).
				Tooltip(addLabel)
			addBtn.Children(func() { ui.Icon(icons.Plus).Size(13, 13).Color(c.Subtle) })
			if addBtn.Clicked() {
				w.gutter.menuOpen = false
				w.insertBlockBelow(endLine)
			}

			actLabel := tr(w.lang, "block.actions")
			ui.Part("block-handle")
			handleCtrl := ui.Control(actLabel, &w.gutter.handleInput).Size(18, 22).Shrink(0).Radius(4).
				Hover(ui.Look{}.Background(c.Hover)).
				Tooltip(actLabel).
				Draw(func(dc *ui.DrawContext) {
					if w.gutter.menuOpen || w.gutter.dragging {
						dc.Canvas.Rounded(dc.Rect, 4, c.Active)
					}
					iconRect := gfx.Rect{
						X:      dc.Rect.X + (dc.Rect.Width-13)*0.5,
						Y:      dc.Rect.Y + (dc.Rect.Height-13)*0.5,
						Width:  13,
						Height: 13,
					}
					dc.Canvas.DrawIcon(icons.GripVertical, iconRect, c.Subtle)
				})
			if w.gutter.menuOpen {
				w.declareBlockMenuPopover(handleCtrl, look)
			}
		})
	})
	if w.gutter.dragging && w.gutter.dragMoved {
		w.declareBlockDragFeedback(look)
	}
}

func (w *previewWindow) declareBlockDragFeedback(look windowLook) {
	v, l := w.sourceView, w.live
	if v == nil || l == nil {
		return
	}
	c := look.Colors
	if idx := w.gutter.dragTarget; idx >= 0 && idx < len(l.blocks) {
		b := l.blocks[idx]
		lineY := v.LineTop(b.first) - 2
		if w.gutter.dragAfter {
			lineY = v.LineTop(b.last+1) - 1
		}
		if lineY >= w.sourceArea.Y && lineY <= w.sourceArea.Bottom() {
			lineX := max(w.sourceArea.X, v.TextLeft())
			lineW := max(v.TextRight()-lineX, 40)
			ui.Key("markdown-drag-line")
			ui.Overlay(ui.OverlaySpec{Band: ui.LayerDrag, Bounds: ui.Rect{
				X: lineX, Y: lineY, Width: lineW, Height: 2,
			}}).Radius(1).Background(c.Accent)
		}
	}
	ghostW := min(float32(240), max(120, w.sourceArea.Width-24))
	gx := min(max(w.sourceArea.X+8, w.gutter.dragPoint.X+14), w.sourceArea.Right()-ghostW-8)
	gy := min(max(w.sourceArea.Y+8, w.gutter.dragPoint.Y+12), w.sourceArea.Bottom()-34)
	label := w.gutter.dragLabel
	if label == "" {
		label = tr(w.lang, "block.actions")
	}
	ui.Key("markdown-drag-ghost")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerDrag, Bounds: ui.Rect{X: gx, Y: gy, Width: ghostW, Height: 28}}).
		Radius(6).Background(c.Panel).Border(1, c.Accent).Shadow(gfx.ShadowMD).PadX(10).Items(ui.Center).Children(func() {
		ui.Text(label).FontSize(12).Color(c.Text).Ellipsis()
	})
}

type blockKindChoice struct {
	id       string
	labelKey string
	badge    string
	icon     gfx.Icon
	hasIcon  bool
}

var turnIntoChoices = [...]blockKindChoice{
	{id: "paragraph", labelKey: "block.paragraph", badge: "T"},
	{id: "h1", labelKey: "slash.h1", badge: "H1"},
	{id: "h2", labelKey: "slash.h2", badge: "H2"},
	{id: "h3", labelKey: "slash.h3", badge: "H3"},
	{id: "bullet", labelKey: "slash.bullet", icon: icons.ListTree, hasIcon: true},
	{id: "ordered", labelKey: "slash.ordered", badge: "1."},
	{id: "task", labelKey: "slash.task", icon: icons.ListChecks, hasIcon: true},
	{id: "quote", labelKey: "slash.quote", icon: icons.MessageSquare, hasIcon: true},
	{id: "callout", labelKey: "slash.callout", icon: icons.Sparkles, hasIcon: true},
}

func (w *previewWindow) blockKindTitle(id string) string {
	if id == "paragraph" {
		return tr(w.lang, "block.paragraph")
	}
	for i := range slashCatalog {
		if slashCatalog[i].id == id {
			return slashCatalog[i].title(w.lang)
		}
	}
	return tr(w.lang, "block.paragraph")
}

func (w *previewWindow) currentLineBlockKind(line int) string {
	v := w.sourceView
	if v == nil {
		return "paragraph"
	}
	src := v.TextSnapshot()
	if line < 0 || line >= src.LineCount() {
		return "paragraph"
	}
	raw := strings.TrimSpace(strings.TrimSuffix(src.Line(line), "\r"))
	switch {
	case strings.HasPrefix(raw, "### "):
		return "h3"
	case strings.HasPrefix(raw, "## "):
		return "h2"
	case strings.HasPrefix(raw, "# "):
		return "h1"
	case taskLineRe.MatchString(raw):
		return "task"
	case alertTagRe.MatchString(raw):
		return "callout"
	case strings.HasPrefix(raw, "> "):
		return "quote"
	case strings.HasPrefix(raw, "- ") || strings.HasPrefix(raw, "* ") || strings.HasPrefix(raw, "+ "):
		return "bullet"
	case listPrefix.MatchString(raw):
		return "ordered"
	default:
		return "paragraph"
	}
}

func (w *previewWindow) declareBlockMenuPopover(anchor ui.Box, look windowLook) {
	c := look.Colors
	startLine, endLine := w.gutter.menuStartLine, w.gutter.menuEndLine
	currentKind := w.currentLineBlockKind(startLine)
	title := tr(w.lang, "block.actions")
	ui.Popover(anchor, &w.gutter.menuOpen, ui.PopoverSpec{Align: ui.Start, Width: 216, ConsumeOutsidePress: true, Title: title}, func() {
		ui.Column().FillWidth().Pad(4).Gap(2).Children(func() {
			ui.Row().FillWidth().Height(22).PadX(8).Items(ui.Center).Children(func() {
				ui.Text(tr(w.lang, "block.turnInto")).FontSize(11).Weight(gfx.WeightMedium).Color(c.Subtle)
			})
			for _, choice := range turnIntoChoices {
				label := w.blockKindTitle(choice.id)
				active := choice.id == currentKind
				ui.Key("turn-" + choice.id)
				btn := ui.ButtonBase(label).FillWidth().Height(26).PadX(8).Radius(4).
					Hover(ui.Look{}.Background(c.Hover)).
					Pressed(ui.Look{}.Background(c.Active)).
					Focus(ui.Look{}.Ring(2, c.Accent))
				if active {
					btn = btn.Background(c.Selection)
				}
				btn.Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
						ui.Row().Size(20, 20).Center().Shrink(0).Radius(4).Background(c.Panel).Children(func() {
							if choice.hasIcon {
								ui.Icon(choice.icon).Size(13, 13).Color(c.Subtle)
							} else {
								ui.Text(choice.badge).FontSize(10.5).Weight(gfx.WeightMedium).Color(c.Subtle)
							}
						})
						ui.Text(label).FontSize(12.5).Color(c.Text).Ellipsis().Grow(1).Shrink(1)
						if active {
							ui.Icon(icons.Check).Size(13, 13).Color(c.Accent)
						}
					})
				})
				if btn.Clicked() {
					w.gutter.menuOpen = false
					w.convertBlockKind(startLine, endLine, choice.id)
				}
			}
			ui.Divider().Height(1)
			w.declareBlockMenuAction("move-up", tr(w.lang, "block.moveUp"), icons.ArrowUp, c, func() {
				w.moveBlock(startLine, endLine, -1)
			})
			w.declareBlockMenuAction("move-down", tr(w.lang, "block.moveDown"), icons.ArrowDown, c, func() {
				w.moveBlock(startLine, endLine, 1)
			})
			w.declareBlockMenuAction("duplicate", tr(w.lang, "block.duplicate"), icons.Copy, c, func() {
				w.duplicateBlock(startLine, endLine)
			})
			w.declareBlockMenuAction("delete", tr(w.lang, "block.delete"), icons.Trash2, c, func() {
				w.deleteBlock(startLine, endLine)
			})
		})
	})
}

func (w *previewWindow) declareBlockMenuAction(id, label string, icon gfx.Icon, c palette, action func()) {
	ui.Key("block-act-" + id)
	btn := ui.ButtonBase(label).FillWidth().Height(26).PadX(8).Radius(4).
		Hover(ui.Look{}.Background(c.Hover)).
		Pressed(ui.Look{}.Background(c.Active)).
		Focus(ui.Look{}.Ring(2, c.Accent))
	btn.Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Icon(icon).Size(14, 14).Color(c.Subtle)
			ui.Text(label).FontSize(12.5).Color(c.Text).Ellipsis().Grow(1).Shrink(1)
		})
	})
	if btn.Clicked() {
		w.gutter.menuOpen = false
		action()
	}
}

func (w *previewWindow) insertBlockBelow(endLine int) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	if endLine < 0 || endLine >= src.LineCount() {
		return false
	}
	nl := w.newline()
	_, to := src.LineSpan(endLine)
	at := to
	if at > 0 && at <= src.Len() && src.ByteAt(at-1) == '\r' {
		at--
	}
	insert := nl + nl
	caret := at + len(insert)
	if !w.replaceSource(at, at, insert, caret, caret) {
		return false
	}
	w.gutter.hoverValid = false
	w.updateSlash(true)
	return true
}

func (w *previewWindow) convertBlockKind(startLine, endLine int, kind string) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	if startLine < w.fmLines || endLine >= src.LineCount() || startLine > endLine {
		return false
	}
	from := src.LineStart(startLine)
	to := src.LineEnd(endLine)
	if to > from && src.ByteAt(to-1) == '\r' {
		to--
	}
	raw, _ := src.Substring(from, to)
	nl := w.newline()
	rawLines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")

	// Strip existing alert header line if converting away from a callout.
	if len(rawLines) > 1 && alertTagRe.MatchString(rawLines[0]) {
		rawLines = rawLines[1:]
	}
	plain := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		cleaned := stripBlockRe.ReplaceAllString(line, "$1")
		plain = append(plain, cleaned)
	}

	var out []string
	switch kind {
	case "paragraph":
		out = plain
	case "h1", "h2", "h3":
		prefix := "# "
		if kind == "h2" {
			prefix = "## "
		} else if kind == "h3" {
			prefix = "### "
		}
		joined := strings.TrimSpace(strings.Join(plain, " "))
		out = []string{prefix + joined}
	case "bullet":
		for _, line := range plain {
			out = append(out, "- "+strings.TrimLeft(line, " \t"))
		}
	case "ordered":
		for i, line := range plain {
			out = append(out, itoa(i+1)+". "+strings.TrimLeft(line, " \t"))
		}
	case "task":
		for _, line := range plain {
			out = append(out, "- [ ] "+strings.TrimLeft(line, " \t"))
		}
	case "quote":
		for _, line := range plain {
			out = append(out, "> "+strings.TrimLeft(line, " \t"))
		}
	case "callout":
		out = append(out, "> [!NOTE]")
		for _, line := range plain {
			out = append(out, "> "+strings.TrimLeft(line, " \t"))
		}
	default:
		return false
	}
	replacement := strings.Join(out, nl)
	caret := from + len(replacement)
	w.gutter.hoverValid = false
	return w.replaceSource(from, to, replacement, caret, caret)
}

func (w *previewWindow) siblingBlockRange(startLine, endLine, delta int) (int, int, bool) {
	v := w.sourceView
	if v == nil || delta == 0 {
		return 0, 0, false
	}
	src := v.TextSnapshot()
	lines := src.LineCount()
	if l := w.live; l != nil && len(l.blocks) > 0 {
		idx := l.lowerBound(startLine)
		if idx < len(l.blocks) && l.blocks[idx].first <= startLine && startLine <= l.blocks[idx].last {
			next := idx + delta
			if next >= 0 && next < len(l.blocks) {
				a, b := l.blocks[next].first, l.blocks[next].last
				if a >= w.fmLines && b < lines {
					return a, b, true
				}
			}
		}
	}
	// Fallback: scan adjacent non-blank line range.
	if delta < 0 {
		cur := startLine - 1
		for cur >= w.fmLines && strings.TrimSpace(src.Line(cur)) == "" {
			cur--
		}
		if cur < w.fmLines {
			return 0, 0, false
		}
		return cur, cur, true
	}
	cur := endLine + 1
	for cur < lines && strings.TrimSpace(src.Line(cur)) == "" {
		cur++
	}
	if cur >= lines {
		return 0, 0, false
	}
	return cur, cur, true
}

func (w *previewWindow) moveBlock(startLine, endLine, delta int) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || delta == 0 {
		return false
	}
	otherStart, otherEnd, ok := w.siblingBlockRange(startLine, endLine, delta)
	if !ok {
		return false
	}
	src := v.TextSnapshot()
	aStart, aEnd := startLine, endLine
	bStart, bEnd := otherStart, otherEnd
	movingUp := delta < 0
	if movingUp {
		aStart, aEnd, bStart, bEnd = otherStart, otherEnd, startLine, endLine
	}
	fromA := src.LineStart(aStart)
	toA := trimCR(src, src.LineEnd(aEnd))
	fromB := src.LineStart(bStart)
	toB := trimCR(src, src.LineEnd(bEnd))
	if toA >= fromB {
		return false
	}
	textA, _ := src.Substring(fromA, toA)
	sep, _ := src.Substring(toA, fromB)
	textB, _ := src.Substring(fromB, toB)
	swapped := textB + sep + textA
	caret := fromA
	if !movingUp {
		caret = fromA + len(textB) + len(sep)
	}
	w.gutter.hoverValid = false
	return w.replaceSource(fromA, toB, swapped, caret, caret)
}

func (w *previewWindow) duplicateBlock(startLine, endLine int) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	if startLine < w.fmLines || endLine >= src.LineCount() || startLine > endLine {
		return false
	}
	from := src.LineStart(startLine)
	to := trimCR(src, src.LineEnd(endLine))
	text, _ := src.Substring(from, to)
	nl := w.newline()
	insert := nl + nl + text
	caret := to + len(nl) + len(nl)
	w.gutter.hoverValid = false
	return w.replaceSource(to, to, insert, caret, caret+len(text))
}

func (w *previewWindow) deleteBlock(startLine, endLine int) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() {
		return false
	}
	src := v.TextSnapshot()
	if startLine < w.fmLines || endLine >= src.LineCount() || startLine > endLine {
		return false
	}
	from := src.LineStart(startLine)
	to := src.LineEnd(endLine)
	for to < src.Len() && (src.ByteAt(to) == '\r' || src.ByteAt(to) == '\n') {
		to++
	}
	// Deleting the final block: trim preceding blank separator so no dangling blank lines remain.
	if to == src.Len() && from > 0 {
		for from > 0 && (src.ByteAt(from-1) == '\n' || src.ByteAt(from-1) == '\r') {
			from--
		}
	}
	w.gutter.hoverValid = false
	return w.replaceSource(from, to, "", from, from)
}

func trimCR(src interface {
	Len() int
	ByteAt(int) byte
}, end int) int {
	if end > 0 && end <= src.Len() && src.ByteAt(end-1) == '\r' {
		return end - 1
	}
	return end
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
