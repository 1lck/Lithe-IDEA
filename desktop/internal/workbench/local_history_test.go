package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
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
