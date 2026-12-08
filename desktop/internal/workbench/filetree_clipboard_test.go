package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func fakeTreeClipboardRevision(t *testing.T) *uint64 {
	t.Helper()
	previous := treeClipboardRevision
	revision := uint64(1)
	treeClipboardRevision = func() (uint64, bool) { return revision, true }
	t.Cleanup(func() { treeClipboardRevision = previous })
	return &revision
}

// Use the driver's clipboard so a regression never replaces the user's files.
func TestProjectTreeCopyShortcutPublishesSystemFiles(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "notes.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.openTree(t, root)
	h.click(center(h.treeRowHit("notes.txt").Bounds))
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	files, err := app.ClipboardFiles()
	if want := []string{filepath.Join(root, "notes.txt")}; err != nil || !slices.Equal(files, want) {
		t.Fatalf("Copy clipboard = %v, %v; want %v", files, err, want)
	}
}

func TestProjectTreeDeleteShortcutRequiresConfirmation(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "notes.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.click(center(h.treeRowHit("notes.txt").Bounds))
	if err := h.driver.Key(gfx.KeyDelete, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !p.tree.removal.open || !slices.Equal(p.tree.removal.paths, []string{"notes.txt"}) {
		t.Fatalf("Delete confirmation = %+v", p.tree.removal)
	}
	if _, err := os.Stat(filepath.Join(root, "notes.txt")); err != nil {
		t.Fatalf("Delete changed the file before confirmation: %v", err)
	}
}

func TestProjectTreeCopyMenuPublishesSystemFiles(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "notes.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.openTree(t, root)
	h.rightClickNamed("notes.txt")
	h.click(center(h.popupHit(h.shared("desktop.files.copy"))))
	h.settle()
	files, err := app.ClipboardFiles()
	if want := []string{filepath.Join(root, "notes.txt")}; err != nil || !slices.Equal(files, want) {
		t.Fatalf("menu Copy clipboard = %v, %v; want %v", files, err, want)
	}
}

func TestProjectTreePasteMenuAcceptsExternalSystemFiles(t *testing.T) {
	source, root := t.TempDir(), t.TempDir()
	writeTreeFiles(t, source, "external.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.driver.SetClipboardFiles([]string{filepath.Join(source, "external.txt")})
	h.rightClickNamed(p.tree.root.name)
	paste := h.shared("desktop.files.paste")
	if !h.hasPopupItem(paste) {
		t.Fatal("Paste is absent when Explorer/Finder supplied files")
	}
	h.click(center(h.popupHit(paste)))
	h.await("the external file pasted into the project", func() bool {
		return p.tree.find("external.txt") != nil
	})
	bytes, err := os.ReadFile(filepath.Join(root, "external.txt"))
	if err != nil || string(bytes) != "external.txt\n" {
		t.Fatalf("pasted contents = %q, %v", bytes, err)
	}
}

func TestProjectTreePasteShortcutUsesCoreNamesWithoutOverwriting(t *testing.T) {
	source, root := t.TempDir(), t.TempDir()
	writeTreeFiles(t, source, "external.txt", "pkg.v2/nested.txt", ".ignore")
	writeTreeFiles(t, root, "external.txt", "pkg.v2/keep.txt", ".ignore")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.driver.SetClipboardFiles([]string{
		filepath.Join(source, "external.txt"), filepath.Join(source, "pkg.v2"), filepath.Join(source, ".ignore"),
	})
	h.click(center(h.treeRowHit(p.tree.root.name).Bounds))
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'v'); err != nil {
		t.Fatal(err)
	}
	h.await("the first clipboard batch", func() bool { return p.tree.find(".ignore copy") != nil })
	for _, name := range []string{"external copy.txt", "pkg.v2 copy/nested.txt", ".ignore copy", "pkg.v2/keep.txt"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatalf("expected pasted or preserved %s: %v", name, err)
		}
	}
	// A repeated paste must use the actual destination, even if the tree has not loaded it.
	h.app.treePaste(p, p.tree.root)
	h.await("the second clipboard batch", func() bool { return p.tree.find("external copy 2.txt") != nil })
}

func TestProjectTreeCutDoesNotSurviveSystemClipboardReplacement(t *testing.T) {
	for _, replacement := range []string{"text", "same files"} {
		t.Run(replacement, func(t *testing.T) {
			revision := fakeTreeClipboardRevision(t)
			root := t.TempDir()
			writeTreeFiles(t, root, "notes.txt", "target/.keep")
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			p := h.openTree(t, root)
			h.app.treeCut(p, p.tree.find("notes.txt"))
			*revision++
			if replacement == "text" {
				h.driver.SetClipboard("plain text")
			} else {
				h.driver.SetClipboardFiles([]string{filepath.Join(root, "notes.txt")})
			}
			h.app.treePaste(p, p.tree.find("target"))
			h.settleChain()
			if _, err := os.Stat(filepath.Join(root, "notes.txt")); err != nil {
				t.Fatalf("a new clipboard moved the earlier cut: %v", err)
			}
			_, err := os.Stat(filepath.Join(root, "target/notes.txt"))
			if replacement == "text" && !os.IsNotExist(err) {
				t.Fatalf("text clipboard pasted the stale file: %v", err)
			}
			if replacement == "same files" && err != nil {
				t.Fatalf("new file clipboard did not copy: %v", err)
			}
		})
	}
}

func TestProjectTreeShortcutsDoNotActInEditorOrDialog(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "notes.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.click(center(h.treeRowHit("notes.txt").Bounds))
	h.await("the preview tab", func() bool { return p.docs.byPath(filepath.Join(root, "notes.txt")) != nil })
	doc := p.docs.byPath(filepath.Join(root, "notes.txt"))
	h.click(center(h.hit(doc.hit)))
	h.driver.SetClipboard("keep this text")
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyDelete, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.tree.removal.open {
		t.Fatal("editor Delete opened the tree's removal dialog")
	}
	if files, err := app.ClipboardFiles(); err == nil || len(files) != 0 {
		t.Fatalf("editor Copy published tree files: %v, %v", files, err)
	}
	h.app.openTreeRemoval(p, []string{"notes.txt"})
	h.app.invalidator.Invalidate()
	h.settle()
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'c'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if files, err := app.ClipboardFiles(); err == nil || len(files) != 0 {
		t.Fatalf("dialog Copy published tree files: %v, %v", files, err)
	}
}

type gatedTreePreviewKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
}

func (k *gatedTreePreviewKernel) DecodeFileBytes(ctx context.Context, data []byte, encoding string) (core.DecodedFile, error) {
	close(k.entered)
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case <-k.release:
		return k.Client.DecodeFileBytes(ctx, data, encoding)
	case <-wait.Done():
		return core.DecodedFile{}, wait.Err()
	}
}

func TestProjectTreeEnterDuringSlowPreviewFocusesEditor(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("\xef\xbb\xbfnotes\n"), 0600); err != nil {
		t.Fatal(err)
	}
	kernel := &gatedTreePreviewKernel{testKernel: &testKernel{Client: core.NewClient()}, entered: make(chan struct{}), release: make(chan struct{})}
	unblock := sync.OnceFunc(func() { close(kernel.release) })
	defer unblock()
	h := newHarness(t, kernel)
	t.Cleanup(unblock)
	p := h.openTree(t, root)
	h.sendClick(center(h.treeRowHit("notes.txt").Bounds))
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
waiting:
	for {
		select {
		case <-kernel.entered:
			break waiting
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-deadline.C:
			t.Fatal("preview did not reach its controlled read")
		}
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	unblock()
	h.await("the editor activated while the preview was reading", func() bool {
		doc := p.docs.byPath(filepath.Join(root, "notes.txt"))
		return doc != nil && h.driver.Snapshot().Focused == doc.hit
	})
}

type gatedTreePasteKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
}

func (k *gatedTreePasteKernel) CopyWorkspaceEntryFrom(ctx context.Context, root, sourceRoot, source, target string) (core.WorkspaceEntry, error) {
	close(k.entered)
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case <-k.release:
		return k.Client.CopyWorkspaceEntryFrom(ctx, root, sourceRoot, source, target)
	case <-wait.Done():
		return core.WorkspaceEntry{}, wait.Err()
	}
}

func TestProjectCloseWaitsForClipboardPasteWithoutBlockingInput(t *testing.T) {
	source, root := t.TempDir(), t.TempDir()
	writeTreeFiles(t, source, "external.txt")
	writeTreeFiles(t, root, "keep.txt")
	kernel := &gatedTreePasteKernel{testKernel: &testKernel{Client: core.NewClient()}, entered: make(chan struct{}), release: make(chan struct{})}
	var once sync.Once
	unblock := func() { once.Do(func() { close(kernel.release) }) }
	defer unblock()
	h := newHarness(t, kernel)
	// Release before the harness cleanup waits for the project's writes.
	t.Cleanup(unblock)
	p := h.openTree(t, root)
	h.driver.SetClipboardFiles([]string{filepath.Join(source, "external.txt")})
	h.app.treePaste(p, p.tree.root)
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
waiting:
	for {
		select {
		case <-kernel.entered:
			break waiting
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-deadline.C:
			t.Fatal("paste did not reach its controlled Core boundary")
		}
	}
	h.sendClick(center(h.treeRowHit("keep.txt").Bounds))
	if p.tree.selected == nil || p.tree.selected.path != "keep.txt" {
		t.Fatal("input did not respond while clipboard copy was blocked")
	}
	h.app.closeProject()
	if h.app.project != p {
		t.Fatal("project closed before the paste receipt")
	}
	unblock()
	h.await("close after the clipboard paste receipt", func() bool { return h.app.project == nil })
	if bytes, err := os.ReadFile(filepath.Join(root, "external.txt")); err != nil || string(bytes) != "external.txt\n" {
		t.Fatalf("paste was lost during close: %q, %v", bytes, err)
	}
}
