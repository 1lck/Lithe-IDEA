//go:build vivahead

package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func checkLayout(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openLayoutTab(t *testing.T, store *settingsStore, doc documentSnapshot) (*previewWindow, *headless.Session) {
	t.Helper()
	w := &previewWindow{m: &module{settings: store}, rootID: "workspace", wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()
	t.Cleanup(w.close)
	w.applySnapshot(&doc)
	s := openHeadlessWindow(t, w, 1448, 720)
	s.SetSystemAppearance(app.AppearanceLight)
	checkLayout(t, s.Frame())
	return w, s
}

func captureLayout(t *testing.T, s *headless.Session, name string) {
	t.Helper()
	if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
		checkLayout(t, os.MkdirAll(dir, 0o755))
		checkLayout(t, s.Advance(300*time.Millisecond))
		checkLayout(t, s.Screenshot(filepath.Join(dir, "issue-3327-"+name+".png")))
	}
}

func TestIssue3327EditablePreviewWidth(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, s := openLiveEditor(t, "# Guide\n\nA paragraph in the editable preview.")
		body := func() gfx.Rect {
			t.Helper()
			checkLayout(t, s.Frame())
			r, ok := h.w.sourceView.DocBlockBounds(2)
			if !ok {
				t.Fatal("missing rendered paragraph")
			}
			return r
		}
		checkLayout(t, s.Resize(1200, 640))
		wide := body()
		checkLayout(t, s.ClickLabel(tr(h.w.lang, "status.width")))
		checkLayout(t, s.Frame())
		checkLayout(t, s.ClickLabel(tr(h.w.lang, "width.narrow")))
		narrow := body()
		if narrow.X-wide.X != 160 || wide.Right()-narrow.Right() != 160 {
			t.Fatalf("expected a centered change from 960 to 640: wide=%+v narrow=%+v", wide, narrow)
		}
		checkLayout(t, s.Resize(420, 640))
		if small := body(); small.X < 0 || small.Right() > 420 || small.Width >= narrow.Width {
			t.Fatalf("paragraph did not fit narrow editor: %+v", small)
		}
	})
}

func previewHeadingY(t *testing.T, s *headless.Session, area gfx.Rect, title string) float32 {
	t.Helper()
	for _, text := range s.Snapshot().Texts {
		r := text.Bounds
		if text.Value == title && r.X >= area.X && r.X < area.Right() && r.Y >= area.Y && r.Y < area.Bottom() {
			return r.Y - area.Y
		}
	}
	t.Fatalf("missing heading %q in preview %+v", title, area)
	return 0
}

func TestIssue3327SplitWidthKeepsReadingPosition(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	checkLayout(t, err)
	store.data = moduleSettings{DefaultViewMode: "split", SplitPlacement: "bottom", ContentWidthPreset: "custom", CustomContentWidth: 888}
	paragraph := strings.Repeat("A paragraph that wraps as the reading column changes width. ", 6) + "\n\n"
	before := strings.Repeat(paragraph, 8)
	const section = "## Checkpoint\n\nBefore you publish the guide, review the changes in both panes.\n\n" +
		"- Follow the setup instructions from a clean checkout.\n- Compare the example output with the latest release.\n\n" +
		"### Further reading\n\nThe release notes describe the changes since the previous edition.\n\n"
	doc := documentSnapshot{DocumentID: "a", Path: "guide.md", Text: before + section + before}
	w, s := openLayoutTab(t, store, doc)
	if w.contentW != 888 || w.contentX != w.area.X+(w.area.Width-888)/2 {
		t.Fatalf("custom column x=%v width=%v in %+v", w.contentX, w.contentW, w.area)
	}
	y, ok := w.view.YAtSource(doc.Text, len(before))
	if !ok || y <= w.area.Height {
		t.Fatal("missing offscreen heading")
	}
	checkLayout(t, s.Scroll(gfx.ScrollEvent{X: w.area.X + 80, Y: w.area.Y + 80, DeltaY: y, Precise: true}))
	checkLayout(t, s.Frame())
	top := previewHeadingY(t, s, w.area, "Checkpoint")
	for _, tc := range []struct {
		preset string
		width  float32
	}{{"narrow", 640}, {"standard", 760}, {"wide", 960}, {"full", w.area.Width - 2*previewPadding}} {
		checkLayout(t, s.ClickLabel(tr(w.lang, "status.width")))
		checkLayout(t, s.Frame())
		checkLayout(t, s.ClickLabel(tr(w.lang, "width."+tc.preset)))
		checkLayout(t, s.Frame())
		if tc.preset == "narrow" {
			captureLayout(t, s, "narrow-en")
		}
		if w.contentW != tc.width || w.contentX != w.area.X+(w.area.Width-tc.width)/2 {
			t.Fatalf("%s column x=%v width=%v in %+v", tc.preset, w.contentX, w.contentW, w.area)
		}
		if got := previewHeadingY(t, s, w.area, "Checkpoint"); math.Abs(float64(got-top)) > 1 {
			t.Fatalf("%s moved the heading from %v to %v", tc.preset, top, got)
		}
	}
	checkLayout(t, store.update(func(p *moduleSettings) { p.SplitPlacement = "right" }))
	checkLayout(t, s.Frame())
	if got := previewHeadingY(t, s, w.area, "Checkpoint"); math.Abs(float64(got-top)) > 1 {
		t.Fatalf("changing split axis moved the heading from %v to %v", top, got)
	}
}

func TestIssue3327WidthAfterImageEmbedsKeepsHeading(t *testing.T) {
	w := newTestHost(t).w
	w.rootID = "workspace"
	w.m.settings.data = moduleSettings{DefaultViewMode: "split", SplitPlacement: "bottom", ContentWidthPreset: "wide"}
	paths := []string{"图片.png", "地图/起点.png", "地图/终点.png"}
	before := ""
	for _, path := range paths {
		before += "![[" + path + "]]\n\n"
	}
	before += strings.Repeat("Go.\n\n", 96)
	src := before + "## Summit\n\n" + strings.Repeat("End.\n\n", 16)
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Text: src})
	// Wide images above the heading shrink when the column narrows.
	bitmap := gfx.Bitmap{ID: 1, Width: 960, Height: 96, Stride: 960 * 4, Pix: make([]byte, 960*96*4)}
	for _, path := range paths {
		w.cacheImageBitmap(path, bitmap)
	}
	s := openHeadlessWindow(t, w, 1448, 720)
	checkLayout(t, s.Frame())
	y, ok := w.view.YAtSource(src, len(before))
	if !ok || y <= w.area.Height {
		t.Fatal("missing offscreen heading after image embeds")
	}
	scrollSyncPane(t, s, w.area, y)
	top := previewHeadingY(t, s, w.area, "Summit")
	checkLayout(t, s.ClickLabel(tr(w.lang, "status.width")))
	checkLayout(t, s.Frame())
	checkLayout(t, s.ClickLabel(tr(w.lang, "width.narrow")))
	checkLayout(t, s.Frame())
	if w.contentW != widthNarrowPx || w.scroll >= y {
		t.Fatalf("images did not shrink above heading: width=%v scroll=%v, was %v", w.contentW, w.scroll, y)
	}
	if got := previewHeadingY(t, s, w.area, "Summit"); math.Abs(float64(got-top)) > 1 {
		t.Fatalf("narrowing after image embeds moved the heading from %v to %v", top, got)
	}
}

func TestIssue3327PinnedOutlineLeavesRoomForBothPanes(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	checkLayout(t, err)
	checkLayout(t, store.update(func(p *moduleSettings) {
		p.DefaultViewMode, p.SplitRatioH, p.SplitRatioV = "split", 0.6, 0.2
	}))
	doc := documentSnapshot{DocumentID: "a", Path: "guide.md", Text: "# 阅读指南\n\n对照源码与预览。\n\n## 窗口布局\n\n缩小窗口后仍可阅读。"}
	w, s := openLayoutTab(t, store, doc)
	w.lang = i18n.Chinese
	s.SetSystemAppearance(app.AppearanceDark)
	checkLayout(t, s.Frame())
	checkLayout(t, s.ClickLabel(tr(w.lang, "preview.tools")))
	checkLayout(t, s.Frame())
	checkLayout(t, s.ClickLabel(tr(w.lang, "preview.contents")))
	checkLayout(t, s.Frame())
	checkLayout(t, s.ClickLabel(tr(w.lang, "outline.pin")))
	checkLayout(t, s.Frame())
	wide := w.sourceArea.Width
	checkLayout(t, s.Resize(568, 400))
	checkLayout(t, s.Frame())
	captureLayout(t, s, "outline-zh")
	if w.area.Y < w.sourceArea.Bottom() || w.area.Height < splitMinPanePx || w.sourceArea.Height < splitMinPanePx ||
		w.area.Width != 568-outlinePanelWidth-1 || w.contentW != w.area.Width-2*previewPadding {
		t.Fatalf("narrow group with outline: source=%+v preview=%+v content=%v", w.sourceArea, w.area, w.contentW)
	}
	dragWithoutResize := func(dy float32, disabled bool) {
		t.Helper()
		bar, err := s.LocateNode(tr(w.lang, "layout.resize"))
		checkLayout(t, err)
		if bar.Offscreen || bar.Disabled != disabled {
			t.Fatalf("expected visible splitter with disabled=%v, got %+v", disabled, bar)
		}
		before, err := os.Stat(store.path)
		checkLayout(t, err)
		source, preview := w.sourceArea, w.area
		x, y := bar.Bounds.X+bar.Bounds.Width/2, bar.Bounds.Y+bar.Bounds.Height/2
		checkLayout(t, s.Press(x, y))
		checkLayout(t, s.Move(x, y+dy))
		checkLayout(t, s.Frame())
		checkLayout(t, s.Release(x, y+dy))
		checkLayout(t, s.Frame())
		after, err := os.Stat(store.path)
		checkLayout(t, err)
		if math.Abs(float64(w.sourceArea.Height-source.Height)) >= 0.01 ||
			math.Abs(float64(w.area.Y-preview.Y)) >= 0.01 || math.Abs(float64(w.area.Height-preview.Height)) >= 0.01 ||
			w.sourceArea.Width != source.Width || w.area.Width != preview.Width || !os.SameFile(before, after) {
			t.Fatalf("drag by %v changed panes or rewrote settings: source=%+v preview=%+v", dy, w.sourceArea, w.area)
		}
	}
	// The splitter can still move down, but the source is already at its minimum.
	dragWithoutResize(-40, false)
	// The minimum of 180 px divided by the available 630 px does not
	// round-trip exactly through Viva's float32 split ratio.
	checkLayout(t, s.Resize(568, 663))
	checkLayout(t, s.Frame())
	dragWithoutResize(-40, false)
	checkLayout(t, s.Resize(568, 360))
	checkLayout(t, s.Frame())
	if w.sourceArea.Height >= splitMinPanePx || math.Abs(float64(w.sourceArea.Height-w.area.Height)) > 1 {
		t.Fatalf("expected a forced equal split: source=%+v preview=%+v", w.sourceArea, w.area)
	}
	dragWithoutResize(40, true)
	checkLayout(t, s.Resize(568, 1000))
	checkLayout(t, s.Frame())
	if got := w.sourceArea.Height / (w.sourceArea.Height + w.area.Height); math.Abs(float64(got)-0.2) > 0.005 {
		t.Fatalf("growing the window restored a source share of %v, want 0.2", got)
	}
	checkLayout(t, s.Resize(1448, 720))
	checkLayout(t, s.Frame())
	if w.area.X < w.sourceArea.Right() || w.sourceArea.Width != wide {
		t.Fatalf("widening lost the horizontal split: source=%+v preview=%+v, want source width %v", w.sourceArea, w.area, wide)
	}
}

func TestIssue3327ErrorBannerReducesSplitHeight(t *testing.T) {
	store := &settingsStore{data: moduleSettings{DefaultViewMode: "split", SplitRatioV: 0.4}}
	doc := documentSnapshot{DocumentID: "a", Path: "guide.md", Text: "# Guide\n\n## Layout\n\nBody"}
	w, s := openLayoutTab(t, store, doc)
	checkLayout(t, s.ClickLabel(tr(w.lang, "preview.tools")))
	checkLayout(t, s.Frame())
	checkLayout(t, s.ClickLabel(tr(w.lang, "preview.contents")))
	checkLayout(t, s.Frame())
	checkLayout(t, s.ClickLabel(tr(w.lang, "outline.pin")))
	checkLayout(t, s.Resize(568, 400))
	checkLayout(t, s.Frame())
	bottom := w.area.Bottom()
	w.saveError = formatSettingsSaveError(w.lang, os.ErrPermission)
	checkLayout(t, s.Frame())
	captureLayout(t, s, "outline-error-en")
	bar, err := s.LocateNode(tr(w.lang, "layout.resize"))
	checkLayout(t, err)
	if bar.Offscreen || !bar.Disabled || w.sourceArea.Y <= 0 || w.sourceArea.Height >= splitMinPanePx ||
		math.Abs(float64(w.sourceArea.Height-w.area.Height)) > 1 || w.area.Bottom() != bottom {
		t.Fatalf("expected equal panes between banner and status strip at %v: source=%+v preview=%+v disabled=%v", bottom, w.sourceArea, w.area, bar.Disabled)
	}
	checkLayout(t, s.ClickLabel(tr(w.lang, "preview.dismiss")))
	checkLayout(t, s.Frame())
	bar, err = s.Locate(tr(w.lang, "layout.resize"))
	checkLayout(t, err)
	if bar.Disabled || w.sourceArea.Height != splitMinPanePx {
		t.Fatalf("dismissing the banner did not restore the resizable split: source=%+v disabled=%v", w.sourceArea, bar.Disabled)
	}
}

func TestIssue3327SplitDragSavesOnlyOnChange(t *testing.T) {
	for _, placement := range []string{"right", "left", "top", "bottom"} {
		t.Run(placement, func(t *testing.T) {
			dir := t.TempDir()
			store, err := loadSettingsStore(dir)
			checkLayout(t, err)
			store.data = moduleSettings{DefaultViewMode: "split", SplitPlacement: placement}
			doc := documentSnapshot{DocumentID: "a", Path: "guide.md", Text: "# Guide\n\nRead and edit side by side."}
			w, s := openLayoutTab(t, store, doc)
			bar, err := s.Locate(tr(w.lang, "layout.resize"))
			checkLayout(t, err)
			x, y := bar.Bounds.X+bar.Bounds.Width/2, bar.Bounds.Y+bar.Bounds.Height/2
			vertical := placement == "top" || placement == "bottom"
			first := placement == "top" || placement == "left"
			span := w.sourceArea.Width + w.area.Width
			// Drag beyond the horizontal limit on a wide display. The visible
			// split and the share restored on the next open must agree.
			dx, dy := span*0.45, float32(0)
			want := 0.85
			if vertical {
				span = w.sourceArea.Height + w.area.Height
				dx, dy = 0, span/10
				want = 0.6
			}
			if first {
				want = 1 - want
			}
			assertUnsaved := func() {
				t.Helper()
				if _, err := os.Stat(store.path); !os.IsNotExist(err) {
					t.Fatalf("unexpected settings write before a completed drag: %v", err)
				}
			}
			checkLayout(t, s.Click(x, y))
			checkLayout(t, s.Frame())
			assertUnsaved()
			checkLayout(t, s.Press(x, y))
			for _, step := range []float32{0.5, 1} {
				checkLayout(t, s.Move(x+step*dx, y+step*dy))
				checkLayout(t, s.Frame())
				assertUnsaved()
			}
			checkLayout(t, s.Release(x+dx, y+dy))
			checkLayout(t, s.Frame())
			// Settings are replaced atomically. A redraw must leave that file intact.
			written, err := os.Stat(store.path)
			checkLayout(t, err)
			checkLayout(t, s.Frame())
			after, err := os.Stat(store.path)
			checkLayout(t, err)
			if !os.SameFile(written, after) {
				t.Fatal("redraw rewrote the split settings")
			}
			saved, err := loadSettingsStore(dir)
			checkLayout(t, err)
			ratio, other := saved.data.SplitRatioH, saved.data.SplitRatioV
			if vertical {
				ratio, other = other, ratio
			}
			if math.Abs(ratio-want) > 0.005 || other != 0 {
				t.Fatalf("saved source share %v, want %v, other axis %v", ratio, want, other)
			}
			doc.DocumentID = "reopened"
			reopened, _ := openLayoutTab(t, saved, doc)
			for _, tab := range []*previewWindow{w, reopened} {
				source, preview := tab.sourceArea, tab.area
				length, previewFirst := source.Width, preview.Right() <= source.X
				if vertical {
					length, previewFirst = source.Height, preview.Bottom() <= source.Y
				}
				if previewFirst != first || math.Abs(float64(length/span)-want) > 0.005 {
					t.Fatalf("%s: source=%+v preview=%+v, want source share %v", tab.docID, source, preview, want)
				}
			}
		})
	}
}

func TestIssue3327ReopenUsesRememberedModeBeforeDefault(t *testing.T) {
	dir := t.TempDir()
	open := func(id, path string, want, choose viewMode) {
		t.Helper()
		store, err := loadSettingsStore(dir)
		checkLayout(t, err)
		w, s := openLayoutTab(t, store, documentSnapshot{DocumentID: id, Path: path, Text: "# Guide\n\nBody"})
		_, split := s.Hit(tr(w.lang, "layout.resize"))
		_, width := s.Hit(tr(w.lang, "status.width"))
		if w.mode != want || split != (want == modeSplit) || width != (want != modeSource) {
			t.Fatalf("%s opened in %s (split=%v width picker=%v), want %s", path, w.mode, split, width, want)
		}
		if choose != "" {
			openMarkdownTools(t, s, w)
			checkLayout(t, s.ClickLabel(tr(w.lang, "mode."+string(choose))))
			checkLayout(t, s.Frame())
		}
	}
	store, err := loadSettingsStore(dir)
	checkLayout(t, err)
	checkLayout(t, store.update(func(p *moduleSettings) { p.RememberFileMode = true }))
	open("1", "docs/guide.md", modePreview, modeSource)
	open("2", "notes/guide.md", modePreview, modeSplit)
	open("3", "docs/guide.md", modeSource, "")
	open("4", "notes/guide.md", modeSplit, "")
	store, err = loadSettingsStore(dir)
	checkLayout(t, err)
	checkLayout(t, store.update(func(p *moduleSettings) {
		p.DefaultViewMode = "source"
		p.RememberFileMode = false
	}))
	open("5", "notes/guide.md", modeSource, "")
}
