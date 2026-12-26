//go:build vivahead

package main

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestReaderExitDuringFrameRestoresPreview(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()
	body := "\t中文🙂\r\n\r\n" + strings.Repeat("x", 200)
	w.applySnapshot(&documentSnapshot{
		Path: "sample.md", Version: 1,
		Text: "# Title\r\n\r\n~~~go\r\n" + body + "\r\n~~~\r\n" + strings.Repeat("\nparagraph\n", 60),
	})
	cfg := w.config()
	cfg.Width, cfg.Height = 1100, 480
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	w.scroll = 20
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if got := w.code.blocks[1].text; got != body {
		t.Fatalf("copy payload = %q, want %q", got, body)
	}
	if err := session.ClickLabel(tr(w.lang, "code.fullscreen")); err != nil {
		t.Fatal(err)
	}
	if !w.code.fullscreen.open || !w.code.fullscreen.view.ReadOnly() {
		t.Fatal("expected a read-only reader")
	}
	if err := session.ClickLabel(tr(w.lang, "code.exitFullscreen")); err != nil {
		t.Fatal(err)
	}
	if w.code.fullscreen.open || w.scroll != 20 {
		t.Fatalf("exit left reader open=%v, scroll=%v", w.code.fullscreen.open, w.scroll)
	}
}
