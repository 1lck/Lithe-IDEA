package main

import (
	"sort"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	sourceGutterMinWidth float32 = 42
	sourceGutterGap      float32 = 10
)

func (w *previewWindow) syncScrollEnabled() bool {
	return !w.m.settings.get().DisableSyncScroll
}

func (w *previewWindow) showSourceLineNumbers() bool {
	return w.m.settings.get().ShowSourceLineNumbers
}

func (w *previewWindow) declareSyncScrollButton(look windowLook) {
	if w.mode != modeSplit {
		return
	}
	on := w.syncScrollEnabled()
	label := tr(w.lang, "sync.on")
	icon := icons.Link2
	if !on {
		label = tr(w.lang, "sync.off")
		icon = icons.Link2Off
	}
	if w.codeButton("sync-scroll", label, icon, on, false, look).Clicked() {
		if err := w.m.settings.update(func(s *moduleSettings) { s.DisableSyncScroll = on }); err != nil {
			w.reportSettingsSaveError(err)
		} else {
			w.clearSettingsSaveError()
			if !on && w.sourceView != nil {
				_, w.lastSourceScroll = w.sourceView.ScrollOffset()
			}
		}
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) declareSourceLinesButton(look windowLook) {
	if w.mode == modeSource {
		return
	}
	on := w.showSourceLineNumbers()
	label := tr(w.lang, "gutter.show")
	if on {
		label = tr(w.lang, "gutter.hide")
	}
	if w.codeButton("source-lines", label, icons.ScrollText, on, false, look).Clicked() {
		if err := w.m.settings.update(func(s *moduleSettings) { s.ShowSourceLineNumbers = !on }); err != nil {
			w.reportSettingsSaveError(err)
		} else {
			w.clearSettingsSaveError()
			w.laidWidth = -1
		}
		w.wakes.Invalidate()
	}
}

// Image and video rewrites preserve lines but change byte offsets. Viva's
// block ranges span whole lines, excluding the final line break. Put them
// back in the original body before layout so all anchor users agree.
func (w *previewWindow) restorePreviewSourceRanges(processed string) {
	if processed == w.source {
		return
	}
	starts := computeLineStarts(processed)
	if len(starts) != len(w.lineStarts) {
		return
	}
	for i := range w.doc.Blocks {
		b := &w.doc.Blocks[i]
		b.Start = w.lineStarts[lineOfOffset(starts, b.Start)]
		last := lineOfOffset(starts, b.End)
		b.End = len(w.source)
		if last+1 < len(w.lineStarts) {
			b.End = w.lineStarts[last+1] - 1
		}
		if b.End > b.Start && w.source[b.End-1] == '\r' {
			b.End--
		}
	}
}

// leadSourceFromPreview scrolls the split source pane to match the source line at the preview's
// top when bidirectional sync scrolling is enabled.
func (w *previewWindow) leadSourceFromPreview() {
	if w.mode != modeSplit || !w.syncScrollEnabled() || w.sourceView == nil || len(w.lineStarts) == 0 {
		return
	}
	offset, ok := w.view.SourceAtY(w.source, w.scroll)
	if !ok {
		return
	}
	localLine := lineOfOffset(w.lineStarts, offset)
	absLine := w.fileLine(localLine)
	origin := w.sourceView.LineTop(0)
	y := max(w.sourceView.LineTop(absLine)-origin, 0)
	x, _ := w.sourceView.ScrollOffset()
	w.sourceView.SetScrollOffset(x, y)
	_, w.lastSourceScroll = w.sourceView.ScrollOffset()
}

// followSourceScroll moves the preview to match the split source pane's top line when sync
// scrolling is enabled and the source pane moved independently.
func (w *previewWindow) followSourceScroll() {
	if w.mode != modeSplit || !w.syncScrollEnabled() || w.sourceView == nil || len(w.lineStarts) == 0 {
		return
	}
	_, scroll := w.sourceView.ScrollOffset()
	if scroll == w.lastSourceScroll {
		return
	}
	w.lastSourceScroll = scroll
	top := w.sourceView.LineTop(0) + scroll
	absLine, ok := w.sourceView.LineAt(top)
	if !ok {
		return
	}
	localLine := w.localLine(absLine)
	if localLine < 0 {
		w.scroll = 0
		return
	}
	if localLine >= len(w.lineStarts) {
		localLine = len(w.lineStarts) - 1
	}
	if y, ok := w.view.YAtSource(w.source, w.lineStarts[localLine]); ok {
		w.scroll = w.clampScroll(y)
	}
}

type sourceLineMarker struct {
	line int
	top  float32
}

// blockSourceLines maps each laid-out preview block anchor to its 1-based file-absolute source
// start line, deduplicating consecutive display blocks from the same source start line and never
// inflating counts on soft-wrapped lines.
func (w *previewWindow) blockSourceLines() []sourceLineMarker {
	if w.sourceMarkers != nil {
		return w.sourceMarkers
	}
	anchors := w.view.Anchors()
	if len(w.lineStarts) == 0 {
		anchors = nil
	}
	markers := make([]sourceLineMarker, 0, len(anchors))
	lastLine := -1
	for _, anchor := range anchors {
		localLine := lineOfOffset(w.lineStarts, anchor.Start)
		absLine := w.fileLine(localLine) + 1
		if absLine == lastLine {
			continue
		}
		lastLine = absLine
		markers = append(markers, sourceLineMarker{line: absLine, top: anchor.Top})
	}
	w.sourceMarkers = markers
	return markers
}

// Layout anchors are ordered by top. Include both clip boundaries.
func visibleSourceMarkers(markers []sourceLineMarker, top, bottom float32) []sourceLineMarker {
	first := sort.Search(len(markers), func(i int) bool { return markers[i].top >= top })
	markers = markers[first:]
	end := sort.Search(len(markers), func(i int) bool { return markers[i].top > bottom })
	return markers[:end]
}

func (w *previewWindow) sourceGutterWidth(canvas *gfx.Canvas, look windowLook) float32 {
	if !w.showSourceLineNumbers() {
		return 0
	}
	maxLine := max(w.fileLine(max(len(w.lineStarts)-1, 0))+1, 1)
	digits := strconv.Itoa(maxLine)
	fontSize := max(look.Theme.Metrics.FontSizeS, 11)
	cell, _ := canvas.MonoCellSize(fontSize, gfx.MonoSystem)
	return max(float32(len(digits))*cell+16, sourceGutterMinWidth)
}

func (w *previewWindow) paintSourceLineGutter(dc *ui.DrawContext, look windowLook, gutterX, gutterWidth, originY float32) {
	if !w.showSourceLineNumbers() || gutterWidth <= 0 {
		return
	}
	markers := w.blockSourceLines()
	if len(markers) == 0 {
		return
	}
	dc.Canvas.Clip(dc.Rect)
	defer dc.Canvas.Unclip()

	dividerX := gutterX + gutterWidth - 1
	dc.Canvas.Fill(gfx.Rect{X: dividerX, Y: dc.Rect.Y, Width: 1, Height: dc.Rect.Height}, look.Colors.Line)

	fontSize := max(look.Theme.Metrics.FontSizeS, 11)
	cell, _ := dc.Canvas.MonoCellSize(fontSize, gfx.MonoSystem)
	style := gfx.TextStyle{
		Size:   fontSize,
		Weight: gfx.WeightRegular,
		Color:  look.Colors.Subtle,
		Mono:   true,
	}
	topClip := dc.Rect.Y - 24
	bottomClip := dc.Rect.Y + dc.Rect.Height + 4
	for _, m := range visibleSourceMarkers(markers, topClip-originY, bottomClip-originY) {
		y := originY + m.top
		text := strconv.Itoa(m.line)
		textW := float32(len(text)) * cell
		x := max(gutterX+2, dividerX-6-textW)
		dc.Canvas.Label(text, gfx.Rect{X: x, Y: y, Width: textW + 4, Height: 20}, style)
	}
}
