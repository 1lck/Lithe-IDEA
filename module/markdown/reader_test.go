//go:build vivahead

package main

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestReaderExitDuringFrameRestoresPreview(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DefaultViewMode = string(modeSplit)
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

func drainPostedUI(t *testing.T, posted <-chan func()) {
	t.Helper()
	select {
	case fn := <-posted:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for async refresh callback")
	}
}

func TestPinnedTabClearsPreviewAndCopyActionWhenSourceClosed(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DefaultViewMode = string(modeSplit)
	var (
		mu       sync.Mutex
		nextSnap = &documentSnapshot{
			DocumentID: "doc-a",
			Path:       "notes/A.md",
			Version:    1,
			Text:       "# Doc A\n\n```go\nfmt.Println(\"secret-A\")\n```\n",
		}
		nextErr error
	)
	posted := make(chan func(), 4)
	w := &previewWindow{
		m:     &module{settings: store},
		docID: "doc-a",
		wakes: new(app.Invalidator),
		lang:  i18n.English,
		fetchSnapshot: func(_ lithe.WorkspaceContext, target string) (*documentSnapshot, error) {
			if target != "doc-a" {
				return nil, errors.New("unexpected target: " + target)
			}
			mu.Lock()
			defer mu.Unlock()
			return nextSnap, nextErr
		},
		postUI: func(fn func()) { posted <- fn },
	}
	w.initHandlers()
	cfg := w.config()
	cfg.Width, cfg.Height = 960, 480
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	// Initial load renders A.md with its code block and Copy control.
	w.refreshAsync()
	drainPostedUI(t, posted)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.path != "notes/A.md" || len(w.code.blocks) != 1 {
		t.Fatalf("initial state path=%q blocks=%d, want notes/A.md and 1 block", w.path, len(w.code.blocks))
	}

	// Open fullscreen reader, then simulate closing A.md and refreshing.
	if err := session.ClickLabel(tr(w.lang, "code.fullscreen")); err != nil {
		t.Fatal(err)
	}
	if !w.code.fullscreen.open {
		t.Fatal("expected fullscreen reader to open")
	}
	if err := session.ClickLabel(tr(w.lang, "code.exitFullscreen")); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	nextSnap = nil
	nextErr = nil
	mu.Unlock()

	openMarkdownTools(t, session, w)
	if err := session.ClickLabel(tr(w.lang, "preview.refresh")); err != nil {
		t.Fatal(err)
	}
	drainPostedUI(t, posted)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}

	if w.path != "" || w.rawSource != "" || len(w.code.blocks) != 0 || len(w.headings) != 0 {
		t.Fatalf("closed document left stale state: path=%q rawLen=%d blocks=%d headings=%d",
			w.path, len(w.rawSource), len(w.code.blocks), len(w.headings))
	}
	if err := session.ClickLabel(tr(w.lang, "code.copy")); err == nil {
		t.Fatal("copy code button must not remain clickable after source document closes")
	}
	if !slices.Contains(session.Texts(), tr(w.lang, "preview.closed")) {
		t.Fatalf("expected closed-document empty message %q in %v", tr(w.lang, "preview.closed"), session.Texts())
	}
}

func TestTransientReadFailureShowsRetryWithoutClearingPreview(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu       sync.Mutex
		nextSnap = &documentSnapshot{
			DocumentID: "doc-a",
			Path:       "notes/A.md",
			Version:    1,
			Text:       "# Doc A\n\n```go\nv1()\n```\n",
		}
		nextErr error
	)
	posted := make(chan func(), 4)
	w := &previewWindow{
		m:     &module{settings: store},
		docID: "doc-a",
		wakes: new(app.Invalidator),
		lang:  i18n.English,
		fetchSnapshot: func(_ lithe.WorkspaceContext, _ string) (*documentSnapshot, error) {
			mu.Lock()
			defer mu.Unlock()
			return nextSnap, nextErr
		},
		postUI: func(fn func()) { posted <- fn },
	}
	w.initHandlers()
	cfg := w.config()
	cfg.Width, cfg.Height = 960, 480
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	w.refreshAsync()
	drainPostedUI(t, posted)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}

	// Simulate transient host error during refresh.
	mu.Lock()
	nextSnap = nil
	nextErr = errors.New("temporary host timeout")
	mu.Unlock()

	openMarkdownTools(t, session, w)
	if err := session.ClickLabel(tr(w.lang, "preview.refresh")); err != nil {
		t.Fatal(err)
	}
	drainPostedUI(t, posted)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.path != "notes/A.md" || len(w.code.blocks) != 1 {
		t.Fatalf("transient error cleared valid preview: path=%q blocks=%d", w.path, len(w.code.blocks))
	}
	if !slices.Contains(session.Texts(), tr(w.lang, "preview.loadFailed")) {
		t.Fatalf("expected retry banner %q in %v", tr(w.lang, "preview.loadFailed"), session.Texts())
	}

	// Recover on Retry click and verify updated content clears the banner.
	mu.Lock()
	nextSnap = &documentSnapshot{
		DocumentID: "doc-a",
		Path:       "notes/A.md",
		Version:    2,
		Text:       "# Doc A\n\n```go\nv2()\n```\n",
	}
	nextErr = nil
	mu.Unlock()

	if err := session.ClickLabel(tr(w.lang, "preview.retry")); err != nil {
		t.Fatal(err)
	}
	drainPostedUI(t, posted)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.loadError != "" {
		t.Fatalf("retry did not clear loadError: %q", w.loadError)
	}
	if got := w.code.blocks[1].text; got != "v2()" {
		t.Fatalf("code block after retry = %q, want v2()", got)
	}
}
