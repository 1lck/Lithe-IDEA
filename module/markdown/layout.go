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
	if path == "" {
		return ""
	}
	return "ws-" + base64.RawURLEncoding.EncodeToString([]byte(workspace)) + "/" + base64.RawURLEncoding.EncodeToString([]byte(filepath.ToSlash(filepath.Clean(path))))
}

func (w *previewWindow) applyOpenViewMode() {
	layout := resolveLayout(w.m.settings.get(), 0, float64(previewPadding), 0, modeMemoryKey(w.ref.ID(), w.path))
	w.mode = layout.EffectiveMode
}

func (w *previewWindow) switchViewMode(next viewMode) {
	if w.mode == next {
		return
	}
	w.mode = next
	if w.m.settings.get().RememberFileMode && w.path != "" {
		path := modeMemoryKey(w.ref.ID(), w.path)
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

func (w *previewWindow) ensureSourceEditor() *editorview.View {
	if w.sourceView == nil ||
		w.sourceViewSeq != w.docSeq ||
		w.sourceViewDocID != w.docID ||
		w.sourceViewVersion != w.version ||
		w.sourceViewPath != w.path ||
		w.sourceViewText != w.rawSource {
		content := editorview.PrepareText(rope.FromString(w.rawSource))
		v := editorview.New(editorview.Config{
			Label:   filepath.Base(w.path),
			Content: content,
			Notify:  w.wakes.Invalidate,
		})
		v.SetReadOnly(true)
		if w.sourceView != nil && w.sourceViewDocID == w.docID && w.sourceViewPath == w.path {
			v.SetScrollOffset(w.sourceView.ScrollOffset())
		}
		w.sourceView = v
		w.sourceViewSeq = w.docSeq
		w.sourceViewDocID = w.docID
		w.sourceViewVersion = w.version
		w.sourceViewPath = w.path
		w.sourceViewText = w.rawSource
	}
	return w.sourceView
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
		ui.Control(tr(w.lang, "mode.source"), &ui.Handlers{
			Scroll: func(e gfx.ScrollEvent) gfx.EventResult {
				x, y := v.ScrollOffset()
				dx, dy := e.DeltaX, e.DeltaY
				if !e.Precise {
					dx *= 3
					dy *= 3
				}
				v.SetScrollOffset(max(x+dx, 0), max(y+dy, 0))
				if _, nextY := v.ScrollOffset(); dy != 0 && nextY != y {
					w.followSourceScroll()
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			},
		}).Fill().Draw(func(dc *ui.DrawContext) {
			v.Paint(dc.Canvas, dc.Rect, look.editorLook())
		})
	})
}

func (w *previewWindow) declareBody(look windowLook) {
	switch w.mode {
	case modeSource:
		w.declareSourcePane(look)
		return
	case modePreview:
		w.declarePreviewCanvas(look)
		return
	}

	layout := resolveLayout(w.m.settings.get(), 0, float64(previewPadding), 0, "")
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
			ui.Splitter(split).Mins(splitMinPanePx, splitMinPanePx).Label(tr(w.lang, "layout.resize"))
			if layout.PreviewFirst {
				second = renderSource()
			} else {
				second = renderPreview()
			}
		})
		first.FillWidth().MinHeight(splitMinPanePx).Shrink(1)
		second.Fill().MinHeight(splitMinPanePx)
		return
	}
	ui.Row().Fill().Clip().Children(func() {
		if layout.PreviewFirst {
			first = renderPreview()
		} else {
			first = renderSource()
		}
		ui.Splitter(split).Mins(splitMinPanePx, splitMinPanePx).Label(tr(w.lang, "layout.resize"))
		if layout.PreviewFirst {
			second = renderSource()
		} else {
			second = renderPreview()
		}
	})
	first.FillHeight().MinWidth(splitMinPanePx).Shrink(1)
	second.Fill().MinWidth(splitMinPanePx)
}
