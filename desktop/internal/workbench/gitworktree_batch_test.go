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

func TestWorktreeBatchRemovalSingularPrompt(t *testing.T) {
	for _, tc := range []struct {
		name      string
		lang      string
		wantOne   string
		forbidOne string
		wantTwo   string
		wantTitle string
	}{
		{
			name:      "en-US",
			lang:      "en-US",
			wantOne:   "Remove 1 checkout directory? Branches are kept. Protected worktrees and those with local changes will not be force-removed.",
			forbidOne: "Remove 1 checkout directories?",
			wantTwo:   "Remove 2 checkout directories? Branches are kept. Protected worktrees and those with local changes will not be force-removed.",
			wantTitle: "2 worktrees selected",
		},
		{
			name:      "zh-Hans",
			lang:      "zh-Hans",
			wantOne:   "确认删除 1 个工作树目录？保留对应分支，跳过受保护的工作树，不强制删除有本地修改的目录。",
			wantTwo:   "确认删除 2 个工作树目录？保留对应分支，跳过受保护的工作树，不强制删除有本地修改的目录。",
			wantTitle: "已选择 2 个工作树",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, parent := newTestRepository(t), t.TempDir()
			for _, name := range []string{"a-clean", "b-clean"} {
				gitRun(t, dir, "worktree", "add", "-b", name, filepath.Join(parent, name))
			}
			h := newHarnessWithLanguages(t, gitKernel{core.NewClient()}, []string{tc.lang})
			w := h.openWorktrees(t, dir)
			text := &h.app.text.Worktrees
			action := h.shared("desktop.worktree.batchRemove")

			// Select the primary protected checkout plus one clean linked checkout -> 2 selected, 1 removable.
			h.sendClick(center(h.worktreeRow("a-clean")))
			h.settleChain()
			h.clickWorktreeRowsWith(primaryKey(), filepath.Base(dir))
			if !h.shows(tc.wantTitle) {
				t.Fatalf("details summary missing %q", tc.wantTitle)
			}
			h.clickNamed(action)
			h.settleChain()
			if w.dialog != worktreeDialogBatchRemove || w.batch == nil || len(w.batch.targets) != 2 || w.batch.count != 1 {
				t.Fatalf("unexpected singular batch review: dialog=%v batch=%+v", w.dialog, w.batch)
			}
			if !h.showsWrapped(tc.wantOne) {
				t.Fatalf("singular prompt %q not shown", tc.wantOne)
			}
			if tc.forbidOne != "" && h.showsWrapped(tc.forbidOne) {
				t.Fatalf("unexpected plural prompt %q shown for 1 removable worktree", tc.forbidOne)
			}
			h.clickNamed(text.Cancel)
			h.settleChain()

			// Select two removable linked worktrees -> plural prompt with count = 2.
			h.sendClick(center(h.worktreeRow("a-clean")))
			h.settleChain()
			h.clickWorktreeRowsWith(primaryKey(), "b-clean")
			h.clickNamed(action)
			h.settleChain()
			if w.dialog != worktreeDialogBatchRemove || w.batch == nil || len(w.batch.targets) != 2 || w.batch.count != 2 {
				t.Fatalf("unexpected plural batch review: dialog=%v batch=%+v", w.dialog, w.batch)
			}
			if !h.showsWrapped(tc.wantTwo) {
				t.Fatalf("plural prompt %q not shown", tc.wantTwo)
			}
		})
	}
}
