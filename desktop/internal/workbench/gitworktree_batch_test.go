package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestWorktreeBatchRemoval(t *testing.T) {
	dir, parent := newTestRepository(t), t.TempDir()
	names := []string{"a-clean", "b-dirty", "c-locked", "d-clean", "aa-other", "f-changed"}
	for _, name := range names {
		gitRun(t, dir, "worktree", "add", "-b", name, filepath.Join(parent, name))
	}
	gitRun(t, dir, "worktree", "lock", filepath.Join(parent, "c-locked"))
	draft := filepath.Join(parent, "b-dirty", "draft.txt")
	if err := os.WriteFile(draft, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	text := &h.app.text.Worktrees
	action := h.shared("desktop.worktree.batchRemove")
	h.sendClick(center(h.worktreeRow("a-clean")))
	h.settleChain()
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.clickWorktreeRowsWith(primaryKey(), "aa-other")
	h.clickNamed(action)
	if w.dialog != worktreeDialogBatchRemove || w.batch == nil || len(w.batch.targets) != 6 || w.batch.count != 4 {
		t.Fatalf("wrong review: %+v", w.batch)
	}
	h.clickNamed(text.Cancel)
	h.settleChain()
	if w.busy || w.batch != nil || w.dialog != worktreeDialogNone {
		t.Fatal("cancel did not dismiss the review")
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(parent, name)); err != nil {
			t.Fatal(err)
		}
	}
	h.rightClickAt(h.worktreeRow("a-clean"))
	h.click(center(h.popupHit(action)))
	h.settleChain()
	if w.dialog != worktreeDialogBatchRemove {
		t.Fatal("missing batch menu review")
	}
	// The reviewed folder is now a different checkout. It must survive confirmation.
	gitRun(t, filepath.Join(parent, "f-changed"), "checkout", "-b", "replacement")
	h.clickNamed(text.RemoveButton)
	h.awaitWorktreeWrite("batch removal", w, func() bool { return len(w.list) == 5 })
	if w.dialog != worktreeDialogBatchResult || w.batch == nil || w.batch.removed != 2 {
		t.Fatalf("wrong partial result: %+v", w.batch)
	}
	for _, name := range names {
		_, err := os.Stat(filepath.Join(parent, name))
		if name == "a-clean" || name == "d-clean" {
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s not removed: %v", name, err)
			}
			gitRun(t, dir, "rev-parse", "--verify", "refs/heads/"+name)
		} else if err != nil {
			t.Fatalf("%s lost: %v", name, err)
		}
	}
	if data, err := os.ReadFile(draft); err != nil || string(data) != "keep" {
		t.Fatalf("lost local changes: %q %v", data, err)
	}
	h.clickNamed(h.shared("desktop.worktree.batchDone"))
	h.settleChain()
	if w.dialog != worktreeDialogNone || w.batch != nil {
		t.Fatal("batch result retained after close")
	}
}
