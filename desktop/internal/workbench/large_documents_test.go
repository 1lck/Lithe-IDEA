package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
)

// largeTestBudget is the whole-file budget the tests set, so that a file of a few kilobytes
// opens as a large document.
const largeTestBudget = 4096

// largeGoSource is about size bytes of Go source with characters of two to four bytes.
func largeGoSource(size int) []byte {
	var b bytes.Buffer
	b.WriteString("package main\n\n")
	for i := 0; b.Len() < size; i++ {
		b.WriteString("// 注释 naïve 😀 line\nfunc value")
		b.WriteString(strings.Repeat("x", i%5))
		b.WriteString("() int { return 1 }\n\n")
	}
	return b.Bytes()
}

// openLarge opens the file at path, which is over largeTestBudget, in a new project of root.
func openLarge(t *testing.T, h *harness, root, path string) *document {
	t.Helper()
	h.open(root)
	h.app.searchPreferences.MaxFileBytes = largeTestBudget
	h.app.openFile(h.app.project, path)
	h.settle()
	d := h.app.project.docs.byPath(path)
	if d == nil {
		t.Fatalf("the file did not open: %q", h.app.notice)
	}
	return d
}

// A file over the whole-file budget opens as a large document with its grammar and no
// language, and an edit of it is saved from the rope: the file then holds the edited text.
func TestLargeDocumentOpensEditsAndSaves(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	original := largeGoSource(10 * largeTestBudget)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	d := openLarge(t, h, root, path)
	if !d.large || d.languageID != "" || d.grammar == nil {
		t.Fatalf("large = %t, language = %q, grammar = %v", d.large, d.languageID, d.grammar != nil)
	}
	if !d.view.TextSnapshot().EqualBytes(original) {
		t.Fatal("the document does not hold the file's text")
	}
	h.app.insertForTest(d, "// 结尾\n")
	if !d.dirty() {
		t.Fatal("an edit left the document clean")
	}
	if d.autoSaveTimer != nil || d.recoveryTimer != nil {
		t.Fatal("an edit of a large document scheduled an auto-save or a draft")
	}
	h.app.saveDocument(h.app.project, d.id)
	h.settle()
	want := append(bytes.Clone(original), "// 结尾\n"...)
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("saved %d bytes, want %d, error %v", len(got), len(want), err)
	}
	if d.dirty() {
		t.Fatal("the document is still changed after its save")
	}
	// A second save is compared with the text the first one wrote.
	h.app.insertForTest(d, "// again\n")
	h.app.saveDocument(h.app.project, d.id)
	h.settle()
	want = append(want, "// again\n"...)
	if got, err = os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("second save: %d bytes, want %d, error %v", len(got), len(want), err)
	}
}

// A large document's save is guarded as any other: a file changed on disk is not replaced.
func TestLargeDocumentSaveDoesNotOverwriteExternalChanges(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	original := largeGoSource(6 * largeTestBudget)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	d := openLarge(t, h, root, path)
	h.app.insertForTest(d, "local")
	// The same length as the text that was read, so only the bytes tell them apart.
	external := bytes.Clone(original)
	external[len(external)/2] = 'Z'
	if err := os.WriteFile(path, external, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.saveDocument(h.app.project, d.id)
	h.settle()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, external) {
		t.Fatalf("the external content was overwritten: error %v", err)
	}
	if !d.view.Dirty() {
		t.Fatal("the edit was marked saved after a conflict")
	}
	// Do not discard the changed buffer on cleanup: restore the baseline so that it saves.
	t.Cleanup(func() {
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Error(err)
			return
		}
		h.app.closeProject()
		h.settle()
	})
}

// A clean large document follows its file: a change on disk is found by comparing the file
// with the rope and the text is read again.
func TestLargeDocumentReloadsAnExternalChange(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	original := largeGoSource(6 * largeTestBudget)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	d := openLarge(t, h, root, path)
	p := h.app.project
	// A check of an unchanged file reads it and changes nothing.
	revision := d.view.Revision()
	d.checkPending = true
	h.app.scheduleDocumentChecks(p)
	awaitDocumentState(t, h, func() bool { return !d.checking && !d.checkPending })
	if d.view.Revision() != revision || d.checkFailed {
		t.Fatalf("a check of an unchanged file changed the document (failed = %t)", d.checkFailed)
	}
	external := append(bytes.Clone(original), largeGoSource(2*largeTestBudget)...)
	if err := os.WriteFile(path, external, 0o600); err != nil {
		t.Fatal(err)
	}
	d.checkPending = true
	h.app.scheduleDocumentChecks(p)
	awaitDocumentState(t, h, func() bool { return d.view.TextSnapshot().EqualBytes(external) })
	if d.dirty() || d.conflicted || !d.large {
		t.Fatalf("after the reload: dirty = %t, conflicted = %t, large = %t", d.dirty(), d.conflicted, d.large)
	}
}

// The commands that work on a whole text are refused in a large document.
func TestLargeDocumentRefusesWholeTextCommands(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "page.html")
	if err := os.WriteFile(path, largeGoSource(6*largeTestBudget), 0o600); err != nil {
		t.Fatal(err)
	}
	d := openLarge(t, h, root, path)
	if isHTMLDocument(d) {
		t.Fatal("a large HTML file has a page")
	}
	before := d.view.Revision()
	h.app.toggleLineEnding(d)
	if d.view.Revision() != before {
		t.Fatal("the line endings of a large document were converted")
	}
}

func TestLargeDocumentFindReplacesOneAndDisablesOnlyReplaceAll(t *testing.T) {
	text := "alpha 😀 alpha\n" + strings.Repeat("filler\n", largeTestBudget)
	h, p, d := essentialsDocument(t, text)
	// Use the same immutable native storage while selecting the large-document path.
	d.large = true
	d.find.debounce = -1
	d.view.SetSelection(0, 0)
	h.app.openEditorFind(false, surfaceShortcut)
	d.find.query.SetText("alpha")
	h.app.refreshEditorFind(p, d)
	h.await("first streamed match", func() bool { return !d.find.pending && len(d.find.matches) == 1 })
	h.app.invalidator.Invalidate()
	h.settleChain()
	if !d.find.open || d.find.replace {
		t.Fatal("large-file Find did not open in collapsed mode")
	}
	h.clickNamed(h.shared("desktop.editorFind.showReplace"))
	h.settleChain()
	all, found := h.findPageHit(h.shared("desktop.editorFind.replaceAll"))
	if !d.find.replace || !found || !all.Disabled {
		t.Fatal("only Replace all must be disabled in a large document")
	}
	one, found := h.findPageHit(h.shared("desktop.editorFind.replaceOne"))
	if !found || one.Disabled {
		t.Fatal("Replace current is unavailable in a large document")
	}
	h.clickNamed(h.shared("desktop.editorFind.next"))
	h.await("second streamed match", func() bool { return !d.find.pending && len(d.find.matches) == 1 && d.find.matches[0].Start == 11 })
	h.clickNamed(h.shared("desktop.editorFind.previous"))
	h.await("previous streamed match", func() bool { return !d.find.pending && len(d.find.matches) == 1 && d.find.matches[0].Start == 0 })
	d.find.replacement.SetText("omega")
	h.clickNamed(h.shared("desktop.editorFind.replaceOne"))
	h.await("single streamed replacement", func() bool {
		return !d.find.pending && d.view.TextSnapshot().String() == "omega 😀 alpha\n"+strings.Repeat("filler\n", largeTestBudget)
	})
	d.view.Undo()
	if !d.view.TextSnapshot().EqualBytes([]byte(text)) {
		t.Fatal("single large-document replacement was not undoable")
	}
	h.settleChain()
	h.await("streamed matches after undo", func() bool { return !d.find.pending && len(d.find.matches) == 1 })
	d.view.SetReadOnly(true)
	h.app.invalidator.Invalidate()
	h.settleChain()
	one, found = h.findPageHit(h.shared("desktop.editorFind.replaceOne"))
	if !found || !one.Disabled {
		t.Fatal("read-only large document allowed replacement")
	}
	d.view.SetReadOnly(false)
	h.app.closeEditorFind(d)
	if d.find.open || d.find.timer != nil || d.find.cancel != nil {
		t.Fatal("large-document find retained its resources")
	}
}

// partBoundaryText is text of more than one part of a stream with a character of width bytes
// across the end of the first part.
func partBoundaryText(character string) []byte {
	lead := strings.Repeat("a", documentio.StreamPart-1)
	return []byte(lead + character + strings.Repeat("b\n", 4096))
}

func TestReadLargeDocumentClassifiesEachPart(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	limit := int64(4 * documentio.StreamPart)
	for _, character := range []string{"é", "中", "😀"} {
		text := partBoundaryText(character)
		content, err := readLargeDocument(context.Background(), write("valid", text), limit)
		if err != nil || !content.Snapshot().EqualBytes(text) {
			t.Fatalf("a %d-byte character across two parts: error %v", len(character), err)
		}
	}
	binary := partBoundaryText("中")
	binary[len(binary)-10] = 0
	cut := partBoundaryText("中")
	cut = append(cut, "中"[:2]...)
	invalid := partBoundaryText("中")
	invalid[documentio.StreamPart] = 'x' // The second byte of the character across the parts.
	cases := []struct {
		name string
		data []byte
		want error
	}{
		{"binary in a later part", binary, errNotText},
		{"a character cut by the end of the file", cut, errUnsupportedEncoding},
		{"a broken character across two parts", invalid, errUnsupportedEncoding},
		{"a byte order mark", append([]byte{0xEF, 0xBB, 0xBF}, partBoundaryText("é")...), errUnsupportedEncoding},
	}
	for _, c := range cases {
		if _, err := readLargeDocument(context.Background(), write("refused", c.data), limit); !errors.Is(err, c.want) {
			t.Fatalf("%s: error %v, want %v", c.name, err, c.want)
		}
	}
	if _, err := readLargeDocument(context.Background(), write("over", partBoundaryText("é")), documentio.StreamPart); !errors.Is(err, documentio.ErrTooLarge) {
		t.Fatalf("a file over the limit: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readLargeDocument(ctx, write("cancelled", partBoundaryText("é")), limit); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled read: %v", err)
	}
}

// The queue that notes a file as recently opened held the text of the last one after it was
// closed, so closing a file of a gigabyte gave nothing back until another file was opened.
func TestClosedLargeDocumentReleasesItsText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.log")
	const size = 16 << 20
	if err := os.WriteFile(path, bytes.Repeat([]byte("2026-12-23 INFO request served\n"), size/31), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(dir)
	h.app.searchPreferences.MaxFileBytes = largeTestBudget
	p := h.app.project
	before := int64(editorperf.LiveHeap())
	h.app.openFile(p, path)
	h.await("the large document", func() bool { return p.docs.byPath(path) != nil })
	h.settle()
	if held := int64(editorperf.LiveHeap()) - before; held < size/2 {
		t.Fatalf("the open document holds %d bytes, too few to tell whether closing it frees them", held)
	}
	h.app.closeDocument(p, p.docs.byPath(path).id)
	h.await("the document to close", func() bool { return p.docs.byPath(path) == nil })
	h.settle()
	perfPaint(t, h)
	if held := int64(editorperf.LiveHeap()) - before; held > size/4 {
		t.Fatalf("the closed document left %d bytes of its %d on the heap", held, size)
	}
}
