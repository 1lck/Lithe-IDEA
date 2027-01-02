//go:build vivahead

package main

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func openMarkdownTools(t *testing.T, s *headless.Session, w *previewWindow) {
	t.Helper()
	if _, err := s.Locate(tr(w.lang, "settings.open")); err == nil {
		return
	}
	if err := s.ClickLabel(tr(w.lang, "preview.tools")); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
}

func TestFloatingMarkdownTools(t *testing.T) {
	h, s := openLiveEditor(t, "# Test\n\ntext")
	w := h.w
	if w.sourceArea.Y > 12 || s.HasText("notes.md") {
		t.Fatalf("header still occupies space: %v", w.sourceArea)
	}
	trigger, err := s.Locate(tr(w.lang, "preview.tools"))
	if err != nil {
		t.Fatal(err)
	}
	if trigger.Bounds.Width > 34 || trigger.Bounds.X < 900 {
		t.Fatal(trigger.Bounds)
	}
	// Hovering the tools trigger does not auto-expand; clicking toggles the bar.
	if err := s.Move(trigger.Bounds.X+10, trigger.Bounds.Y+10); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Locate(tr(w.lang, "mode.split")); err == nil {
		t.Fatal("hovering tools button should not auto-expand toolbar")
	}
	if err := s.ClickLabel(tr(w.lang, "preview.tools")); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Locate(tr(w.lang, "mode.split")); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
		if err := s.Screenshot(filepath.Join(dir, "tools-open.png")); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ClickLabel(tr(w.lang, "preview.tools")); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Locate(tr(w.lang, "mode.split")); err == nil {
		t.Fatal("toolbar did not collapse on second click")
	}
}

func TestMarkdownEditorInANarrowGroup(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.Chinese}
	w.initHandlers()
	w.region = func() gfx.Rect { return gfx.Rect{X: 340, Y: 90, Width: 240, Height: 520} }
	store.data.DefaultViewMode = string(modeSplit)
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "笔记/我的 记录.md", Version: 1, Text: "# Markdown"})
	cfg := w.config()
	cfg.Width, cfg.Height = 1200, 800
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.sourceView == nil || w.sourceView.ReadOnly() {
		t.Error("source must be editable")
	}
	region := w.region()
	openMarkdownTools(t, session, w)
	if w.area.X < region.X || w.area.Right() > region.Right() || w.area.Width < 180 || w.area.Bottom() > region.Bottom() {
		t.Errorf("preview clipped in narrow group: %+v", w.area)
	}
	for _, label := range []string{"mode.source", "mode.preview", "mode.split", "settings.open"} {
		control, err := session.Locate(tr(w.lang, label))
		if err != nil || control.Bounds.X < region.X || control.Bounds.Right() > region.Right() || control.Bounds.Y < region.Y {
			t.Errorf("%s outside toolbar: %v", label, err)
		}
	}
}

func TestTypingInTheFileTabUpdatesTheHostAndPreview(t *testing.T) {
	h := newTestHost(t)
	w := h.w
	w.m.settings.data.DefaultViewMode = string(modeSplit)
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "docs/笔记 1.md", Version: 7, Text: "# 🙂"})
	cfg := w.config()
	cfg.Width, cfg.Height = 900, 500
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if !w.sourceView.SetSelection(len(w.rawSource), len(w.rawSource)) {
		t.Fatal("cannot place caret")
	}
	for _, word := range []string{"甲", "乙"} {
		if err := session.Type(word); err != nil {
			t.Fatal(err)
		}
	}
	if w.rawSource != "# 🙂甲乙" || len(w.headings) != 1 || w.headings[0].text != "🙂甲乙" {
		t.Fatalf("typing missed preview %q", w.rawSource)
	}
	for i, word := range []string{"甲", "乙"} {
		id, params := h.request("editor/applyEdits")
		edit := params["edits"].([]any)[0].(object)
		pos := edit["range"].(object)["start"].(object)
		if params["expectedVersion"] != float64(7+i) || edit["text"] != word || pos["column"] != float64(5+i) || pos["line"] != float64(1) {
			t.Fatal(params)
		}
		h.reply(id, object{"documentID": "doc", "version": 8 + i, "applied": true})
		h.dispatch()
	}
	w.finishRefresh(&documentSnapshot{DocumentID: "doc", Version: 7, Path: w.path, Text: "# old"}, nil)
	if w.version != 9 || w.rawSource != "# 🙂甲乙" {
		t.Fatal("stale read replaced user input")
	}
	openMarkdownTools(t, session, w)
	if err := session.ClickLabel(tr(w.lang, "settings.open")); err != nil {
		t.Fatal(err)
	}
	id, params := h.request("window/openSettings")
	if params["target"] != "plugin" {
		t.Fatal(params)
	}
	h.reply(id, object{"opened": true})
}

func TestAMissedVersionPreservesTheLocalDraft(t *testing.T) {
	h := newTestHost(t)
	w := h.w
	w.m.settings.data.DefaultViewMode = string(modeSplit)
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "notes.md", Version: 8, Text: ""})
	cfg := w.config()
	cfg.Width, cfg.Height = 900, 500
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.Type("draft"); err != nil {
		t.Fatal(err)
	}
	id, _ := h.request("editor/applyEdits")
	w.refreshAsync()
	h.send(object{"id": id, "error": object{"code": -32017, "message": "version conflict"}})
	h.dispatch()
	w.finishRefresh(&documentSnapshot{DocumentID: "doc", Path: w.path, Version: 9, Text: "host"}, nil)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.rawSource != "draft" || !w.sourceView.ReadOnly() || !session.HasText(tr(w.lang, "edit.failed")) {
		t.Fatalf("lost draft or missing notice: %q %v", w.rawSource, session.Texts())
	}
}

// One input event, the split editor's frame and the host acknowledgement.
// Replace the same character to keep the document size constant across runs.
func BenchmarkMarkdownSplitTyping(b *testing.B) {
	h := newTestHost(b)
	w := h.w
	w.m.settings.data.DefaultViewMode = string(modeSplit)
	body := "# Guide\n\n" + strings.Repeat("## Heading\n\nSome **text** and a link [here](guide.md).\n\n", 250)
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: body})
	cfg := w.config()
	cfg.Width, cfg.Height = 1000, 640
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		b.Fatal(err)
	}
	next := "g"
	b.ReportAllocs()
	for b.Loop() {
		w.sourceView.SetSelection(2, 3)
		if err := session.Type(next); err != nil {
			b.Fatal(err)
		}
		if err := session.Frame(); err != nil {
			b.Fatal(err)
		}
		id, _ := h.request("editor/applyEdits")
		h.reply(id, object{"documentID": "doc", "version": w.version + 1, "applied": true})
		h.dispatch()
		if w.headings[0].text != next+"uide" {
			b.Fatal("split preview missed the edit")
		}
		if next == "g" {
			next = "G"
		} else {
			next = "g"
		}
	}
}

func TestSplitSwapPreservesSourceRatioHorizontalAndVertical(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	store, err := loadSettingsStore(t.TempDir())
	check(err)
	check(store.update(func(s *moduleSettings) {
		s.DefaultViewMode = string(modeSplit)
		s.SplitPlacement = "right"
		s.SplitRatioH = 0.5
		s.SplitRatioV = 0.5
	}))

	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-1",
		Path:       "notes/split.md",
		Version:    1,
		Text:       "# Split Ratio\n\nBody paragraph.\n",
	})

	cfg := w.config()
	cfg.Width, cfg.Height = 1000, 640
	session, err := headless.Open(cfg, nil, headless.Options{})
	check(err)
	defer session.Close()
	check(session.Frame())
	check(session.Frame())

	// Drag horizontal splitter from ~50% to ~70% so source occupies 70% (preview on right).
	bar, err := session.Locate(tr(w.lang, "layout.resize"))
	check(err)
	cx := bar.Bounds.X + bar.Bounds.Width/2
	cy := bar.Bounds.Y + bar.Bounds.Height/2
	span := float64(w.splitH.state.Span)
	targetX := float32(0.70 * span)
	check(session.Press(cx, cy))
	check(session.Move(targetX, cy))
	check(session.Release(targetX, cy))
	check(session.Frame())

	wantRatio := store.get().SplitRatioH
	if math.Abs(wantRatio-0.70) > 0.03 {
		t.Fatalf("SplitRatioH after drag = %.4f, want ~0.70", wantRatio)
	}

	// Swap preview from right to left in the SAME window: source must still occupy ~70%.
	check(store.update(func(s *moduleSettings) { s.SplitPlacement = "left" }))
	w.wakes.Invalidate()
	check(session.Frame())
	check(session.Frame())

	if gotSourceShare := 1 - float64(w.splitH.state.Ratio); math.Abs(gotSourceShare-wantRatio) > 0.03 {
		t.Fatalf("after right->left swap: split.Ratio=%.4f (source share=%.4f), want source share ~%.4f",
			w.splitH.state.Ratio, gotSourceShare, wantRatio)
	}
	if w.area.Width <= 0 || math.Abs(float64(w.area.Width)/span-(1-wantRatio)) > 0.04 {
		t.Fatalf("after right->left swap: preview width=%.1f of %.1f, want ~%.1f (30%%)",
			w.area.Width, span, (1-wantRatio)*span)
	}

	// Swap back from left to right: source remains ~70%.
	check(store.update(func(s *moduleSettings) { s.SplitPlacement = "right" }))
	w.wakes.Invalidate()
	check(session.Frame())
	check(session.Frame())
	if gotSourceShare := float64(w.splitH.state.Ratio); math.Abs(gotSourceShare-wantRatio) > 0.03 {
		t.Fatalf("after left->right swap: split.Ratio=%.4f, want ~%.4f", gotSourceShare, wantRatio)
	}

	// Switch to vertical split (preview on bottom), drag source to ~70%, then swap bottom -> top.
	check(store.update(func(s *moduleSettings) { s.SplitPlacement = "bottom" }))
	w.wakes.Invalidate()
	check(session.Frame())
	check(session.Frame())

	vbar, err := session.Locate(tr(w.lang, "layout.resize"))
	check(err)
	vx := vbar.Bounds.X + vbar.Bounds.Width/2
	vy := vbar.Bounds.Y + vbar.Bounds.Height/2
	vSpan := float64(w.splitV.state.Span)
	topY := vbar.Bounds.Y - w.splitV.state.Pos
	targetY := topY + float32(0.70*vSpan)
	check(session.Press(vx, vy))
	check(session.Move(vx, targetY))
	check(session.Release(vx, targetY))
	check(session.Frame())

	wantV := store.get().SplitRatioV
	if math.Abs(wantV-0.70) > 0.04 {
		t.Fatalf("SplitRatioV after drag = %.4f, want ~0.70", wantV)
	}

	check(store.update(func(s *moduleSettings) { s.SplitPlacement = "top" }))
	w.wakes.Invalidate()
	check(session.Frame())
	check(session.Frame())

	if gotSourceShare := 1 - float64(w.splitV.state.Ratio); math.Abs(gotSourceShare-wantV) > 0.04 {
		t.Fatalf("after bottom->top swap: splitV.Ratio=%.4f (source share=%.4f), want source share ~%.4f",
			w.splitV.state.Ratio, gotSourceShare, wantV)
	}
	if w.area.Height <= 0 || math.Abs(float64(w.area.Height)/vSpan-(1-wantV)) > 0.05 {
		t.Fatalf("after bottom->top swap: preview height=%.1f of %.1f, want ~%.1f (30%%)",
			w.area.Height, vSpan, (1-wantV)*vSpan)
	}
}

func TestReopenSamePathAndVersionUpdatesBothSourceAndPreview(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()

	store.data.DefaultViewMode = string(modeSplit)
	firstText := "# First Heading\n\nAlpha body\n"
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-1",
		Path:       "notes/reopened.md",
		Version:    1,
		Text:       firstText,
	})

	cfg := w.config()
	cfg.Width, cfg.Height = 960, 520
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.sourceView == nil || w.sourceView.TextSnapshot().String() != firstText {
		t.Fatalf("initial source pane = %q, want %q", w.sourceView.TextSnapshot().String(), firstText)
	}

	// Reopen at the same path and same version (1), with a new DocumentID and new text.
	secondText := "# Second Heading\n\nBeta body\n"
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-2",
		Path:       "notes/reopened.md",
		Version:    1,
		Text:       secondText,
	})
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}

	if w.source != secondText || len(w.headings) != 1 || w.headings[0].text != "Second Heading" {
		t.Fatalf("preview did not update: source=%q headings=%+v", w.source, w.headings)
	}
	if got := w.sourceView.TextSnapshot().String(); got != secondText {
		t.Fatalf("source pane stayed stale after same-path same-version reopen: got %q, want %q", got, secondText)
	}
}

func TestModeMemoryAndSplitRatioSurfaceSaveFailure(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	check(os.WriteFile(blocker, []byte("x"), 0o600))

	store := &settingsStore{
		path: filepath.Join(blocker, "settings.json"),
		data: moduleSettings{
			DefaultViewMode:  string(modeSplit),
			RememberFileMode: true,
			SplitPlacement:   "right",
			SplitRatioH:      0.5,
		},
	}
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()
	w.rootID = "root-one"
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-1",
		Path:       "notes/save-fail.md",
		Version:    1,
		Text:       "# Save Failure\n\nBody\n",
	})

	cfg := w.config()
	cfg.Width, cfg.Height = 960, 520
	session, err := headless.Open(cfg, nil, headless.Options{})
	check(err)
	defer session.Close()
	check(session.Frame())

	// Failing mode-memory save surfaces banner without mutating persisted FileModes.
	openMarkdownTools(t, session, w)
	check(session.ClickLabel(tr(w.lang, "mode.preview")))
	check(session.Frame())
	if w.saveError == "" {
		t.Fatal("expected saveError banner when persisting remembered view mode fails")
	}
	if !slices.Contains(session.Texts(), w.saveError) {
		t.Fatalf("expected saveError %q in rendered texts %v", w.saveError, session.Texts())
	}
	if len(store.get().FileModes) != 0 {
		t.Fatalf("failed mode-memory save mutated FileModes: %+v", store.get().FileModes)
	}

	// Switch back to split on a writable path: banner clears and mode persists.
	writablePath := filepath.Join(t.TempDir(), "settings.json")
	store.mu.Lock()
	store.path = writablePath
	store.mu.Unlock()
	openMarkdownTools(t, session, w)
	check(session.ClickLabel(tr(w.lang, "mode.split")))
	check(session.Frame())
	if w.saveError != "" {
		t.Fatalf("successful mode save did not clear saveError: %q", w.saveError)
	}
	if len(store.get().FileModes) != 1 || store.get().FileModes[0].Mode != string(modeSplit) {
		t.Fatalf("expected persisted split mode, got %+v", store.get().FileModes)
	}

	// Failing split-ratio save surfaces banner without mutating persisted SplitRatioH.
	store.mu.Lock()
	store.path = filepath.Join(blocker, "settings.json")
	store.mu.Unlock()
	bar, err := session.Locate(tr(w.lang, "layout.resize"))
	check(err)
	cx := bar.Bounds.X + bar.Bounds.Width/2
	cy := bar.Bounds.Y + bar.Bounds.Height/2
	check(session.Press(cx, cy))
	check(session.Move(cx+120, cy))
	check(session.Release(cx+120, cy))
	check(session.Frame())
	if w.saveError == "" {
		t.Fatal("expected saveError banner when persisting split ratio fails")
	}
	if !slices.Contains(session.Texts(), w.saveError) {
		t.Fatalf("expected split saveError %q in rendered texts %v", w.saveError, session.Texts())
	}
	if store.get().SplitRatioH != 0.5 {
		t.Fatalf("failed split ratio save mutated SplitRatioH to %v", store.get().SplitRatioH)
	}
}
