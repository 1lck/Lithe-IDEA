package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func linkModifierTestKey() gfx.Key {
	if runtime.GOOS == "darwin" {
		return gfx.KeyMetaLeft
	}
	return gfx.KeyControlLeft
}

func newLinkHoverHarness(t *testing.T) (*semanticFixture, *gfx.Canvas) {
	t.Helper()
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	canvas := &gfx.Canvas{}
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{"en-US"}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 960, 600
		driver, err := app.NewDriver(config, canvas)
		if err != nil {
			return nil, nil, err
		}
		return driver, driver.Close, nil
	})
	f := openSemanticFixture(t, h, kernel)
	// Avoid starting a hover request/timer during link hover pointer sweeps.
	f.h.app.semantics.hoverDelay = 60_000_000_000
	return f, canvas
}

func editorPointAt(t *testing.T, h *harness, view *editorview.View, line, col int) (float32, float32, gfx.Rect) {
	t.Helper()
	view.GoToNavigation(line, col, false)
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	rect, ok := view.CaretRect()
	if !ok {
		t.Fatalf("missing CaretRect at %d:%d", line, col)
	}
	return rect.X + rect.Width*0.5, rect.Y + rect.Height*0.5, rect
}

func editorHitCursor(t *testing.T, h *harness, hitID gfx.ID) gfx.PointerCursor {
	t.Helper()
	var found gfx.PointerCursor
	ok := false
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.ID == hitID && !hit.IsLabel {
			found = hit.Cursor
			ok = true
		}
	}
	if !ok {
		t.Fatalf("editor hit %v not found", hitID)
	}
	return found
}

func hoveredLinkUnderlines(canvas *gfx.Canvas) []gfx.Rect {
	linkColor := gfx.RGB24(0x3B76D1)
	var rects []gfx.Rect
	for _, rect := range canvas.Rectangles() {
		if rect.Color == linkColor {
			rects = append(rects, rect.Bounds)
		}
	}
	return rects
}

func TestModifierHoverUnderlinesNavigableSymbolAndSetsHandCursor(t *testing.T) {
	f, canvas := newLinkHoverHarness(t)
	source := "class Main {\n\tint count = 12345; // commentWord\n\tString s = \"stringWord\";\n}\n"
	if err := os.WriteFile(f.d.path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if !f.d.view.Reload(editorview.Prepare([]byte(source))) {
		t.Fatal("failed to reload document content")
	}
	f.h.settle()
	f.h.await("comment and string syntax highlighting", func() bool {
		var hasComment, hasString bool
		for _, tok := range f.d.view.SyntaxLine(nil, 1) {
			if strings.HasPrefix(tok.Name.String(), "comment") {
				hasComment = true
			}
		}
		for _, tok := range f.d.view.SyntaxLine(nil, 2) {
			if strings.HasPrefix(tok.Name.String(), "string") {
				hasString = true
			}
		}
		return hasComment && hasString
	})

	mainX, mainY, mainStart := editorPointAt(t, f.h, f.d.view, 0, 6)
	_, _, mainEnd := editorPointAt(t, f.h, f.d.view, 0, 10)
	spaceX, spaceY, _ := editorPointAt(t, f.h, f.d.view, 0, 5)
	eolX, eolY, _ := editorPointAt(t, f.h, f.d.view, 0, 12)
	numX, numY, _ := editorPointAt(t, f.h, f.d.view, 1, 14)
	commentX, commentY, _ := editorPointAt(t, f.h, f.d.view, 1, 25)
	stringX, stringY, _ := editorPointAt(t, f.h, f.d.view, 2, 15)
	tabIdentX, tabIdentY, _ := editorPointAt(t, f.h, f.d.view, 1, 6)
	f.d.view.GoToNavigation(0, 0, false)
	f.h.settle()

	// Without modifier held, hovering an identifier does not underline or switch cursor.
	if err := f.h.driver.Move(mainX, mainY); err != nil {
		t.Fatal(err)
	}
	if got := hoveredLinkUnderlines(canvas); len(got) != 0 {
		t.Fatalf("unexpected underline without modifier: %v", got)
	}
	if got := editorHitCursor(t, f.h, f.d.hit); got != gfx.PointerCursorText {
		t.Fatalf("cursor without modifier = %v, want PointerCursorText", got)
	}

	// Hold link modifier and hover Main -> underlined at exact span + hand cursor.
	modKey := linkModifierTestKey()
	if err := f.h.driver.KeyDown(modKey, ""); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.h.driver.KeyUp(modKey, "") }()

	if err := f.h.driver.Move(mainX, mainY); err != nil {
		t.Fatal(err)
	}
	underlines := hoveredLinkUnderlines(canvas)
	if len(underlines) != 1 {
		t.Fatalf("underline count on Main = %d, want 1", len(underlines))
	}
	wantW := mainEnd.X - mainStart.X
	if underlines[0].X < mainStart.X-0.5 || underlines[0].X > mainStart.X+0.5 ||
		underlines[0].Width < wantW-0.5 || underlines[0].Width > wantW+0.5 {
		t.Fatalf("Main underline = %v, want X=%.2f Width=%.2f", underlines[0], mainStart.X, wantW)
	}
	if got := editorHitCursor(t, f.h, f.d.hit); got != gfx.PointerCursorHand {
		t.Fatalf("cursor on Main = %v, want PointerCursorHand", got)
	}

	// Tab-indented identifier ("count") also underlines and gets hand cursor.
	if err := f.h.driver.Move(tabIdentX, tabIdentY); err != nil {
		t.Fatal(err)
	}
	if len(hoveredLinkUnderlines(canvas)) != 1 || editorHitCursor(t, f.h, f.d.hit) != gfx.PointerCursorHand {
		t.Fatal("expected underline and hand cursor on tab-indented identifier")
	}

	// Whitespace, past EOL, numbers, comments, and strings must clear the underline.
	for _, tc := range []struct {
		name string
		x, y float32
	}{
		{"whitespace", spaceX, spaceY},
		{"past EOL", eolX + 40, eolY},
		{"number", numX, numY},
		{"comment", commentX, commentY},
		{"string", stringX, stringY},
	} {
		if err := f.h.driver.Move(mainX, mainY); err != nil {
			t.Fatal(err)
		}
		if len(hoveredLinkUnderlines(canvas)) != 1 {
			t.Fatalf("failed to restore underline before %s check", tc.name)
		}
		if err := f.h.driver.Move(tc.x, tc.y); err != nil {
			t.Fatal(err)
		}
		if got := hoveredLinkUnderlines(canvas); len(got) != 0 {
			t.Fatalf("%s unexpectedly underlined: %v", tc.name, got)
		}
		if got := editorHitCursor(t, f.h, f.d.hit); got != gfx.PointerCursorText {
			t.Fatalf("%s cursor = %v, want PointerCursorText", tc.name, got)
		}
	}

	// Moving off the editor clears the underline.
	if err := f.h.driver.Move(mainX, mainY); err != nil {
		t.Fatal(err)
	}
	if len(hoveredLinkUnderlines(canvas)) != 1 {
		t.Fatal("expected underline before moving off editor")
	}
	if err := f.h.driver.Move(4, 4); err != nil {
		t.Fatal(err)
	}
	if got := hoveredLinkUnderlines(canvas); len(got) != 0 {
		t.Fatalf("moving off editor left underline: %v", got)
	}
	if got := editorHitCursor(t, f.h, f.d.hit); got != gfx.PointerCursorText {
		t.Fatalf("cursor off editor = %v, want PointerCursorText", got)
	}

	// Window focus loss clears the underline.
	if err := f.h.driver.Move(mainX, mainY); err != nil {
		t.Fatal(err)
	}
	if len(hoveredLinkUnderlines(canvas)) != 1 {
		t.Fatal("expected underline before LoseFocus")
	}
	if err := f.h.driver.LoseFocus(); err != nil {
		t.Fatal(err)
	}
	if err := f.h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := hoveredLinkUnderlines(canvas); len(got) != 0 {
		t.Fatalf("LoseFocus left underline: %v", got)
	}
}

func TestModifierHoverIgnoresPlainFileWithoutSemanticProvider(t *testing.T) {
	kernel := &testKernel{Client: core.NewClient()}
	canvas := &gfx.Canvas{}
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{"en-US"}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 960, 600
		driver, err := app.NewDriver(config, canvas)
		if err != nil {
			return nil, nil, err
		}
		return driver, driver.Close, nil
	})
	root := t.TempDir()
	plainPath := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(plainPath, []byte("plainIdentifier here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, plainPath)
	awaitDocumentState(t, h, func() bool { return documentNamed(p, "notes.txt") != nil })
	d := documentNamed(p, "notes.txt")
	h.app.focusDocument(d.id)
	h.settle()

	x, y, _ := editorPointAt(t, h, d.view, 0, 3)
	modKey := linkModifierTestKey()
	if err := h.driver.KeyDown(modKey, ""); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.driver.KeyUp(modKey, "") }()
	if err := h.driver.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if got := hoveredLinkUnderlines(canvas); len(got) != 0 {
		t.Fatalf("plain file without provider underlined: %v", got)
	}
	if got := editorHitCursor(t, h, d.hit); got != gfx.PointerCursorText {
		t.Fatalf("plain file cursor = %v, want PointerCursorText", got)
	}
}

func TestModifierHoverPrefersDocumentLinkOverCodeSymbol(t *testing.T) {
	f, canvas := newLinkHoverHarness(t)
	source := "// see https://example.com/docs\nclass Main {}\n"
	if err := os.WriteFile(f.d.path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if !f.d.view.Reload(editorview.Prepare([]byte(source))) {
		t.Fatal("failed to reload document content")
	}
	f.h.settle()
	f.h.await("comment syntax highlighting", func() bool {
		for _, tok := range f.d.view.SyntaxLine(nil, 0) {
			if strings.HasPrefix(tok.Name.String(), "comment") {
				return true
			}
		}
		return false
	})

	// Install a document link over the URL inside the comment.
	const linkStart, linkEnd = 7, len("// see https://example.com/docs")
	f.d.serverLinks.links = []pluginservice.EditorLink{{
		StartLine: 0, StartColumn: linkStart, EndLine: 0, EndColumn: linkEnd, Target: "https://example.com/docs",
	}}
	f.h.app.refreshDocumentLinks(f.d)

	_, _, startRect := editorPointAt(t, f.h, f.d.view, 0, linkStart)
	linkX, linkY, _ := editorPointAt(t, f.h, f.d.view, 0, linkStart+2)
	_, _, endRect := editorPointAt(t, f.h, f.d.view, 0, linkEnd)
	f.d.view.GoToNavigation(1, 0, false)
	f.h.settle()

	modKey := linkModifierTestKey()
	if err := f.h.driver.KeyDown(modKey, ""); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.h.driver.KeyUp(modKey, "") }()

	if err := f.h.driver.Move(linkX, linkY); err != nil {
		t.Fatal(err)
	}
	underlines := hoveredLinkUnderlines(canvas)
	if len(underlines) != 1 {
		t.Fatalf("document link underline count = %d, want 1", len(underlines))
	}
	wantW := endRect.X - startRect.X
	if underlines[0].X < startRect.X-0.5 || underlines[0].X > startRect.X+0.5 ||
		underlines[0].Width < wantW-0.5 || underlines[0].Width > wantW+0.5 {
		t.Fatalf("document link underline = %v, want X=%.2f Width=%.2f", underlines[0], startRect.X, wantW)
	}
	if got := editorHitCursor(t, f.h, f.d.hit); got != gfx.PointerCursorHand {
		t.Fatalf("document link cursor = %v, want PointerCursorHand", got)
	}
}
