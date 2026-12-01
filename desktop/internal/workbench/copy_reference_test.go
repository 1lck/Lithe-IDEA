package workbench

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestCopyReferenceLocationWithoutServerCopiesFileLine(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	path := filepath.Join(root, "reference.go")
	if err := os.WriteFile(path, []byte("package main\nfunc work() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("document not opened")
	}
	d.view.GoToLine(2)
	h.app.copyReferenceLocation(p, d)
	h.await("copy file and line", func() bool {
		return h.driver.Clipboard() == path+"#L2"
	})
}

func TestCopyReferenceLocationUsesLanguageSymbols(t *testing.T) {
	f := newSemanticFixture(t)
	f.server.features = map[string]bool{featureDocumentSymbols: true}
	f.d.view.SetSelection(0, 0)
	f.h.app.copyReferenceLocation(f.p, f.d)
	f.h.await("reference symbol request submitted", func() bool {
		req := f.h.app.editor.copyReference.request
		return req != nil && req.pending != nil && req.pending.operation != ""
	})
	pending := f.h.app.editor.copyReference.request.pending
	f.deliver(t, pending.operation, pluginMethodDocumentSymbols, symbolsResult(t,
		symbolAt("DemoClass", 5, 0, 1,
			symbolAt("goHome(String,Integer)", 6, 0, 1)),
	))
	f.h.await("symbol reference request settled", func() bool {
		return f.h.app.editor.copyReference.request == nil
	})
	if got := f.h.driver.Clipboard(); got != "DemoClass#goHome(String,Integer)#L1" {
		t.Fatalf("copied %q, want method reference", got)
	}
}

func TestCopyReferenceLocationDiscardsOldDocumentRevision(t *testing.T) {
	f := newSemanticFixture(t)
	f.server.features = map[string]bool{featureDocumentSymbols: true}
	f.h.app.copyReferenceLocation(f.p, f.d)
	f.h.await("stale-reference symbol request submitted", func() bool {
		req := f.h.app.editor.copyReference.request
		return req != nil && req.pending != nil && req.pending.operation != ""
	})
	pending := f.h.app.editor.copyReference.request.pending
	f.h.app.insertForTest(f.d, "changed")
	f.deliver(t, pending.operation, pluginMethodDocumentSymbols, symbolsResult(t,
		symbolAt("Outdated", 5, 0, 1),
	))
	f.h.settleChain()
	if got := f.h.driver.Clipboard(); strings.Contains(got, "Outdated") {
		t.Fatalf("stale reference copied: %q", got)
	}
	if f.h.app.editor.copyReference.request != nil {
		t.Fatal("a reference request for an edited document stays pending")
	}
}

func TestEditorContextMenuCopiesReferenceAtSecondaryPress(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	path := filepath.Join(root, "reference.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("document missing")
	}
	bounds := h.topHit(d.hit)
	at := center(bounds)
	line, _, ok := d.view.PositionAt(at.X, at.Y)
	if !ok {
		t.Fatal("editor has not painted")
	}
	h.rightClickAt(bounds)
	h.clickNamed(h.shared("desktop.contextMenu.copyPasteSpecial"))
	h.clickNamed(h.shared("native.copyPathReference"))
	h.clickNamed(h.shared("native.copySourceLocation"))
	h.await("right-click location copied", func() bool {
		return h.driver.Clipboard() == path+"#L"+strconv.Itoa(line+1)
	})
}

// A language server that never answers does not hold the copy back: once the wait for its
// symbols runs out, the request is cancelled and the file and line are copied, as without a
// server.
func TestCopyReferenceLocationFallsBackWhenSymbolsNeverArrive(t *testing.T) {
	f := newSemanticFixture(t)
	f.server.features = map[string]bool{featureDocumentSymbols: true}
	f.h.app.editor.copyReference.symbolsWait = time.Millisecond
	f.d.view.SetSelection(0, 0)
	f.h.app.copyReferenceLocation(f.p, f.d)
	f.h.await("file and line copied without symbols", func() bool {
		return f.h.driver.Clipboard() == f.d.path+"#L1"
	})
	if f.h.app.editor.copyReference.request != nil {
		t.Fatal("the reference request stays after its fallback was copied")
	}
	if len(f.h.app.semantics.pending) != 0 {
		t.Fatalf("the unanswered symbols request stays pending: %+v", f.h.app.semantics.pending)
	}
}

// A secondary press belongs to the menu it opens. Once that menu closes without a choice, a
// menu opened from the keyboard copies the caret's line, not the old pointer position.
func TestEditorContextMenuForgetsPressAfterItCloses(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	path := filepath.Join(root, "reference.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("document missing")
	}
	bounds := h.topHit(d.hit)
	at := center(bounds)
	line, _, ok := d.view.PositionAt(at.X, at.Y)
	if !ok || line == 0 {
		t.Fatalf("the press lands on line %d (painted %v); want a line after the first", line, ok)
	}
	h.rightClickAt(bounds)
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.shows(h.shared("desktop.contextMenu.copyPasteSpecial")) {
		t.Fatal("Escape left the editor menu open")
	}
	d.view.SetSelection(0, 0)
	h.app.focusDocument(d.id)
	h.settle()
	if err := h.driver.Key(gfx.KeyF10, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.clickNamed(h.shared("desktop.contextMenu.copyPasteSpecial"))
	h.clickNamed(h.shared("native.copyPathReference"))
	h.clickNamed(h.shared("native.copySourceLocation"))
	h.await("caret line copied", func() bool {
		return h.driver.Clipboard() == path+"#L1"
	})
}
