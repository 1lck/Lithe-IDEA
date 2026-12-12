package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

// TestLocalHistoryComparesTheSelectedSnapshotWithTheCurrentText records two snapshots of a file
// and checks the window: the newest is selected and shown in the editor's Diff page, read only and
// side by side, against the current text, with Core's lines and the two sides named. Selecting
// the older one compares it instead. The open editor's unsaved text is the current side over the
// file on disk. A snapshot that matches the current text shows no differences and the banner.
// Closing the window releases its Diff page, which never shows among the editor area's tabs. The
// snapshots are kept in the client's data directory.
func TestLocalHistoryComparesTheSelectedSnapshotWithTheCurrentText(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte("one\n"), after: []byte("two\n")}, historyByUser)
	h.settle()
	stored, err := os.ReadDir(filepath.Join(h.store.Dir(), "LocalHistory"))
	if err != nil || len(stored) != 1 {
		t.Fatalf("the snapshots are not kept in the client's data directory: %v, %v", stored, err)
	}
	history, words := &p.history, h.app.text.History
	compared := func(what string) *diffTab {
		t.Helper()
		h.await(what, func() bool {
			return history.failure != "" || (history.ready && history.diff != nil && history.diff.file != nil && !history.diff.loading)
		})
		if history.failure != "" {
			t.Fatalf("%s failed: %s", what, history.failure)
		}
		return history.diff
	}
	contents := func(tab *diffTab) []string {
		var out []string
		for _, line := range tab.file.Lines {
			out = append(out, strings.TrimSpace(line.Content))
		}
		return out
	}

	h.app.openLocalHistory(p, path)
	h.await("the snapshots", func() bool { return !history.loading && len(history.entries) == 2 })
	newer, older := history.entries[0], history.entries[1]
	tab := compared("the newest snapshot")
	if history.selected != 0 {
		t.Fatalf("selected %d, want the newest", history.selected)
	}
	if left, right := h.app.diffSideLabels(tab); left != h.app.localHistorySide(newer) || right != words.CurrentVersion {
		t.Fatalf("sides %q and %q, want the snapshot and the current text", left, right)
	}
	if !tab.readOnly() || !tab.split || tab.root != root || tab.change.Path != "a.txt" {
		t.Fatalf("Diff read only %v, split %v, root %q, path %q", tab.readOnly(), tab.split, tab.root, tab.change.Path)
	}
	if tab.differences() != 0 || !slices.Contains(contents(tab), "two") {
		t.Fatalf("the newest snapshot matches the file, got %d differences and lines %q", tab.differences(), contents(tab))
	}
	h.settle()
	// The banner that says the contents are identical hides with its link.
	h.click(center(h.popupHit(words.Hide)))
	if !history.identicalHidden {
		t.Fatal("the banner's link did not hide it")
	}

	h.app.selectLocalHistory(p, 1)
	tab = compared("the older snapshot")
	if got := contents(tab); tab.file.Additions != 1 || tab.file.Deletions != 1 || !slices.Contains(got, "one") || !slices.Contains(got, "two") {
		t.Fatalf("lines %q, +%d −%d", got, tab.file.Additions, tab.file.Deletions)
	}
	if left, _ := h.app.diffSideLabels(tab); left != h.app.localHistorySide(older) {
		t.Fatalf("the snapshot side is named %q", left)
	}
	if history.text != "one\n" {
		t.Fatalf("the text to restore is %q", history.text)
	}

	h.app.closeLocalHistory(p)
	if history.diff != nil || p.diffs.find(tab.id) != nil || len(p.diffs.list) != 0 {
		t.Fatalf("closing the window kept its Diff page: %d Diff pages", len(p.diffs.list))
	}

	// Without auto-save the edit stays in the editor while the window is open.
	h.app.settings.DisableAutoSave = true
	h.app.openFile(p, path)
	h.await("the open file", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	data, _ := d.view.Text()
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(data)}, Text: "three\n"}}); err != nil {
		t.Fatal(err)
	}
	h.app.openLocalHistory(p, path)
	h.await("the snapshots again", func() bool { return !history.loading && len(history.entries) == 2 })
	tab = compared("the comparison with the unsaved text")
	if got := contents(tab); !slices.Contains(got, "three") || tab.differences() == 0 {
		t.Fatalf("the current side is not the editor's unsaved text: %q", got)
	}
	if disk, err := os.ReadFile(path); err != nil || strings.Contains(string(disk), "three") {
		t.Fatalf("the edit reached the disk (%q, %v), so the test cannot tell the editor's text from the file's", disk, err)
	}
	h.app.closeLocalHistory(p)
}

// localHistoryRenameButton returns the Rename action button inside the Local History modal.
// Both the label text field and the button carry words.Rename; the button sits to the right.
func localHistoryRenameButton(h *harness) gfx.Hit {
	h.t.Helper()
	hits := h.driver.Snapshot().Hits
	caption, captioned := uint16(0), false
	for _, hit := range hits {
		if hit.Label == h.app.text.Window.Minimize && !hit.IsLabel {
			caption, captioned = hit.Layer, true
			break
		}
	}
	var best gfx.Hit
	var found bool
	for _, hit := range hits {
		if captioned && hit.Layer == caption {
			continue
		}
		if hit.Label != h.app.text.History.Rename || hit.IsLabel || hit.Backdrop || hit.ID.IsZero() {
			continue
		}
		if !found || hit.Layer > best.Layer || (hit.Layer == best.Layer && hit.Bounds.X > best.Bounds.X) {
			best = hit
			found = true
		}
	}
	if !found {
		h.t.Fatalf("no Rename button control is shown")
	}
	return best
}

// stubHistoryKernel intercepts selected local history RPCs for deterministic gating and error tests.
type stubHistoryKernel struct {
	*testKernel
	mu             sync.Mutex
	entriesErr     error
	contentErr     error
	renameErr      error
	deleteErr      error
	entriesGate    <-chan struct{}
	entriesStarted func()
	contentGate    map[string]<-chan struct{}
	contentStarted map[string]func()
}

func (k *stubHistoryKernel) HistoryEntries(ctx context.Context, workspaceRoot, storageRoot, path string) ([]core.HistoryEntry, error) {
	k.mu.Lock()
	gate := k.entriesGate
	started := k.entriesStarted
	err := k.entriesErr
	k.mu.Unlock()
	if started != nil {
		started()
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return k.testKernel.HistoryEntries(ctx, workspaceRoot, storageRoot, path)
}

func (k *stubHistoryKernel) HistoryContent(ctx context.Context, storageRoot, contentPath string) (string, error) {
	k.mu.Lock()
	gate := k.contentGate[contentPath]
	started := k.contentStarted[contentPath]
	err := k.contentErr
	k.mu.Unlock()
	if started != nil {
		started()
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if err != nil {
		return "", err
	}
	return k.testKernel.HistoryContent(ctx, storageRoot, contentPath)
}

func (k *stubHistoryKernel) RenameHistory(ctx context.Context, storageRoot, path, id, label string) error {
	k.mu.Lock()
	err := k.renameErr
	k.mu.Unlock()
	if err != nil {
		return err
	}
	return k.testKernel.RenameHistory(ctx, storageRoot, path, id, label)
}

func (k *stubHistoryKernel) DeleteHistory(ctx context.Context, storageRoot, path, id string) error {
	k.mu.Lock()
	err := k.deleteErr
	k.mu.Unlock()
	if err != nil {
		return err
	}
	return k.testKernel.DeleteHistory(ctx, storageRoot, path, id)
}

func TestLocalHistoryRestoresIntoOpenEditorAsSingleUndoableEdit(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte("one\n"), after: []byte("two\n")}, historyByUser)
	h.settle()

	h.app.settings.DisableAutoSave = true
	h.app.openFile(p, path)
	h.await("the open editor", func() bool { return p.docs.byPath(path) != nil })
	d := p.docs.byPath(path)
	cur, _ := d.view.Text()
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: len(cur)}, Text: "three\n"}}); err != nil {
		t.Fatal(err)
	}

	history, words := &p.history, h.app.text.History
	h.app.openLocalHistory(p, path)
	h.await("the snapshots", func() bool { return !history.loading && len(history.entries) == 2 })
	h.app.selectLocalHistory(p, 1)
	h.await("the older snapshot ready", func() bool {
		return history.ready && history.diff != nil && history.diff.file != nil && !history.diff.loading
	})
	if history.text != "one\n" {
		t.Fatalf("selected snapshot text = %q, want %q", history.text, "one\n")
	}

	h.click(center(h.popupHit(words.Restore)))
	if history.open || history.diff != nil || len(p.diffs.list) != 0 {
		t.Fatalf("after Restore: open=%v diff=%v diffs=%d, want closed and diff released", history.open, history.diff, len(p.diffs.list))
	}
	data, _ := d.view.Text()
	if string(data) != "one\n" {
		t.Fatalf("restored editor text = %q, want %q", string(data), "one\n")
	}
	if !d.view.Undo() {
		t.Fatal("Undo() returned false after Restore")
	}
	data, _ = d.view.Text()
	if string(data) != "three\n" {
		t.Fatalf("editor text after single Undo = %q, want %q", string(data), "three\n")
	}

	actors := awaitHistoryActors(t, h, root, "a.txt", "restored", "three\n")
	if got := actors["three\n"]; got == nil || got.Kind != core.HistoryActorUser {
		t.Fatalf("restored pre-image snapshot actor = %+v, want user", got)
	}
}

func TestLocalHistoryRestoresDeletedFileInSingleFileMode(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "nested", "gone.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte("v1\n"), after: []byte("v2\n")}, historyByUser)
	h.settle()

	if err := os.RemoveAll(filepath.Join(root, "nested")); err != nil {
		t.Fatal(err)
	}

	history, words := &p.history, h.app.text.History
	h.app.openLocalHistory(p, path)
	h.await("deleted file snapshot ready", func() bool {
		return !history.loading && history.ready && history.diff != nil && history.diff.file != nil && !history.diff.loading
	})
	if !history.missing || history.failure != "" || history.text != "v2\n" {
		t.Fatalf("state missing=%v failure=%q text=%q, want missing=true empty failure and v2", history.missing, history.failure, history.text)
	}

	h.click(center(h.popupHit(words.Restore)))
	h.await("deleted file recreated and opened", func() bool {
		return !history.open && !history.busy && p.docs.byPath(path) != nil
	})
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	if string(disk) != "v2\n" {
		t.Fatalf("recreated file content = %q, want %q", string(disk), "v2\n")
	}
}

func TestLocalHistoryRenameLabelDeleteAndPersistsAcrossRestart(t *testing.T) {
	storeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(storeDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("v3\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(storeDir),
		Languages: []string{"zh-Hans"},
	})
	h.open(root)
	p := h.app.project
	h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte("v1\n"), after: []byte("v2\n")}, historyByUser)
	h.app.recordLocalHistory(p, path, "manual", historyTexts{after: []byte("v3\n")}, historyByUser)
	h.settle()

	history, words := &p.history, h.app.text.History
	h.app.openLocalHistory(p, path)
	h.await("three snapshots loaded", func() bool {
		return !history.loading && len(history.entries) == 3 && history.ready
	})

	h.app.selectLocalHistory(p, 1)
	h.await("middle snapshot selected", func() bool { return history.selected == 1 && history.ready })
	targetID := history.entries[1].ID

	history.label.SetText("Release cut")
	h.settle()
	h.click(center(localHistoryRenameButton(h).Bounds))
	h.await("renamed label applied", func() bool {
		return !history.busy && !history.loading && history.ready &&
			len(history.entries) == 3 &&
			history.selected >= 0 && history.selected < len(history.entries) &&
			history.entries[history.selected].Label == "Release cut"
	})
	if got := history.entries[history.selected]; got.ID != targetID || !strings.Contains(h.app.localHistorySide(got), "Release cut") {
		t.Fatalf("after rename: entry=%+v side=%q, want id=%q with Release cut", got, h.app.localHistorySide(got), targetID)
	}

	// Clearing the label keeps the selection and clears the stored label.
	history.label.SetText("")
	h.settle()
	h.click(center(localHistoryRenameButton(h).Bounds))
	h.await("cleared label applied", func() bool {
		return !history.busy && !history.loading && history.ready &&
			history.selected >= 0 && history.selected < len(history.entries) &&
			history.entries[history.selected].Label == ""
	})
	if history.entries[history.selected].ID != targetID {
		t.Fatalf("selection changed after clearing label: got %q, want %q", history.entries[history.selected].ID, targetID)
	}

	// Re-apply a label that must survive restart, then delete the oldest snapshot.
	history.label.SetText("Keep label")
	h.settle()
	h.click(center(localHistoryRenameButton(h).Bounds))
	h.await("Keep label persisted", func() bool {
		return !history.busy && !history.loading && history.ready &&
			history.selected >= 0 && history.selected < len(history.entries) &&
			history.entries[history.selected].Label == "Keep label"
	})

	h.app.selectLocalHistory(p, 2)
	h.await("oldest snapshot selected", func() bool { return history.selected == 2 && history.ready })
	deletedID := history.entries[2].ID
	h.click(center(h.popupHit(words.Delete)))
	h.await("snapshot deleted and list reloaded", func() bool {
		return !history.busy && !history.loading && history.ready && len(history.entries) == 2
	})
	if slices.ContainsFunc(history.entries, func(e core.HistoryEntry) bool { return e.ID == deletedID }) {
		t.Fatalf("deleted snapshot %q still present: %+v", deletedID, history.entries)
	}

	h.app.closeLocalHistory(p)
	h.app.closeProject()
	h.settle()

	// Reopen a fresh workbench against the same store directory to verify restart persistence.
	h2 := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(storeDir),
		Languages: []string{"zh-Hans"},
	})
	h2.open(root)
	p2 := h2.app.project
	h2.app.openLocalHistory(p2, path)
	h2.await("persisted snapshots loaded after restart", func() bool {
		return !p2.history.loading && len(p2.history.entries) == 2 && p2.history.ready
	})
	if slices.ContainsFunc(p2.history.entries, func(e core.HistoryEntry) bool { return e.ID == deletedID }) {
		t.Fatalf("deleted snapshot %q reappeared after restart", deletedID)
	}
	idx := slices.IndexFunc(p2.history.entries, func(e core.HistoryEntry) bool { return e.ID == targetID })
	if idx < 0 || p2.history.entries[idx].Label != "Keep label" {
		t.Fatalf("persisted entries = %+v, want %q with label Keep label", p2.history.entries, targetID)
	}
	h2.app.closeLocalHistory(p2)
}

func TestLocalHistoryRelocatesOnRenameAndIsolatesProjects(t *testing.T) {
	storeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(storeDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rootA := t.TempDir()
	rootB := t.TempDir()
	writeTreeFiles(t, rootA, "old.txt", "shared.txt")
	writeTreeFiles(t, rootB, "old.txt", "new.txt", "shared.txt")

	h := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(storeDir),
		Languages: []string{"zh-Hans"},
	})
	pA := h.openTree(t, rootA)
	oldPathA := filepath.Join(rootA, "old.txt")
	newPathA := filepath.Join(rootA, "new.txt")
	sharedPathA := filepath.Join(rootA, "shared.txt")
	if err := os.WriteFile(oldPathA, []byte("current-a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.recordLocalHistory(pA, oldPathA, "save", historyTexts{before: []byte("initial-a\n"), after: []byte("saved-a\n")}, historyByUser)
	h.app.recordLocalHistory(pA, sharedPathA, "save", historyTexts{before: []byte("shared-1\n"), after: []byte("shared-2\n")}, historyByUser)
	h.settle()

	h.app.commitTreeMove(pA, "old.txt", "new.txt")
	h.settleChain()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	kernel := h.app.kernel.(localHistoryKernel)
	storageA, ok := h.app.localHistoryDirectory(rootA)
	storageB, okB := h.app.localHistoryDirectory(rootB)
	if !ok || !okB || storageA == storageB {
		t.Fatalf("storage directories = %q (%v), %q (%v); want distinct valid dirs", storageA, ok, storageB, okB)
	}

	oldEntries, err := kernel.HistoryEntries(ctx, rootA, storageA, "old.txt")
	if err != nil || len(oldEntries) != 0 {
		t.Fatalf("old.txt entries after rename = %+v, err=%v; want empty", oldEntries, err)
	}
	newEntries, err := kernel.HistoryEntries(ctx, rootA, storageA, "new.txt")
	if err != nil || len(newEntries) < 2 {
		t.Fatalf("new.txt entries after rename = %+v, err=%v; want relocated snapshots", newEntries, err)
	}
	if !slices.ContainsFunc(newEntries, func(e core.HistoryEntry) bool { return e.Reason == "beforeRename" }) {
		t.Fatalf("new.txt missing beforeRename snapshot: %+v", newEntries)
	}
	if got, err := os.ReadFile(newPathA); err != nil || string(got) != "current-a\n" {
		t.Fatalf("renamed file %s = %q, err=%v", newPathA, string(got), err)
	}
	h.app.openLocalHistory(pA, newPathA)
	h.await("relocated snapshots opened on renamed path", func() bool {
		return !pA.history.loading && pA.history.ready && len(pA.history.entries) >= 2
	})
	h.app.closeLocalHistory(pA)
	sharedEntries, err := kernel.HistoryEntries(ctx, rootA, storageA, "shared.txt")
	if err != nil || len(sharedEntries) != 2 {
		t.Fatalf("project A shared.txt entries = %+v, err=%v; want 2", sharedEntries, err)
	}

	h.app.closeProject()
	h.settle()

	pB := h.openTree(t, rootB)
	for _, rel := range []string{"old.txt", "new.txt", "shared.txt"} {
		h.app.openLocalHistory(pB, filepath.Join(rootB, rel))
		h.await("project B empty history for "+rel, func() bool { return !pB.history.loading })
		if len(pB.history.entries) != 0 {
			t.Fatalf("project B %s saw snapshots from project A: %+v", rel, pB.history.entries)
		}
		h.app.closeLocalHistory(pB)
	}
}

func TestLocalHistoryModalEmptyStateToolbarModesStaleDropAndErrors(t *testing.T) {
	t.Run("empty-state", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		root := t.TempDir()
		path := filepath.Join(root, "empty.txt")
		if err := os.WriteFile(path, []byte("hello\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		words := h.app.text.History

		h.app.openLocalHistory(p, path)
		h.await("empty state loaded", func() bool { return !p.history.loading })
		if !h.shows(words.Empty) {
			t.Fatalf("empty message %q is not shown", words.Empty)
		}
		if !h.pageHit(words.Delete).Disabled {
			t.Fatal("Delete button must be disabled when there are no snapshots")
		}
		if !h.pageHit(words.Restore).Disabled {
			t.Fatal("Restore button must be disabled when there are no snapshots")
		}
		h.app.closeLocalHistory(p)
	})

	t.Run("toolbar-modes", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		root := t.TempDir()
		path := filepath.Join(root, "a.txt")
		if err := os.WriteFile(path, []byte("two\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte("one\n"), after: []byte("two\n")}, historyByUser)
		h.settle()

		h.app.openLocalHistory(p, path)
		h.await("snapshots ready", func() bool {
			return !p.history.loading && p.history.ready && p.history.diff != nil && p.history.diff.file != nil && !p.history.diff.loading
		})
		lang := h.app.language()
		initialTabWhole := p.diffs.whole
		initialWhole := p.history.diff.whole

		h.click(center(h.pageHit(i18n.Shared(lang, "git.diff.unified")).Bounds))
		if p.history.diff.split {
			t.Fatal("unified button did not switch local history diff to unified mode")
		}
		h.click(center(h.pageHit(i18n.Shared(lang, "git.diff.split")).Bounds))
		if !p.history.diff.split {
			t.Fatal("split button did not switch local history diff back to split mode")
		}
		h.click(center(h.pageHit(i18n.Shared(lang, "native.collapseUnchangedFragments")).Bounds))
		if p.history.diff.whole == initialWhole {
			t.Fatalf("collapse unchanged toggle left whole=%v unchanged", p.history.diff.whole)
		}
		if p.diffs.whole != initialTabWhole {
			t.Fatalf("local history toolbar mutated project diff tab whole=%v, want %v", p.diffs.whole, initialTabWhole)
		}
		h.app.closeLocalHistory(p)
	})

	t.Run("stale-content-and-entries-dropped", func(t *testing.T) {
		kernel := &stubHistoryKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		root := t.TempDir()
		path := filepath.Join(root, "a.txt")
		if err := os.WriteFile(path, []byte("two\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte("one\n"), after: []byte("two\n")}, historyByUser)
		h.settle()

		h.app.openLocalHistory(p, path)
		h.await("initial snapshot loaded", func() bool {
			return !p.history.loading && len(p.history.entries) == 2 && p.history.ready
		})
		newer, older := p.history.entries[0], p.history.entries[1]

		gate := make(chan struct{})
		var closeGate sync.Once
		defer closeGate.Do(func() { close(gate) })
		started := make(chan struct{})
		var markStarted sync.Once
		kernel.mu.Lock()
		kernel.contentGate = map[string]<-chan struct{}{older.ContentPath: gate}
		kernel.contentStarted = map[string]func(){older.ContentPath: func() { markStarted.Do(func() { close(started) }) }}
		kernel.mu.Unlock()

		h.app.selectLocalHistory(p, 1)
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-started:
			timer.Stop()
		case <-timer.C:
			t.Fatal("timed out waiting for gated HistoryContent to start")
		}

		// Switch back to the newer snapshot before the older read completes.
		h.app.selectLocalHistory(p, 0)
		h.await("newer snapshot reselected", func() bool {
			return p.history.selected == 0 && p.history.ready && p.history.textID == newer.ID && p.history.text == "two\n"
		})

		closeGate.Do(func() { close(gate) })
		h.settle()
		if p.history.selected != 0 || p.history.textID != newer.ID || p.history.text != "two\n" || p.history.failure != "" {
			t.Fatalf("late stale content overwrote active snapshot: selected=%d textID=%q text=%q failure=%q", p.history.selected, p.history.textID, p.history.text, p.history.failure)
		}

		// Closing the modal while HistoryEntries is in flight discards the late list response.
		entriesGate := make(chan struct{})
		var closeEntries sync.Once
		defer closeEntries.Do(func() { close(entriesGate) })
		entriesStarted := make(chan struct{})
		var markEntriesStarted sync.Once
		kernel.mu.Lock()
		kernel.entriesGate = entriesGate
		kernel.entriesStarted = func() { markEntriesStarted.Do(func() { close(entriesStarted) }) }
		kernel.mu.Unlock()

		h.app.openLocalHistory(p, path)
		timer2 := time.NewTimer(5 * time.Second)
		select {
		case <-entriesStarted:
			timer2.Stop()
		case <-timer2.C:
			t.Fatal("timed out waiting for gated HistoryEntries to start")
		}
		h.app.closeLocalHistory(p)
		closeEntries.Do(func() { close(entriesGate) })
		h.settle()
		if p.history.open || p.history.diff != nil || len(p.history.entries) != 0 {
			t.Fatalf("late entries response mutated closed modal: open=%v diff=%v entries=%d", p.history.open, p.history.diff, len(p.history.entries))
		}
	})

	t.Run("errors", func(t *testing.T) {
		kernel := &stubHistoryKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		root := t.TempDir()
		path := filepath.Join(root, "a.txt")
		if err := os.WriteFile(path, []byte("two\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		h.app.recordLocalHistory(p, path, "save", historyTexts{before: []byte("one\n"), after: []byte("two\n")}, historyByUser)
		h.settle()
		words := h.app.text.History

		// 1. HistoryEntries failure.
		kernel.mu.Lock()
		kernel.entriesErr = errors.New("entries unavailable")
		kernel.mu.Unlock()
		h.app.openLocalHistory(p, path)
		h.settle()
		if p.history.loading || !strings.Contains(p.history.failure, "entries unavailable") {
			t.Fatalf("entries error state: loading=%v failure=%q", p.history.loading, p.history.failure)
		}

		// 2. HistoryContent failure keeps Restore disabled and shows failure.
		kernel.mu.Lock()
		kernel.entriesErr = nil
		kernel.contentErr = errors.New("blob corrupt")
		kernel.mu.Unlock()
		h.app.openLocalHistory(p, path)
		h.await("content error surfaced", func() bool { return !p.history.loading && p.history.failure != "" })
		h.settle()
		if p.history.ready || !strings.Contains(p.history.failure, "blob corrupt") {
			t.Fatalf("content error state: ready=%v failure=%q", p.history.ready, p.history.failure)
		}
		if !h.pageHit(words.Restore).Disabled {
			t.Fatal("Restore must stay disabled when snapshot content failed to load")
		}

		// 3. RenameHistory and DeleteHistory failures clear busy and report error.
		kernel.mu.Lock()
		kernel.contentErr = nil
		kernel.renameErr = errors.New("rename failed")
		kernel.deleteErr = errors.New("delete failed")
		kernel.mu.Unlock()
		h.app.openLocalHistory(p, path)
		h.await("snapshots loaded for mutation errors", func() bool {
			return !p.history.loading && p.history.ready && len(p.history.entries) == 2
		})

		p.history.label.SetText("New name")
		h.settle()
		h.click(center(localHistoryRenameButton(h).Bounds))
		if p.history.busy || !strings.Contains(p.history.failure, "rename failed") || !p.history.open {
			t.Fatalf("rename error state: busy=%v open=%v failure=%q", p.history.busy, p.history.open, p.history.failure)
		}

		h.click(center(h.popupHit(words.Delete)))
		if p.history.busy || !strings.Contains(p.history.failure, "delete failed") || !p.history.open {
			t.Fatalf("delete error state: busy=%v open=%v failure=%q", p.history.busy, p.history.open, p.history.failure)
		}
		h.app.closeLocalHistory(p)
	})
}

func TestLocalHistoryErrorLogsStripFilesystemPaths(t *testing.T) {
	const secretSegment = "secret-local-history-path"
	root := filepath.Join(t.TempDir(), secretSegment)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(root, home+string(filepath.Separator)) {
			t.Fatalf("temp root %q unexpectedly sits inside $HOME %q", root, home)
		}
	}

	assertEventHidesPath := func(t *testing.T, logger *treeRecordingLog, wantEvent, wantOp string, wantMin int) {
		t.Helper()
		logger.mu.Lock()
		defer logger.mu.Unlock()
		count := 0
		for _, ev := range logger.events {
			if ev.Event != wantEvent || ev.Fields["operation"] != wantOp {
				continue
			}
			count++
			msg, _ := ev.Fields["error"].(string)
			if msg == "" {
				t.Fatalf("%s (%s) logged empty error field: %+v", wantEvent, wantOp, ev.Fields)
			}
			if strings.Contains(msg, secretSegment) || strings.Contains(msg, root) {
				t.Fatalf("%s (%s) error field leaked filesystem path: %q", wantEvent, wantOp, msg)
			}
		}
		if count < wantMin {
			t.Fatalf("logged %s (%s) count = %d, want >= %d", wantEvent, wantOp, count, wantMin)
		}
	}

	t.Run("compare-path-errors", func(t *testing.T) {
		kernel := &stubHistoryKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		targetPath := filepath.Join(root, "nested", "target.txt")
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(targetPath, []byte("v2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		h.app.recordLocalHistory(p, targetPath, "save", historyTexts{before: []byte("v1\n"), after: []byte("v2\n")}, historyByUser)
		h.settle()

		wantCompares := 1
		if runtime.GOOS != "windows" {
			// Replace nested/ with a regular file so readDocumentEncodedLimit hits *os.PathError (ENOTDIR).
			if err := os.RemoveAll(filepath.Dir(targetPath)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Dir(targetPath), []byte("blocker"), 0o600); err != nil {
				t.Fatal(err)
			}
			h.app.openLocalHistory(p, targetPath)
			h.await("compare side error surfaced", func() bool { return !p.history.loading && p.history.ready && p.history.failure != "" })
			if strings.Contains(p.history.failure, secretSegment) || strings.Contains(p.history.failure, targetPath) {
				t.Errorf("compare failure UI leaked path: %q", p.history.failure)
			}
			h.app.closeLocalHistory(p)
			wantCompares = 2
		}

		kernel.mu.Lock()
		kernel.contentErr = &os.PathError{Op: "open", Path: filepath.Join(root, "blob.json"), Err: os.ErrPermission}
		kernel.mu.Unlock()
		h.app.openLocalHistory(p, targetPath)
		h.await("compare content error surfaced", func() bool { return !p.history.loading && p.history.failure != "" })
		if strings.Contains(p.history.failure, secretSegment) || strings.Contains(p.history.failure, root) {
			t.Errorf("content failure UI leaked path: %q", p.history.failure)
		}
		h.app.closeLocalHistory(p)

		assertEventHidesPath(t, logger, operationFailedEvent, "local_history_compare", wantCompares)
	})

	t.Run("restore-deleted-mkdir-and-writefile-path-errors", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		gonePath := filepath.Join(root, "restoredir", "gone.txt")
		if err := os.MkdirAll(filepath.Dir(gonePath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(gonePath, []byte("restore me\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		h.app.recordLocalHistory(p, gonePath, "save", historyTexts{before: []byte("v0\n"), after: []byte("restore me\n")}, historyByUser)
		h.settle()

		if err := os.RemoveAll(filepath.Dir(gonePath)); err != nil {
			t.Fatal(err)
		}
		h.app.openLocalHistory(p, gonePath)
		h.await("deleted snapshot ready for restore", func() bool {
			return !p.history.loading && p.history.ready && p.history.missing
		})

		// 1. os.MkdirAll failure: place a regular file at the parent directory path.
		if err := os.WriteFile(filepath.Dir(gonePath), []byte("file blocks mkdir"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.restoreLocalHistory(p)
		h.await("restore mkdir error surfaced", func() bool { return !p.history.busy && p.history.failure != "" })
		if strings.Contains(p.history.failure, secretSegment) || strings.Contains(p.history.failure, gonePath) {
			t.Errorf("restore failure UI leaked path: %q", p.history.failure)
		}
		if len(h.app.notifications.list) == 0 || strings.Contains(h.app.notifications.list[0].text, secretSegment) {
			t.Errorf("restore error notification = %+v, must exist without leaking path", h.app.notifications.list)
		}

		// 2. os.WriteFile failure: place a directory at the target file path.
		if err := os.Remove(filepath.Dir(gonePath)); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(gonePath, 0o700); err != nil {
			t.Fatal(err)
		}
		h.app.restoreLocalHistory(p)
		h.await("restore writefile error surfaced", func() bool { return !p.history.busy && p.history.failure != "" })
		if strings.Contains(p.history.failure, secretSegment) || strings.Contains(p.history.failure, gonePath) {
			t.Errorf("restore write failure UI leaked path: %q", p.history.failure)
		}
		h.app.closeLocalHistory(p)

		assertEventHidesPath(t, logger, operationFailedEvent, "local_history_restore", 2)
	})

	t.Run("background-record-link-error", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		h.open(root)
		p := h.app.project
		h.app.localHistoryJob(p, func(context.Context, localHistoryKernel, string, string, core.HistoryPolicy) error {
			return &os.LinkError{
				Op:  "rename",
				Old: filepath.Join(root, "old.txt"),
				New: filepath.Join(root, "new.txt"),
				Err: os.ErrPermission,
			}
		})
		h.settle()

		assertEventHidesPath(t, logger, backgroundFailedEvent, "local_history_record", 1)
	})
}

func TestLocalHistoryDrawHandlesNilProjectSafely(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.drawLocalHistory(nil, nil)
	h.app.drawLocalHistoryCreate(nil, nil)
}
