//go:build vivahead

package main

import (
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

func TestReverseScrollAndWrappedSourceLines(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	store, err := loadSettingsStore(t.TempDir())
	check(err)
	store.data.ShowSourceLineNumbers = true
	store.data.DefaultViewMode = string(modeSplit)
	store.data.CodeLineNumbersByDefault = true
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()
	text := "---\ntitle: Test\n---\n\n# Heading\n\n" + strings.Repeat("wrap ", 60) + "\n\n~~~go\nx\n~~~\n\n" + strings.Repeat("## Section\n\nParagraph\n\n", 40)
	w.applySnapshot(&documentSnapshot{Path: "guide.md", Text: text, Version: 1})
	cfg := w.config()
	cfg.Width, cfg.Height = 980, 640
	session, err := headless.Open(cfg, nil, headless.Options{})
	check(err)
	defer session.Close()
	check(session.Frame())
	check(session.Frame())
	markers := w.blockSourceLines()
	for i, want := range []int{5, 7, 9, 13} {
		if len(markers) <= i || markers[i].line != want {
			t.Fatalf("unexpected source anchors: %v", markers)
		}
	}
	if again := w.blockSourceLines(); len(again) != len(markers) || &again[0] != &markers[0] {
		t.Fatal("unchanged layout rebuilt source markers")
	}
	// A stale sync baseline makes an accidental vertical follow observable.
	w.lastSourceScroll = -1
	check(session.Scroll(gfx.ScrollEvent{X: 220, Y: 370, DeltaX: 48, Precise: true}))
	check(session.Frame())
	if x, y := w.sourceView.ScrollOffset(); x != 48 || y != 0 || w.scroll != 0 || w.lastSourceScroll != -1 {
		t.Fatalf("horizontal scroll: source=(%v,%v) preview=%v baseline=%v", x, y, w.scroll, w.lastSourceScroll)
	}
	w.lastSourceScroll = 0
	openMarkdownTools(t, session, w)
	check(session.ClickLabel(tr(w.lang, "gutter.hide")))
	check(session.Frame())
	if w.sourceMarkers != nil {
		t.Fatal("width change retained stale source markers")
	}
	if w.showSourceLineNumbers() || len(w.code.blocks) != 1 {
		t.Fatal("expected a hidden source gutter and one code block")
	}
	for _, block := range w.code.blocks {
		if !w.codeOptions(block.key).numbers {
			t.Fatal("hiding source gutter disabled code line numbers")
		}
	}
	scroll := func(x float32) {
		check(session.Scroll(gfx.ScrollEvent{X: x, Y: 370, DeltaY: 260, Precise: true}))
		check(session.Frame())
	}
	scroll(780)
	_, source := w.sourceView.ScrollOffset()
	preview := w.scroll
	if source == 0 || preview == 0 {
		t.Fatal("source did not follow preview")
	}
	scroll(220)
	if w.scroll == preview {
		t.Fatal("preview ignored first source scroll")
	}
	openMarkdownTools(t, session, w)
	check(session.ClickLabel(tr(w.lang, "sync.on")))
	check(session.Frame())
	preview = w.scroll
	scroll(220)
	if w.scroll != preview {
		t.Fatal("preview moved with sync disabled")
	}
	_, source = w.sourceView.ScrollOffset()
	scroll(780)
	if _, now := w.sourceView.ScrollOffset(); now != source {
		t.Fatal("source moved with sync disabled")
	}
	w.jumpHeading(0)
	if w.scroll != 0 {
		t.Fatal("outline jump failed with sync disabled")
	}
}

func TestSyncScrollAndSourceLineButtonsSurfaceSaveFailure(t *testing.T) {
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
			DefaultViewMode: string(modeSplit),
		},
	}
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-1",
		Path:       "notes/sync-fail.md",
		Version:    1,
		Text:       "# Heading\n\nParagraph\n",
	})

	cfg := w.config()
	cfg.Width, cfg.Height = 960, 520
	session, err := headless.Open(cfg, nil, headless.Options{})
	check(err)
	defer session.Close()
	check(session.Frame())

	// Sync scroll toggle write failure surfaces error banner and keeps toggle enabled.
	openMarkdownTools(t, session, w)
	check(session.ClickLabel(tr(w.lang, "sync.on")))
	check(session.Frame())
	if w.saveError == "" {
		t.Fatal("expected saveError when sync scroll toggle persistence fails")
	}
	if !slices.Contains(session.Texts(), w.saveError) {
		t.Fatalf("expected saveError %q in rendered texts %v", w.saveError, session.Texts())
	}
	if !w.syncScrollEnabled() {
		t.Fatal("sync scroll state changed despite failed settings write")
	}

	// Dismiss banner, then verify source line numbers toggle write failure also surfaces error and stays off.
	check(session.ClickLabel(tr(w.lang, "preview.dismiss")))
	check(session.Frame())
	if w.saveError != "" {
		t.Fatalf("dismiss did not clear saveError: %q", w.saveError)
	}
	openMarkdownTools(t, session, w)
	check(session.ClickLabel(tr(w.lang, "gutter.show")))
	check(session.Frame())
	if w.saveError == "" {
		t.Fatal("expected saveError when source line numbers toggle persistence fails")
	}
	if !slices.Contains(session.Texts(), w.saveError) {
		t.Fatalf("expected saveError %q in rendered texts %v", w.saveError, session.Texts())
	}
	if w.showSourceLineNumbers() {
		t.Fatal("source line numbers state changed despite failed settings write")
	}

	// Switch to writable settings path: both toggles succeed and clear the error banner.
	store.mu.Lock()
	store.path = filepath.Join(t.TempDir(), "settings.json")
	store.mu.Unlock()
	openMarkdownTools(t, session, w)
	check(session.ClickLabel(tr(w.lang, "sync.on")))
	check(session.Frame())
	if w.saveError != "" || w.syncScrollEnabled() {
		t.Fatalf("after writable retry sync toggle: saveError=%q enabled=%v", w.saveError, w.syncScrollEnabled())
	}
	openMarkdownTools(t, session, w)
	check(session.ClickLabel(tr(w.lang, "gutter.show")))
	check(session.Frame())
	if w.saveError != "" || !w.showSourceLineNumbers() {
		t.Fatalf("after writable retry gutter toggle: saveError=%q enabled=%v", w.saveError, w.showSourceLineNumbers())
	}
}
