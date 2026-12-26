//go:build vivahead

package main

import (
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
	check(session.ClickLabel(tr(w.lang, "gutter.hide")))
	check(session.Frame())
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
