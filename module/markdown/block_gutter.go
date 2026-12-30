// Block gutter handle, turn-into conversion, move, duplicate, delete and task
// checkbox toggling adapted from MarkStack cmd/markstack/gutter_{handle,move}.go.
// Copyright 2026 MarkStack Contributors. Apache-2.0, see LICENSE.markstack.

package main

import (
	"regexp"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const blockGutterReserve float32 = 46

type blockGutterState struct {
	hoverValid    bool
	hoverLine     int
	menuOpen      bool
	menuStartLine int
	menuEndLine   int

	handleInput ui.Handlers
}

var (
	taskLineRe   = regexp.MustCompile(`^([ \t]*[-+*][ \t]+)\[([ xX])\]([ \t]+|$)`)
	stripBlockRe = regexp.MustCompile(`^([ \t]*)(?:#{1,6}[ \t]+|[-+*][ \t]+\[[ xX]\][ \t]+|[-+*][ \t]+|[0-9]{1,9}[.)][ \t]+|>[ \t]*)`)
	alertTagRe   = regexp.MustCompile(`^[ \t]*>[ \t]*\[!(?:NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*$`)
)

func (w *previewWindow) closeWritingPopovers() {
	w.gutter.menuOpen = false
	w.cancelStructureDrag(false)
	w.formatTurnOpen = false
	w.formatLinkOpen = false
}

func (w *previewWindow) ensureGutterDragHandlers() {
	if w.gutter.handleInput.Pointer != nil {
		return
	}
	w.gutter.handleInput = ui.Handlers{
		Role:   gfx.RoleButton,
		Cursor: gfx.PointerCursorHand,
		Pointer: func(e gfx.PointerEvent) gfx.EventResult {
			if e.Kind != gfx.PointerDown || e.Button != gfx.PointerButtonPrimary {
				return gfx.EventResult{}
			}
			start, end, ok := w.currentGutterBlockSpan()
			if !ok {
				return gfx.EventResult{}
			}
			w.startBlockDrag(start, end, e)
			return gfx.EventResult{Handled: true, Repaint: true}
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
		_, caret := v.SelectionOffsets()
		targetLine = v.TextSnapshot().LineOf(caret)
	}
	return w.activeBlockSpan(targetLine)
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
	start := src.LineStart(startLine)
	line, _ := src.Substring(start, min(start+dragLabelBytes, src.LineEnd(startLine)))
	line = strings.TrimSpace(shortDragLabel(line))
	cleaned := strings.TrimSpace(stripBlockRe.ReplaceAllString(line, ""))
	if cleaned == "" {
		cleaned = line
	}
	return cleaned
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
	textLeft := v.TextLeft()
	if textLeft <= 0 || pt.X < textLeft-6 || pt.X > textLeft+34 {
		return false
	}
	line, ok := v.LineAt(pt.Y)
	if !ok || line < w.fmLines || !w.proseLine(line) {
		return false
	}
	return w.toggleTaskOnLine(line)
}

func (w *previewWindow) toggleTaskOnLine(line int) bool {
	v := w.sourceView
	if v == nil || v.ReadOnly() || v.IsComposing() {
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
		w.liveTooLarge() || w.slash != nil || w.contentsOpen || w.sourceArea.Width < 220 || w.sourceArea.X < 44 {
		w.gutter.menuOpen = false
		return
	}
	w.ensureGutterDragHandlers()
	startLine, endLine, ok := w.currentGutterBlockSpan()
	if !ok {
		w.gutter.menuOpen = false
		return
	}
	if w.drag.active && w.drag.list == nil {
		startLine, endLine = w.drag.menu.first, w.drag.menu.last
	}
	y := v.LineTop(startLine)
	if y < w.sourceArea.Y-4 || y > w.sourceArea.Bottom()-24 {
		return
	}
	gutterRect := ui.Rect{
		X:      w.sourceArea.X - 42,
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

			if w.m.settings.get().HideBlockHandle {
				w.gutter.menuOpen = false
				return
			}
			actLabel := tr(w.lang, "block.actions")
			ui.Part("block-handle")
			handleCtrl := ui.Control(actLabel, &w.gutter.handleInput).Size(18, 22).Shrink(0).Radius(4).
				Hover(ui.Look{}.Background(c.Hover)).
				Tooltip(tr(w.lang, "move.block")).
				Draw(func(dc *ui.DrawContext) {
					if w.gutter.menuOpen || w.drag.active && w.drag.list == nil {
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

func (w *previewWindow) moveBlock(startLine, endLine, delta int) bool {
	if !w.canMove() || delta == 0 {
		return false
	}
	units := w.movableBlocks()
	i := unitAt(units, startLine)
	j := i + delta
	if i < 0 || units[i].first > startLine || units[i].last < endLine || j < 0 || j >= len(units) {
		return false
	}
	w.submitMove(w.captureMove(units[i]), units[j], delta > 0)
	return true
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
