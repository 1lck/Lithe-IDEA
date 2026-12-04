package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestLocalHistoryBatchHasItsFullTimeoutAfterWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &project{root: t.TempDir(), ctx: t.Context()}
		writeTreeFiles(t, p.root, "keep.txt")
		k := &testKernel{Client: core.NewClient()}
		a := &App{project: p, kernel: k, store: store.At(t.TempDir())}
		storage, _ := a.localHistoryDirectory(p.root)
		earlier := reserveLocalHistoryWrite(storage)
		snapshot := a.prepareHistorySnapshot(p)
		go snapshot.take(t.Context(), "beforeDelete", []string{"keep.txt"}, nil)
		synctest.Wait()
		// Advance virtual time past the entire batch budget while the earlier write holds its turn.
		time.Sleep(localHistorySnapshotTimeout + time.Second)
		if err := earlier(t.Context(), func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		entries, err := k.HistoryEntries(t.Context(), p.root, storage, "keep.txt")
		if err != nil || len(entries) != 1 || entries[0].Reason != "beforeDelete" {
			t.Fatalf("queued batch recorded %+v, err %v", entries, err)
		}
	})
}

func TestLocalHistoryCancelledDeletionKeepsTheFile(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "keep.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	storage, _ := h.app.localHistoryDirectory(root)
	earlier := reserveLocalHistoryWrite(storage)
	released := false
	defer func() {
		if !released {
			_ = earlier(context.Background(), func() error { return nil })
		}
	}()
	h.app.removeTreeItems(p, []string{"keep.txt"}, true)
	p.cancel()
	released = true
	if err := earlier(t.Context(), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if _, err := os.Stat(filepath.Join(root, "keep.txt")); err != nil {
		t.Fatalf("file after cancelling deletion: %v", err)
	}
}

// awaitHistory waits, within ten seconds, until the snapshots Core keeps for the project-relative
// file rel under root have one taken for reason, and returns them with the text of each.
func awaitHistory(t *testing.T, h *harness, root, rel, reason string) map[string]string {
	t.Helper()
	kernel := h.app.kernel.(localHistoryKernel)
	storage, ok := h.app.localHistoryDirectory(root)
	if !ok {
		t.Fatal("no local history store")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		entries, err := kernel.HistoryEntries(ctx, root, storage, rel)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(entries, func(e core.HistoryEntry) bool { return e.Reason == reason }) {
			texts := map[string]string{}
			for _, entry := range entries {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				text, err := kernel.HistoryContent(ctx, storage, entry.ContentPath)
				cancel()
				if err != nil {
					t.Fatal(err)
				}
				texts[entry.Reason] = text
			}
			return texts
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s snapshot of %s among %+v", reason, rel, entries)
		}
		h.settle()
	}
}

// TestDeletingFromTheTreeKeepsTheFilesInLocalHistory deletes a folder from the project tree.
// Before it goes, one batch saves each file in it with its text.
func TestDeletingFromTheTreeKeepsTheFilesInLocalHistory(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/a.txt", "src/b.txt", "keep.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	stubTreeTrash(t)
	h.app.removeTreeItems(p, []string{"src"}, false)
	h.settleChain()
	if _, err := os.Stat(filepath.Join(root, "src")); !os.IsNotExist(err) {
		t.Fatalf("the folder was not deleted: %v", err)
	}
	for _, rel := range []string{"src/a.txt", "src/b.txt"} {
		if got := awaitHistory(t, h, root, rel, "beforeDelete")["beforeDelete"]; got != rel+"\n" {
			t.Fatalf("%s saved as %q before the delete", rel, got)
		}
	}
}

// TestAReloadFromDiskKeepsTheTextBeforeIt changes an open file on disk. The editor reloads it,
// and the file's history holds the text it had before as well as the new one.
func TestAReloadFromDiskKeepsTheTextBeforeIt(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "document.txt")
	if err := os.WriteFile(path, []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	awaitDocumentState(t, h, func() bool { return p.docs.byPath(path) != nil })
	doc := p.docs.byPath(path)
	if err := os.WriteFile(path, []byte("external\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { data, _ := doc.view.Text(); return string(data) == "external\n" })
	// The background job records the old text first. Wait for its second snapshot.
	texts := awaitHistory(t, h, root, "document.txt", "externalChange")
	if texts["beforeExternalChange"] != "initial\n" || texts["externalChange"] != "external\n" {
		t.Fatalf("snapshots around the change on disk hold %q", texts)
	}
}

// TestRollbackKeepsTheChangedTextInLocalHistory rolls back a changed file: before Git rewrites
// it, a beforeVcsRollback batch saves the text it had.
func TestRollbackKeepsTheChangedTextInLocalHistory(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	changed, err := os.ReadFile(filepath.Join(dir, "changed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	h.app.openRollback(p, []core.GitChange{changeOf(t, p, "changed.txt")})
	h.app.post(func(*App) {})
	h.settle()
	h.app.runRollback(p)
	h.settleChain()
	if got := gitRun(t, dir, "status", "--porcelain"); got != "" {
		t.Fatalf("status after the rollback = %q, want clean", got)
	}
	if got := awaitHistory(t, h, p.root, "changed.txt", "beforeVcsRollback")["beforeVcsRollback"]; got != string(changed) {
		t.Fatalf("the snapshot holds %q, want the text before the rollback %q", got, changed)
	}
}
