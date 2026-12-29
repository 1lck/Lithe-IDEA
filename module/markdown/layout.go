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
	splitMinRatio              = 0.15
	splitMaxRatio              = 0.85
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
	state        ui.SplitterState
	dragging     bool
	initialized  bool
	previewFirst bool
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
	case "preview":
		return modePreview
	default:
		return modeSplit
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
	w.mode = next
	w.focusSource = next != modePreview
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
	if w.sourceView != nil {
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
	w.sourceView = v
	w.sourceInput = ui.Handlers{
		Role: gfx.RoleTerminal,
		Text: v.TextInput,
		Key: func(e gfx.KeyEvent) gfx.EventResult {
			result, _ := v.Key(e)
			return result
		},
		Pointer: func(e gfx.PointerEvent) gfx.EventResult {
			result, _ := v.Pointer(e)
			return result
		},
		Scroll: func(e gfx.ScrollEvent) gfx.EventResult {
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
	if w.sourceView == nil || w.mode == modePreview || w.code.fullscreen.open {
		return gfx.EventResult{}
	}
	result, _ := w.sourceView.Shortcut(event)
	return result
}

func (w *previewWindow) declareModeSwitch(look windowLook) {
	modes := [...]struct {
		mode  viewMode
		icon  gfx.Icon
		label string
	}{
		{modeSource, icons.Pencil, tr(w.lang, "mode.source")},
		{modeSplit, icons.Columns2, tr(w.lang, "mode.split")},
		{modePreview, icons.FileText, tr(w.lang, "mode.preview")},
	}
	for _, entry := range modes {
		if w.codeButton("mode-"+string(entry.mode), entry.label, entry.icon, w.mode == entry.mode, false, look).Clicked() {
			w.switchViewMode(entry.mode)
		}
	}
}

func (w *previewWindow) declareSourcePane(look windowLook) {
	v := w.ensureSourceEditor()
	ui.Column().Fill().Background(look.Colors.Editor).Clip().Children(func() {
		ui.Part("markdown-source")
		hit := ui.ID()
		ui.Part("markdown-source")
		box := ui.Control(w.sourceLabel(), &w.sourceInput).Fill().Draw(func(dc *ui.DrawContext) {
			v.BindWithoutMinimap(hit, w.sourceInput.Parts())
			v.SetFont(editorview.Font{Face: w.around.mono})
			v.Paint(dc.Canvas, dc.Rect, look.editorLook())
		})
		if w.focusSource {
			box.RequestFocus()
			w.focusSource = false
		}
	})
}

func (w *previewWindow) declareBody(look windowLook, bounds gfx.Rect) {
	switch w.mode {
	case modeSource:
		w.declareSourcePane(look)
		return
	case modePreview:
		w.declarePreviewCanvas(look)
		return
	}

	layout := resolveLayout(w.m.settings.get(), 0, float64(previewPadding), 0, "")
	if bounds.Width < 2*splitMinPanePx+8 {
		layout.Vertical = true
	}
	paneMin := splitMinPanePx
	if layout.Vertical {
		paneMin = min(paneMin, max(0, (bounds.Height-34-1-8)/2))
	}
	track := &w.splitH
	storedRatio := float32(layout.HorizontalRatio)
	if layout.Vertical {
		track = &w.splitV
		storedRatio = float32(layout.VerticalRatio)
	}
	split := &track.state
	firstRatio := storedRatio
	if layout.PreviewFirst {
		firstRatio = 1 - storedRatio
	}
	// Persist ratio only once after drag finishes — never per frame while dragging.
	// Use track.previewFirst (the pane order active during the drag) before applying any
	// placement flip below so an orientation change cannot invert the saved source share.
	if track.dragging && !split.Dragging() && split.Ratio > 0 && split.Ratio < 1 {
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
	track.dragging = split.Dragging()

	renderSource := func() ui.Box {
		ui.Part("source")
		return ui.Column().Clip().Children(func() { w.declareSourcePane(look) })
	}
	renderPreview := func() ui.Box {
		ui.Part("preview")
		return ui.Column().Clip().Children(func() { w.declarePreviewCanvas(look) })
	}

	var first, second ui.Box
	if layout.Vertical {
		ui.Column().Fill().Clip().Children(func() {
			if layout.PreviewFirst {
				first = renderPreview()
			} else {
				first = renderSource()
			}
			ui.Splitter(split).Mins(paneMin, paneMin).Label(tr(w.lang, "layout.resize"))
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
		ui.Splitter(split).Mins(paneMin, paneMin).Label(tr(w.lang, "layout.resize"))
		if layout.PreviewFirst {
			second = renderSource()
		} else {
			second = renderPreview()
		}
	})
	first.FillHeight().MinWidth(splitMinPanePx).Shrink(1)
	second.Fill().MinWidth(splitMinPanePx)
}
