package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// TestDeletingFromTheTreeKeepsTheFilesForTheFolderHistory deletes two files of a folder from the
// project tree. Before they go, one batch saves them; the folder's Local History lists that
// change with both files marked deleted, Deleted Only keeps it, and Restore All Deleted writes
// both back with their text, creating the folder again, and lists them in the tree.
func TestDeletingFromTheTreeKeepsTheFilesForTheFolderHistory(t *testing.T) {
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

	history := &p.folderHistory
	h.app.openFolderHistory(p, "")
	h.await("the project's changes", func() bool { return !history.loading && len(history.events) > 0 && history.previewReady })
	if history.failure != "" {
		t.Fatalf("listing failed: %s", history.failure)
	}
	event := history.events[0]
	var deleted []string
	for _, entry := range event.Entries {
		if !entry.Exists {
			deleted = append(deleted, entry.RelativePath)
		}
	}
	slices.Sort(deleted)
	if event.Reason != "beforeDelete" || !event.Batch || !slices.Equal(deleted, []string{"src/a.txt", "src/b.txt"}) {
		t.Fatalf("newest change %q batch %v deleted %v, want one beforeDelete batch of both files", event.Reason, event.Batch, deleted)
	}
	if got := len(history.restorableDeleted()); got != 2 {
		t.Fatalf("%d files to restore, want 2", got)
	}

	history.deletedOnly = true
	h.app.loadFolderHistory(p)
	h.await("the deleted files only", func() bool { return !history.loading && len(history.events) > 0 })
	for _, event := range history.events {
		for _, entry := range event.Entries {
			if entry.Exists {
				t.Fatalf("Deleted Only lists %s, which exists", entry.RelativePath)
			}
		}
	}

	label := i18n.SharedFormat(h.app.language(), "desktop.history.folder.restoreDeleted", map[string]string{"count": "2"})
	h.click(center(h.popupHit(label)))
	// The folder the restore created is listed again, collapsed as a new folder is.
	h.await("the restored folder in the tree", func() bool { return !history.busy && p.tree.find("src") != nil })
	for _, name := range []string{"src/a.txt", "src/b.txt"} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || string(data) != name+"\n" {
			t.Fatalf("%s restored as %q, %v", name, data, err)
		}
	}
	h.await("the listing without deleted files", func() bool { return !history.loading && len(history.restorableDeleted()) == 0 })
}

// TestRestoringNeverOverwritesAFileThatExistsAgain restores a deleted file that was created
// again meanwhile: the file on disk keeps its text and the dialog says why it was left.
func TestRestoringNeverOverwritesAFileThatExistsAgain(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	stubTreeTrash(t)
	h.app.removeTreeItems(p, []string{"a.txt"}, false)
	h.settleChain()
	history := &p.folderHistory
	h.app.openFolderHistory(p, "")
	h.await("the deleted file", func() bool { return !history.loading && len(history.restorableDeleted()) == 1 })
	full := filepath.Join(root, "a.txt")
	if err := os.WriteFile(full, []byte("newer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.restoreAllDeleted(p)
	h.await("the refused restore", func() bool { return !history.busy && history.failure != "" })
	if data, err := os.ReadFile(full); err != nil || string(data) != "newer\n" {
		t.Fatalf("restoring overwrote the file: %q, %v", data, err)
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

	kernel := h.app.kernel.(localHistoryKernel)
	storage, ok := h.app.localHistoryDirectory(root)
	if !ok {
		t.Fatal("no local history store")
	}
	var entries []core.HistoryEntry
	deadline := time.Now().Add(10 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		listed, err := kernel.HistoryEntries(ctx, root, storage, "document.txt")
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		entries = listed
		if slices.ContainsFunc(entries, func(e core.HistoryEntry) bool { return e.Reason == "beforeExternalChange" }) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no snapshot before the change on disk among %+v", entries)
		}
		h.settle()
	}
	for _, entry := range entries {
		want := map[string]string{"beforeExternalChange": "initial\n", "externalChange": "external\n"}[entry.Reason]
		if want == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		text, err := kernel.HistoryContent(ctx, storage, entry.ContentPath)
		cancel()
		if err != nil || text != want {
			t.Fatalf("%s snapshot holds %q (%v), want %q", entry.Reason, text, err, want)
		}
	}
}

// TestFolderHistoryRestorableDeletedTakesTheNewestSnapshot keeps, for each deleted file, the
// snapshot of the newest change, and leaves out files that exist.
func TestFolderHistoryRestorableDeletedTakesTheNewestSnapshot(t *testing.T) {
	entry := func(id, rel string, exists bool) core.HistoryDirectoryEntry {
		return core.HistoryDirectoryEntry{HistoryEntry: core.HistoryEntry{ID: id, RelativePath: rel}, Exists: exists}
	}
	h := folderHistoryState{events: []core.HistoryDirectoryEvent{
		{ID: "2", Entries: []core.HistoryDirectoryEntry{entry("n", "gone.txt", false), entry("k", "here.txt", true)}},
		{ID: "1", Entries: []core.HistoryDirectoryEntry{entry("o", "gone.txt", false), entry("x", "other.txt", false)}},
	}}
	var got []string
	for _, e := range h.restorableDeleted() {
		got = append(got, e.ID)
	}
	if !slices.Equal(got, []string{"n", "x"}) {
		t.Fatalf("restorable %v, want the newest snapshot of each deleted file", got)
	}
}

// TestFolderHistoryTimeIsShort shows today's changes by clock time, this year's with the date
// and older ones by date.
func TestFolderHistoryTimeIsShort(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.Local)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 12, 2, 9, 5, 0, 0, time.Local), "09:05"},
		{time.Date(2026, 3, 1, 9, 5, 0, 0, time.Local), "03-01 09:05"},
		{time.Date(2025, 12, 2, 9, 5, 0, 0, time.Local), "2025-12-02"},
	} {
		if got := folderHistoryTime(c.at.Unix(), now); got != c.want {
			t.Errorf("%v shown as %q, want %q", c.at, got, c.want)
		}
	}
}

// TestRollbackKeepsTheChangedTextInLocalHistory rolls back a changed file: before Git rewrites
// it, a beforeVcsRollback batch saves the text it had, which the folder's history lists.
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

	history := &p.folderHistory
	h.app.openFolderHistory(p, "")
	h.await("the rollback's change", func() bool {
		return !history.loading && slices.ContainsFunc(history.events, func(e core.HistoryDirectoryEvent) bool { return e.Reason == "beforeVcsRollback" })
	})
	i := slices.IndexFunc(history.events, func(e core.HistoryDirectoryEvent) bool { return e.Reason == "beforeVcsRollback" })
	h.app.selectFolderHistoryEvent(p, i)
	entry, ok := history.selectedEntry()
	if !ok || entry.RelativePath != "changed.txt" {
		t.Fatalf("the rollback's change holds %+v", history.events[i].Entries)
	}
	h.await("the snapshot's text", func() bool { return history.previewReady && history.previewID == entry.ID })
	if history.preview != string(changed) {
		t.Fatalf("the snapshot holds %q, want the text before the rollback %q", history.preview, changed)
	}
}
