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
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type gatedPrepareCommitKernel struct {
	gitKernel
	mu           sync.Mutex
	calls        [][]core.GitCommitSelectionRepository
	err          error
	beforeCall   func()
	started      chan struct{}
	release      chan struct{}
	startedOnce  sync.Once
	onCallNotify func(ctx context.Context)
}

func (k *gatedPrepareCommitKernel) GitPrepareCommitSelection(ctx context.Context, repositories []core.GitCommitSelectionRepository) error {
	k.mu.Lock()
	cloned := make([]core.GitCommitSelectionRepository, len(repositories))
	for i, repo := range repositories {
		items := append([]core.GitCommitSelectionItem(nil), repo.Selected...)
		cloned[i] = core.GitCommitSelectionRepository{Root: repo.Root, Selected: items}
	}
	k.calls = append(k.calls, cloned)
	err := k.err
	before := k.beforeCall
	onNotify := k.onCallNotify
	k.mu.Unlock()

	if before != nil {
		before()
	}
	if onNotify != nil {
		onNotify(ctx)
	}
	if k.started != nil {
		k.startedOnce.Do(func() { close(k.started) })
	}
	if k.release != nil {
		select {
		case <-k.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err != nil {
		return err
	}
	return k.gitKernel.GitPrepareCommitSelection(ctx, repositories)
}

func countEventField(log *treeRecordingLog, event, key, want string) int {
	log.mu.Lock()
	defer log.mu.Unlock()
	n := 0
	for _, entry := range log.events {
		if entry.Event != event {
			continue
		}
		if key == "" || entry.Fields[key] == want {
			n++
		}
	}
	return n
}

func writeRepoFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCommitPrepareSelectionPreservesPartialStagedAndExcludesOtherFiles(t *testing.T) {
	dir := newTestRepository(t)
	writeRepoFile(t, dir, "selected.txt", "line1\nline2\n")
	writeRepoFile(t, dir, "other.txt", "base\n")
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-m", "seed")
	writeRepoFile(t, dir, "selected.txt", "staged-part\nline2\n")
	writeRepoFile(t, dir, "other.txt", "other-staged\n")
	gitRun(t, dir, "add", "selected.txt", "other.txt")
	writeRepoFile(t, dir, "selected.txt", "staged-part\nworktree-part\n")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })

	p := h.openCommit(dir)
	h.settleChain()
	beforeHead := gitRun(t, dir, "rev-parse", "HEAD")

	p.commit.editor.Insert("keep draft ")
	h.settle()

	h.rightClickAt(h.pageHit("selected.txt").Bounds)
	label := h.shared("vcs.commitFiles.commitFiles")
	if !h.hasPopupItem(label) {
		t.Fatalf("Commit menu missing %q: %v", label, h.topMenuItems())
	}
	h.popupClick(label)
	h.await("selection prepared and status reloaded", func() bool {
		return !p.commit.busy &&
			gitRun(t, dir, "diff", "--cached", "--name-only") == "selected.txt"
	})
	h.settleChain()

	if got := gitRun(t, dir, "show", ":selected.txt"); got != "staged-part\nline2" {
		t.Fatalf("index selected.txt = %q, want partial staged hunk", got)
	}
	if got := gitRun(t, dir, "diff", "--cached", "--name-only"); got != "selected.txt" {
		t.Fatalf("cached files = %q, want selected.txt only", got)
	}
	if got := gitRun(t, dir, "rev-parse", "HEAD"); got != beforeHead {
		t.Fatalf("Commit Files… created a commit: HEAD moved from %s to %s", beforeHead, got)
	}
	if n := countPerformed(log, "git.prepareCommitSelection"); n != 1 {
		t.Fatalf("git.prepareCommitSelection performed = %d, want 1", n)
	}
	if err := h.driver.Type("more"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := p.commit.message(); got != "keep draft more" && got != "morekeep draft" {
		t.Fatalf("commit message after focus = %q, want draft preserved with typed suffix", got)
	}
}

func TestCommitPrepareSelectionMultiSelectBatchAndChangeListRules(t *testing.T) {
	dir := newTwoChangeRepository(t)
	writeRepoFile(t, dir, "third.txt", "base\n")
	gitRun(t, dir, "add", "third.txt")
	gitRun(t, dir, "commit", "-m", "third")
	writeRepoFile(t, dir, "third.txt", "modified\n")
	gitRun(t, dir, "add", "other.txt")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.settleChain()

	// Multi-select changed.txt + third.txt in the same (default) list.
	h.clickNamed("changed.txt")
	h.app.clickChangeRow(p, changeNamed(t, p, "third.txt"), ui.Primary)
	h.settle()
	h.rightClickAt(h.pageHit("changed.txt").Bounds)
	label := h.shared("vcs.commitFiles.commitFiles")
	if !h.hasPopupItem(label) || popupMenuItemHit(t, h, label).Disabled {
		t.Fatalf("batch menu %q should be enabled for same-list selection: %v", label, h.topMenuItems())
	}
	h.popupClick(label)
	h.await("batch commit selection prepared", func() bool {
		return !p.commit.busy && gitRun(t, dir, "diff", "--cached", "--name-only") == "changed.txt\nthird.txt"
	})
	h.settleChain()

	// Create a second ChangeList containing third.txt, leaving changed.txt and other.txt in default.
	h.createChangeList(p, "Feature", changeNamed(t, p, "third.txt"))
	h.await("Feature list ready", func() bool { return p.lists.inUse() && p.listsReady() })

	// Cross-list multi-select must disable Commit Files….
	h.clickNamed("changed.txt")
	h.app.clickChangeRow(p, changeNamed(t, p, "third.txt"), ui.Primary)
	h.settle()
	h.rightClickAt(h.pageHit("changed.txt").Bounds)
	if !popupMenuItemHit(t, h, label).Disabled {
		t.Fatalf("cross-list batch menu %q must be disabled", label)
	}
	h.key(gfx.KeyEscape)

	// Selecting a file in the inactive list activates it and unstages the previously active list's staged files.
	if p.lists.activeID() == p.changeListOf(changeNamed(t, p, "third.txt")) {
		h.app.activateChangeList(p, changeListDefaultID)
		h.settleChain()
	}
	h.clickNamed("third.txt")
	h.rightClickAt(h.pageHit("third.txt").Bounds)
	h.popupClick(label)
	h.await("inactive list activated and prepared", func() bool {
		return !p.commit.busy &&
			p.lists.activeID() == p.changeListOf(changeNamed(t, p, "third.txt")) &&
			gitRun(t, dir, "diff", "--cached", "--name-only") == "third.txt"
	})
	h.settleChain()
}

func TestCommitPrepareSelectionDetectsChangeListDriftAfterPrepare(t *testing.T) {
	dir := newTwoChangeRepository(t)
	kernel := &gatedPrepareCommitKernel{
		gitKernel: gitKernel{Client: core.NewClient()},
		started:   make(chan struct{}),
		release:   make(chan struct{}),
	}
	h := newHarness(t, kernel)
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })

	p := h.openCommit(dir)
	h.settleChain()
	h.createChangeList(p, "Secondary", changeNamed(t, p, "other.txt"))
	h.await("secondary list created", func() bool { return p.lists.inUse() && p.listsReady() })
	h.app.activateChangeList(p, changeListDefaultID)
	h.settleChain()

	h.app.prepareCommitSelection(p, p.git.repositoryRoot(p.root), []core.GitChange{changeNamed(t, p, "changed.txt")}, false, surfaceContextMenu)
	select {
	case <-kernel.started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for GitPrepareCommitSelection to start")
	}
	// Simulate concurrent ChangeList ownership drift before the Core reply returns.
	p.lists.state.ActiveID = p.changeListOf(changeNamed(t, p, "other.txt"))
	close(kernel.release)

	h.await("drift handled and busy cleared", func() bool {
		return !p.commit.busy && h.app.notice == h.shared("vcs.commitFiles.stagingChanged")
	})
	if n := countEventField(log, "app.notification.operation_rejected", "reason", "selection_changed"); n != 1 {
		t.Fatalf("operation_rejected selection_changed count = %d, want 1", n)
	}
}

func TestCommitPrepareSelectionMultiRepoExcludesOtherRepositories(t *testing.T) {
	root := fileMenuDiffTestRoot(t)
	a, b := filepath.Join(root, "A"), filepath.Join(root, "B")
	fileMenuDiffRepository(t, a, "same.txt", "a.txt")
	fileMenuDiffRepository(t, b, "same.txt", "b.txt")
	gitRun(t, a, "add", "same.txt")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(root)
	h.click(center(h.button(itemCommit)))

	row := func(repo string) gfx.Rect {
		t.Helper()
		var result gfx.Rect
		h.await("Commit row for "+repo+"/same.txt", func() bool {
			header, ok := h.findPageHit(repo)
			if !ok {
				return false
			}
			result = gfx.Rect{}
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Label == "same.txt" && !hit.IsLabel && !hit.Offscreen && hit.Role != gfx.RoleTab &&
					hit.Bounds.Y > header.Bounds.Y && (result.Width == 0 || hit.Bounds.Y < result.Y) {
					result = hit.Bounds
				}
			}
			return result.Width > 0
		})
		return result
	}

	h.rightClickAt(row("B"))
	label := h.shared("vcs.commitFiles.commitFiles")
	if !h.hasPopupItem(label) {
		t.Fatalf("nested repo menu missing %q: %v", label, h.topMenuItems())
	}
	h.popupClick(label)
	h.await("B staged and A unstaged", func() bool {
		return !p.commit.busy &&
			gitRun(t, b, "diff", "--cached", "--name-only") == "same.txt" &&
			gitRun(t, a, "diff", "--cached", "--name-only") == ""
	})
	h.settleChain()
}

func TestCommitPrepareSelectionWorktreeFocusesWorktreeCommit(t *testing.T) {
	dir, linked := newWorktreeRepository(t)
	writeRepoFile(t, linked, "other.txt", "staged\n")
	writeRepoFile(t, linked, "a_pick.txt", "base\n")
	gitRun(t, linked, "add", ".")
	gitRun(t, linked, "commit", "-m", "wt-seed")
	writeRepoFile(t, linked, "other.txt", "staged-change\n")
	writeRepoFile(t, linked, "a_pick.txt", "pick-change\n")
	gitRun(t, linked, "add", "other.txt")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	w := h.openWorktrees(t, dir)
	p := h.app.project
	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.Changes)
	h.awaitWorktreeChanges("linked worktree changes", linked, func(changes []core.GitChange) bool {
		return len(changes) == 2
	})
	h.settle()

	h.rightClickAt(h.pageHit("a_pick.txt").Bounds)
	label := h.shared("vcs.commitFiles.commitFiles")
	if !h.hasPopupItem(label) {
		t.Fatalf("worktree menu missing %q: %v", label, h.topMenuItems())
	}
	h.popupClick(label)
	h.await("linked worktree selection prepared", func() bool {
		target := p.worktreeCommit(linked)
		entry := w.changes[linked]
		return !target.state.busy && entry != nil && !entry.busy &&
			gitRun(t, linked, "diff", "--cached", "--name-only") == "a_pick.txt"
	})
	h.settle()

	if err := h.driver.Type("worktree draft"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := p.worktreeCommit(linked).state.message(); got != "worktree draft" {
		t.Fatalf("worktree commit message = %q, want %q", got, "worktree draft")
	}
}

func TestCommitPrepareSelectionStaleFailureBusyAndCancel(t *testing.T) {
	t.Run("stale", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &gatedPrepareCommitKernel{
			gitKernel: gitKernel{Client: core.NewClient()},
			err:       &core.Error{Command: "git.prepareCommitSelection", Code: core.CodeInvalidRequest, Message: core.GitCommitSelectionStaleMessage},
		}
		h := newHarness(t, kernel)
		log := &treeRecordingLog{}
		h.app.logSink = log
		t.Cleanup(func() { h.app.logSink = nil })

		p := h.openCommit(dir)
		h.settleChain()
		h.app.prepareCommitSelection(p, p.git.repositoryRoot(p.root), []core.GitChange{changeNamed(t, p, "changed.txt")}, false, surfaceContextMenu)
		h.await("stale handled", func() bool {
			return !p.commit.busy && h.app.notice == h.shared("vcs.commitFiles.stagingChanged")
		})
		if n := countEventField(log, "app.notification.operation_rejected", "reason", "selection_stale"); n != 1 {
			t.Fatalf("operation_rejected selection_stale count = %d, want 1", n)
		}
	})

	t.Run("process failure", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &gatedPrepareCommitKernel{
			gitKernel: gitKernel{Client: core.NewClient()},
			err:       &core.Error{Command: "git.prepareCommitSelection", Code: core.CodeProcessFailed, Message: "index locked"},
		}
		h := newHarness(t, kernel)
		log := &treeRecordingLog{}
		h.app.logSink = log
		t.Cleanup(func() { h.app.logSink = nil })

		p := h.openCommit(dir)
		h.settleChain()
		h.app.prepareCommitSelection(p, p.git.repositoryRoot(p.root), []core.GitChange{changeNamed(t, p, "changed.txt")}, false, surfaceContextMenu)
		h.await("process failure handled", func() bool {
			return !p.commit.busy && countEventField(log, "app.notification.operation_failed", "operation", "git_prepare_commit_selection") == 1
		})
	})

	t.Run("busy guard", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &gatedPrepareCommitKernel{
			gitKernel: gitKernel{Client: core.NewClient()},
			started:   make(chan struct{}),
			release:   make(chan struct{}),
		}
		h := newHarness(t, kernel)
		p := h.openCommit(dir)
		h.settleChain()
		h.app.prepareCommitSelection(p, p.git.repositoryRoot(p.root), []core.GitChange{changeNamed(t, p, "changed.txt")}, false, surfaceContextMenu)
		select {
		case <-kernel.started:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for prepare start")
		}
		h.app.invalidator.Invalidate()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		pt := center(h.pageHit("changed.txt").Bounds)
		if err := h.driver.ClickButton(pt.X, pt.Y, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		label := h.shared("vcs.commitFiles.commitFiles")
		if !popupMenuItemHit(t, h, label).Disabled {
			t.Fatalf("%q should be disabled while busy", label)
		}
		h.key(gfx.KeyEscape)
		close(kernel.release)
		h.await("busy cleared", func() bool { return !p.commit.busy })
		h.settleChain()
	})

	t.Run("cancel on context cancel", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &gatedPrepareCommitKernel{
			gitKernel: gitKernel{Client: core.NewClient()},
			started:   make(chan struct{}),
			release:   make(chan struct{}),
		}
		h := newHarness(t, kernel)
		log := &treeRecordingLog{}
		h.app.logSink = log
		t.Cleanup(func() { h.app.logSink = nil })

		p := h.openCommit(dir)
		h.settleChain()
		h.app.prepareCommitSelection(p, p.git.repositoryRoot(p.root), []core.GitChange{changeNamed(t, p, "changed.txt")}, false, surfaceContextMenu)
		select {
		case <-kernel.started:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for prepare start")
		}
		p.cancel()
		h.await("cancelled prepare finished", func() bool { return !p.commit.busy })
		if n := countEventField(log, "app.notification.operation_failed", "operation", "git_prepare_commit_selection"); n != 0 {
			t.Fatalf("unexpected operation_failed after cancel: %d", n)
		}
		log.mu.Lock()
		got := slices.Clone(log.events)
		log.mu.Unlock()
		for _, ev := range got {
			if ev.Level == core.LevelError {
				t.Fatalf("unexpected error event after cancel: %+v", ev)
			}
		}
	})

	t.Run("drop on project close", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &gatedPrepareCommitKernel{
			gitKernel: gitKernel{Client: core.NewClient()},
			started:   make(chan struct{}),
			release:   make(chan struct{}),
		}
		h := newHarness(t, kernel)
		log := &treeRecordingLog{}
		h.app.logSink = log
		t.Cleanup(func() { h.app.logSink = nil })

		p := h.openCommit(dir)
		h.settleChain()
		h.app.prepareCommitSelection(p, p.git.repositoryRoot(p.root), []core.GitChange{changeNamed(t, p, "changed.txt")}, false, surfaceContextMenu)
		select {
		case <-kernel.started:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for prepare start")
		}
		h.app.project = nil
		close(kernel.release)
		h.app.wait()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if n := countEventField(log, "app.notification.operation_failed", "operation", "git_prepare_commit_selection"); n != 0 {
			t.Fatalf("unexpected operation_failed after close: %d", n)
		}
		log.mu.Lock()
		got := slices.Clone(log.events)
		log.mu.Unlock()
		for _, ev := range got {
			if ev.Level == core.LevelError {
				t.Fatalf("unexpected error event after close: %+v", ev)
			}
		}
	})
}
