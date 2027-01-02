package main

import (
	"encoding/base64"
	"math"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	widthNarrowPx              = 640
	widthStandardPx            = 760
	widthWidePx                = 960
	widthCustomMinPx           = 360
	widthCustomMaxPx           = 2400
	splitMinPanePx     float32 = 180
	splitBarPx                 = 8
	splitMinRatio              = 0.15
	splitMaxRatio              = 1 - splitMinRatio
	maxRememberedFiles         = 256
)

type viewMode string

const (
	modeSplit   viewMode = "split"
	modeSource  viewMode = "source"
	modePreview viewMode = "preview"
)

type fileModeEntry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
}

type splitPaneTrack struct {
	state          ui.SplitterState
	dragStartRatio float32
	dragStartPos   float32
	initialized    bool
	previewFirst   bool
}

// Viva recalculates Ratio even when a pane minimum prevents the splitter from moving.
func (t *splitPaneTrack) dragChanged() bool {
	if t.state.Dragging() {
		if t.dragStartRatio == 0 {
			t.dragStartRatio = t.state.Ratio
			t.dragStartPos = t.state.Pos
		}
		return false
	}
	start := t.dragStartRatio
	t.dragStartRatio = 0
	// A clamped position can round by a fraction of a pixel when Viva
	// recalculates the ratio and converts it back to a screen position.
	if start > 0 && math.Abs(float64(t.state.Pos-t.dragStartPos)) < 0.01 {
		t.state.Ratio = start
		return false
	}
	return start > 0 && start != t.state.Ratio
}

type resolvedLayout struct {
	WidthPreset     string
	MaxWidth        int
	ContentWidth    float64
	OffsetX         float64
	SplitPlacement  string
	Vertical        bool
	PreviewFirst    bool
	HorizontalRatio float64
	VerticalRatio   float64
	ActiveRatio     float64
	DefaultMode     viewMode
	EffectiveMode   viewMode
	FromFileMemory  bool
}

func normalizeWidthPreset(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "narrow":
		return "narrow"
	case "standard":
		return "standard"
	case "wide":
		return "wide"
	case "full":
		return "full"
	case "custom":
		return "custom"
	default:
		return "wide"
	}
}

func normalizePlacement(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "left":
		return "left"
	case "bottom":
		return "bottom"
	case "top":
		return "top"
	default:
		return "right"
	}
}

func normalizeViewMode(raw string) viewMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "source":
		return modeSource
	case "split":
		return modeSplit
	default:
		// The original preview preference and live editing share one view.
		return modePreview
	}
}

func clampSplitRatio(raw, availableSpan float64) float64 {
	r := raw
	if math.IsNaN(r) || math.IsInf(r, 0) || r <= 0 {
		r = 0.5
	}
	r = min(max(r, splitMinRatio), splitMaxRatio)
	if availableSpan > 0 {
		minR := min(float64(splitMinPanePx)/availableSpan, 0.5)
		lo := max(splitMinRatio, minR)
		hi := max(1-lo, lo)
		r = min(max(r, lo), hi)
	}
	return math.Round(r*10000) / 10000
}

func upsertFileMode(entries []fileModeEntry, path string, mode viewMode) []fileModeEntry {
	key := filepath.ToSlash(filepath.Clean(strings.TrimSpace(path)))
	if key == "" || key == "." {
		return entries
	}
	out := make([]fileModeEntry, 0, min(len(entries)+1, maxRememberedFiles))
	out = append(out, fileModeEntry{Path: key, Mode: string(mode)})
	for _, e := range entries {
		if len(out) >= maxRememberedFiles {
			break
		}
		p := filepath.ToSlash(filepath.Clean(strings.TrimSpace(e.Path)))
		if p == "" || p == "." || p == key {
			continue
		}
		out = append(out, fileModeEntry{Path: p, Mode: string(normalizeViewMode(e.Mode))})
	}
	return out
}

func resolveLayout(s moduleSettings, viewportWidth, padding, availableSpan float64, filePath string) resolvedLayout {
	preset := normalizeWidthPreset(s.ContentWidthPreset)
	maxWidth := widthWidePx
	switch preset {
	case "narrow":
		maxWidth = widthNarrowPx
	case "standard":
		maxWidth = widthStandardPx
	case "wide":
		maxWidth = widthWidePx
	case "full":
		maxWidth = 0
	case "custom":
		if s.CustomContentWidth <= 0 {
			maxWidth = widthStandardPx
		} else {
			maxWidth = min(max(s.CustomContentWidth, widthCustomMinPx), widthCustomMaxPx)
		}
	}

	pad := max(padding, 0)
	avail := max(viewportWidth-2*pad, 0)
	contentW, offsetX := avail, 0.0
	if maxWidth > 0 && avail > float64(maxWidth) {
		contentW = float64(maxWidth)
		offsetX = math.Floor((avail - contentW) * 0.5)
	}

	placement := normalizePlacement(s.SplitPlacement)
	vertical := placement == "top" || placement == "bottom"
	previewFirst := placement == "left" || placement == "top"
	hRatio := clampSplitRatio(s.SplitRatioH, 0)
	vRatio := clampSplitRatio(s.SplitRatioV, 0)
	active := hRatio
	if vertical {
		active = vRatio
	}
	active = clampSplitRatio(active, availableSpan)

	defMode := normalizeViewMode(s.DefaultViewMode)
	effective := defMode
	fromMem := false
	key := filepath.ToSlash(filepath.Clean(strings.TrimSpace(filePath)))
	if s.RememberFileMode && key != "" && key != "." {
		for _, e := range s.FileModes {
			if filepath.ToSlash(filepath.Clean(strings.TrimSpace(e.Path))) == key {
				effective = normalizeViewMode(e.Mode)
				fromMem = true
				break
			}
		}
	}

	return resolvedLayout{
		WidthPreset:     preset,
		MaxWidth:        maxWidth,
		ContentWidth:    contentW,
		OffsetX:         offsetX,
		SplitPlacement:  placement,
		Vertical:        vertical,
		PreviewFirst:    previewFirst,
		HorizontalRatio: hRatio,
		VerticalRatio:   vRatio,
		ActiveRatio:     active,
		DefaultMode:     defMode,
		EffectiveMode:   effective,
		FromFileMemory:  fromMem,
	}
}

// Document IDs are session-local. Scope project-relative paths by workspace instead.
func modeMemoryKey(workspace, path string) string {
	if workspace == "" || path == "" {
		return ""
	}
	return "ws-" + base64.RawURLEncoding.EncodeToString([]byte(workspace)) + "/" + base64.RawURLEncoding.EncodeToString([]byte(filepath.ToSlash(filepath.Clean(path))))
}

func (w *previewWindow) applyOpenViewMode() {
	layout := resolveLayout(w.m.settings.get(), 0, float64(previewPadding), 0, modeMemoryKey(w.rootID, w.path))
	w.mode = layout.EffectiveMode
}

func (w *previewWindow) switchViewMode(next viewMode) {
	if w.mode == next {
		return
	}
	if w.mode == modePreview {
		w.syncPreview()
		w.stopLiveEditing()
	}
	w.slash = nil
	w.closeWritingPopovers()
	w.mode = next
	w.focusSource = true
	path := modeMemoryKey(w.rootID, w.path)
	if w.m.settings.get().RememberFileMode && path != "" {
		if err := w.m.settings.update(func(s *moduleSettings) {
			s.FileModes = upsertFileMode(s.FileModes, path, next)
		}); err != nil {
			w.reportSettingsSaveError(err)
		} else {
			w.clearSettingsSaveError()
		}
	}
	w.wakes.Invalidate()
}

func sourceContent(text string) editorview.Content {
	return editorview.PrepareText(rope.FromString(text))
}

func (w *previewWindow) sourceLabel() string {
	if w.path == "" {
		return tr(w.lang, "mode.source")
	}
	return filepath.Base(w.path)
}

func (w *previewWindow) closeSource() {
	w.slash = nil
	w.closeWritingPopovers()
	w.sourceArea = gfx.Rect{}
	w.live = nil
	w.previewDirty = false
	if w.sourceView != nil {
		w.imagePastes = nil
		w.sourceView.Close()
		w.sourceView = nil
		w.sourceInput = ui.Handlers{}
	}
}

func (w *previewWindow) ensureSourceEditor() *editorview.View {
	if w.sourceView != nil {
		return w.sourceView
	}
	v := editorview.New(editorview.Config{
		Label:   w.sourceLabel(),
		Content: sourceContent(w.rawSource),
		Notify:  w.wakes.Invalidate,
		OnEdit:  w.sourceEdited,
	})
	v.SetReadOnly(w.readOnly || w.editFailed)
	if w.mode == modePreview && w.fmLines == 0 && !w.liveTooLarge() {
		w.placeBodyCaret(v, 0)
	}
	w.sourceView = v
	w.sourceInput = ui.Handlers{
		Role: gfx.RoleTerminal,
		Text: w.writingInput(v),
		Key: func(e gfx.KeyEvent) gfx.EventResult {
			if w.findShortcut(e) {
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			if w.writingKey(e) {
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			result, _ := v.Key(e)
			if !e.Release && !v.IsComposing() && e.Key == gfx.KeyBackspace {
				if w.slash != nil {
					w.updateSlash(false)
				}
				w.updateEmojiMenu()
			}
			return result
		},
		Pointer: func(e gfx.PointerEvent) gfx.EventResult {
			pt := gfx.Point{X: e.X, Y: e.Y}
			if e.Kind == gfx.PointerMove {
				w.updateBlockGutterHover(pt)
			}
			if e.Kind == gfx.PointerDown {
				w.slash = nil
				w.emoji = nil
				w.formatTurnOpen = false
				w.formatLinkOpen = false
				if e.Button == gfx.PointerButtonPrimary && w.mode == modePreview && w.tryToggleTaskAtPoint(pt) {
					return gfx.EventResult{Handled: true, Repaint: true}
				}
			}
			result, _ := v.Pointer(e)
			return result
		},
		Scroll: func(e gfx.ScrollEvent) gfx.EventResult {
			w.slash = nil
			w.emoji = nil
			_, before := v.ScrollOffset()
			result, _ := v.Scroll(e)
			if _, after := v.ScrollOffset(); before != after {
				w.followSourceScroll()
			}
			return result
		},
	}
	return v
}

func (w *previewWindow) sourceShortcut(event gfx.KeyEvent) gfx.EventResult {
	if w.sourceView == nil || w.code.fullscreen.open {
		return gfx.EventResult{}
	}
	if w.findShortcut(event) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if w.writingShortcut(event) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	result, _ := w.sourceView.Shortcut(event)
	return result
}

var editorModes = [...]struct {
	mode viewMode
	icon gfx.Icon
}{
	{modeSource, icons.FileCode},
	{modePreview, icons.Pencil},
	{modeSplit, icons.Columns2},
}

func (w *previewWindow) declareModeSwitch(look windowLook) {
	c := look.Colors
	ui.Row().Height(28).Pad(2).Gap(1).Shrink(0).Radius(7).Background(c.Panel).Border(1, c.Line).Items(ui.Center).Children(func() {
		for _, entry := range editorModes {
			label := tr(w.lang, "mode."+string(entry.mode))
			selected := w.mode == entry.mode
			ui.Part("mode-" + string(entry.mode))
			button := ui.ButtonBase(label).Height(22).Shrink(0).Radius(5).Center().Tooltip(label).
				Hover(ui.Look{}.Background(c.Hover)).Focus(ui.Look{}.Ring(2, c.Accent))
			ink := c.Subtle
			if selected {
				button.Background(c.Editor).Border(1, c.Line)
				ink = c.Text
			}
			button.Width(24)
			button.Children(func() {
				ui.Icon(entry.icon).Size(14, 14).Color(ink)
			})
			if button.Clicked() {
				w.switchViewMode(entry.mode)
			}
		}
	})
}

func (w *previewWindow) declareSourcePane(look windowLook) {
	v := w.ensureSourceEditor()
	w.takeDroppedFiles()
	page := ui.Column().Fill().Background(look.Colors.Editor).Clip()
	if !w.isReadOnly() {
		page.DropFiles(&w.drop)
	}
	page.Children(func() {
		if w.m.settings.get().ShowFormattingToolbar && !v.ReadOnly() {
			ui.Part("markdown-toolbar")
			ui.Row().FillWidth().Height(34).Shrink(0).PadX(4).Gap(2).Items(ui.Center).Clip().Children(func() {
				w.declareFormatButtons(look, w.formatRange())
			})
			ui.Divider().Height(1)
		}
		w.declareSourceLayers(look, v)
	})
}

func (w *previewWindow) declareSourceLayers(look windowLook, v *editorview.View) {
	ui.Stack().Fill().Clip().Children(func() {
		ui.Part("markdown-source")
		hit := ui.ID()
		ui.Part("markdown-source")
		box := ui.Control(w.sourceLabel(), &w.sourceInput).Fill().Draw(func(dc *ui.DrawContext) {
			oldArea := w.sourceArea
			w.sourceArea, w.sourceHit = dc.Rect, hit
			v.BindWithoutMinimap(hit, w.sourceInput.Parts())
			prefs := w.m.settings.get()
			if w.mode == modePreview {
				w.liveColors = look.Colors
				bodySize := w.around.bodyFontSize()
				if w.lastFontSize != 0 && w.lastFontSize != bodySize {
					v.InvalidateDocBlockLayouts(nil)
				}
				w.lastFontSize = bodySize
				v.SetFont(liveFont(dc.Canvas, w.around.mono, bodySize))
				w.prepareLiveEditing(v)
				images, texts := len(dc.Canvas.Images()), len(dc.Canvas.Texts())
				v.Paint(dc.Canvas, dc.Rect, look.liveEditorLook())
				finishMarkdownPaint(dc.Canvas, images, texts)
				if len(w.videos) > 0 && oldArea != w.sourceArea {
					dc.Canvas.RequestFrame()
				}
			} else {
				v.SetFont(editorview.Font{Face: w.around.mono, Size: w.around.fontSize})
				v.SetPresentation(editorview.Presentation{
					FocusMode:      prefs.FocusMode,
					TypewriterMode: prefs.TypewriterMode,
				})
				v.Paint(dc.Canvas, dc.Rect, look.editorLook())
			}
			if l := w.live; l != nil {
				if first, last, ok := v.VisibleLineRange(); ok && (first < l.first || last > l.last) {
					dc.Canvas.RequestFrame()
				}
			}
		})
		if w.focusSource {
			box.RequestFocus()
			w.focusSource = false
		}
		if w.mode == modePreview {
			w.declareFlowFrontMatter(look)
			w.declareLiveVideoPlayers(look)
		}
	})
}

func (w *previewWindow) declareBody(look windowLook, bounds gfx.Rect) {
	switch w.mode {
	case modePreview:
		layout := resolveLayout(w.m.settings.get(), float64(bounds.Width), float64(previewPadding), 0, "")
		// In a live document the card scrolls with the text; see declareSourcePane.
		ui.Column().Fill().Clip().Children(func() {
			if w.frontMatter != nil && !w.frontMatterInFlow() {
				w.declareFrontMatterCard(look, float32(layout.MaxWidth))
			}
			ui.Column().Fill().PadSides(8, 0, 8, 0).Children(func() {
				w.declareSourcePane(look)
			})
		})
		return
	case modeSource:
		w.declareSourcePane(look)
		return
	}

	layout := resolveLayout(w.m.settings.get(), 0, float64(previewPadding), 0, "")
	if bounds.Width < 2*splitMinPanePx+splitBarPx {
		layout.Vertical = true
	}
	span := bounds.Width - splitBarPx
	track := &w.splitH
	storedRatio := float32(layout.HorizontalRatio)
	if layout.Vertical {
		span = max(0, bounds.Height-splitBarPx)
		track = &w.splitV
		storedRatio = float32(layout.VerticalRatio)
	}
	// The drag limits must match the ratio restored on reopen, even on wide displays.
	paneMin := min(max(splitMinPanePx, span*splitMinRatio), span/2)
	// A forced equal split must leave the preferred ratio intact for a taller or wider window.
	canResize := span > 2*paneMin
	split := &track.state
	firstRatio := storedRatio
	if layout.PreviewFirst {
		firstRatio = 1 - storedRatio
	}
	// Save once on release, using the pane order active during the drag.
	if track.dragChanged() && canResize && split.Ratio > 0 && split.Ratio < 1 {
		sourceRatio := float64(split.Ratio)
		if track.previewFirst {
			sourceRatio = 1 - sourceRatio
		}
		sourceRatio = clampSplitRatio(sourceRatio, 0)
		vertical := layout.Vertical
		if err := w.m.settings.update(func(s *moduleSettings) {
			if vertical {
				s.SplitRatioV = sourceRatio
			} else {
				s.SplitRatioH = sourceRatio
			}
		}); err != nil {
			w.reportSettingsSaveError(err)
		} else {
			w.clearSettingsSaveError()
		}
	}
	if !track.initialized {
		split.Pos = 0
		split.Ratio = firstRatio
		track.initialized = true
		track.previewFirst = layout.PreviewFirst
	} else if track.previewFirst != layout.PreviewFirst {
		if split.Ratio > 0 && split.Ratio < 1 {
			split.Ratio = 1 - split.Ratio
		} else {
			split.Ratio = firstRatio
		}
		split.Pos = 0
		track.previewFirst = layout.PreviewFirst
	}

	renderSource := func() ui.Box {
		ui.Part("source")
		return ui.Column().Clip().Children(func() { w.declareSourcePane(look) })
	}
	renderPreview := func() ui.Box {
		ui.Part("preview")
		return ui.Column().Clip().Children(func() { w.declarePreviewCanvas(look) })
	}
	renderSplitter := func() {
		ui.Splitter(split).Mins(paneMin, paneMin).Disabled(!canResize).Label(tr(w.lang, "layout.resize"))
	}

	var first, second ui.Box
	if layout.Vertical {
		ui.Column().Fill().Clip().Children(func() {
			if layout.PreviewFirst {
				first = renderPreview()
			} else {
				first = renderSource()
			}
			renderSplitter()
			if layout.PreviewFirst {
				second = renderSource()
			} else {
				second = renderPreview()
			}
		})
		first.FillWidth().MinHeight(paneMin).Shrink(1)
		second.Fill().MinHeight(paneMin)
		return
	}
	ui.Row().Fill().Clip().Children(func() {
		if layout.PreviewFirst {
			first = renderPreview()
		} else {
			first = renderSource()
		}
		renderSplitter()
		if layout.PreviewFirst {
			second = renderSource()
		} else {
			second = renderPreview()
		}
	})
	first.FillHeight().MinWidth(paneMin).Shrink(1)
	second.Fill().MinWidth(paneMin)
}
