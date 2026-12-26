package workbench

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

const rollbackDiffPath = "f.txt"

// The write hook runs after the real restore, before the window can read the
// status. The read hook only replaces the matching checkout's post-restore read.
type rollbackDiffKernel struct {
	gitKernel
	afterRestore func(context.Context, string) error
	statusRoot   string
	readStatus   func(context.Context, string) (core.GitStatus, error)
	restored     atomic.Bool
	statusReads  atomic.Int32
	blockReads   atomic.Int32
	failPath     string
}

func (k *rollbackDiffKernel) GitRunRollbackStep(ctx context.Context, root string, step core.GitRollbackStep) error {
	if k.failPath != "" && slices.Contains(step.Paths, k.failPath) {
		return errors.New("test rollback step failed")
	}
	if err := k.gitKernel.GitRunRollbackStep(ctx, root, step); err != nil {
		return err
	}
	if k.afterRestore != nil {
		if err := k.afterRestore(ctx, root); err != nil {
			return err
		}
	}
	k.restored.Store(true)
	return nil
}

func (k *rollbackDiffKernel) gitStatus(ctx context.Context, root string, read func(context.Context, string) (core.GitStatus, error)) (core.GitStatus, error) {
	if root == k.statusRoot && k.restored.Load() {
		k.statusReads.Add(1)
		if k.readStatus != nil {
			return k.readStatus(ctx, root)
		}
	}
	return read(ctx, root)
}

func (k *rollbackDiffKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	return k.gitStatus(ctx, root, k.gitKernel.GitStatus)
}

func (k *rollbackDiffKernel) GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error) {
	return k.gitStatus(ctx, root, k.gitKernel.GitStatusWithIgnored)
}

func (k *rollbackDiffKernel) PlanDiffBlocks(ctx context.Context, target core.DiffBlockTarget) (core.DiffBlockPlan, error) {
	if k.restored.Load() {
		k.blockReads.Add(1)
	}
	return k.gitKernel.PlanDiffBlocks(ctx, target)
}

func newFileMenuRollbackRepository(t *testing.T) (root, alias string) {
	t.Helper()
	parent := fileMenuDiffTestRoot(t)
	root, alias = filepath.Join(parent, "real"), filepath.Join(parent, "project-link")
	fileMenuDiffRepository(t, root, rollbackDiffPath)
	fileMenuDiffLink(t, root, alias)
	return root, alias
}

func openFileMenuRollbackDiff(t *testing.T, h *harness, root, alias string) (*project, *diffTab) {
	t.Helper()
	p := h.openTree(t, alias)
	fileMenuDiffClick(h, h.treeRowHit(rollbackDiffPath).Bounds)
	d := fileMenuDiffReady(h, p, rollbackDiffPath)
	if d.target().Root != root || p.git.repositoryRoot(p.root) != alias || d.differences() != 1 {
		t.Fatalf("Diff root %q, status root %q, differences %d; want real root, alias and one difference",
			d.target().Root, p.git.repositoryRoot(p.root), d.differences())
	}
	return p, d
}

func confirmFileMenuRollback(t *testing.T, h *harness, p *project, d *diffTab) {
	t.Helper()
	if !p.review.rollback.open {
		t.Fatal("expected a whole-file rollback confirmation")
	}
	gen := d.gen
	h.clickShared("git.rollback.confirm")
	h.settleUntil("the original Diff to reload after rollback", func() bool {
		return !p.review.rollback.open && d.gen > gen && !d.loading
	})
	h.settle()
	if p.selectedDiff(p.docs.group) != d || len(p.diffs.list) != 1 {
		t.Fatal("rollback replaced the original Diff")
	}
	t.Logf("Diff %d generation %d -> %d; differences=%d; error=%q", d.id, gen, d.gen, d.differences(), d.err)
}

func openFileMenuRollback(h *harness) {
	h.t.Helper()
	h.rightClickAt(h.treeRowHit(rollbackDiffPath).Bounds)
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("git.rollback"))
}

func expectFileMenuRollbackIndex(t *testing.T, root, want string) {
	t.Helper()
	if got := gitRun(t, root, "rev-parse", ":"+rollbackDiffPath); got != want {
		t.Fatalf("index object for %s = %s, want %s", rollbackDiffPath, got, want)
	}
}

func expectFileMenuRollbackPlanError(t *testing.T, h *harness, d *diffTab, err error) {
	t.Helper()
	want := i18n.SharedFormat(h.app.language(), "git.diff.getFileDiffFailed", map[string]string{
		"file": rollbackDiffPath, "error": reviewReason(err),
	})
	if d.err != want || !h.showsWrapped(want) || h.shows(h.shared("git.diff.noDifferences")) {
		t.Errorf("Diff error = %q, want the normal failure %q in the original tab", d.err, want)
	}
}

func checkFileMenuDiffRollbackIndexWrite(t *testing.T, h *harness, mode string, capture func(string)) {
	t.Helper()
	root, alias := newFileMenuRollbackRepository(t)
	blob := gitRun(t, root, "hash-object", "-w", rollbackDiffPath)
	args := []string{"update-index", "--cacheinfo", "100644," + blob + "," + rollbackDiffPath}
	disk, wantStatus, wantDifferences := "before f.txt\n", "MM f.txt", 1
	switch mode {
	case "remove":
		args = []string{"rm", "--cached", "--", rollbackDiffPath}
		wantStatus, wantDifferences = "D  f.txt\n?? f.txt", 0
	case "both":
		gitRun(t, root, "add", "--", rollbackDiffPath)
		tree := gitRun(t, root, "write-tree")
		gitRun(t, root, "restore", "--staged", "--", rollbackDiffPath)
		args = []string{"restore", "--source=" + tree, "--staged", "--worktree", "--", rollbackDiffPath}
		disk, wantStatus = "after f.txt\n", "M  f.txt"
	}
	k := h.app.kernel.(*rollbackDiffKernel)
	k.statusRoot = alias
	k.afterRestore = func(ctx context.Context, root string) error {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("external Git write: %w\n%s", err, output)
		}
		return nil
	}
	p, d := openFileMenuRollbackDiff(t, h, root, alias)
	capture("before-rollback")
	openFileMenuRollback(h)
	confirmFileMenuRollback(t, h, p, d)
	capture("after-rollback")

	expectTreeFileBytes(t, root, rollbackDiffPath, disk)
	if mode == "remove" {
		if got := gitRun(t, root, "ls-files", "--stage", "--", rollbackDiffPath); got != "" {
			t.Fatalf("index still tracks the file: %q", got)
		}
	} else {
		expectFileMenuRollbackIndex(t, root, blob)
	}
	got := gitRun(t, root, "status", "--short", "--", rollbackDiffPath)
	if got != wantStatus {
		t.Fatalf("status = %q, want %q", got, wantStatus)
	}
	t.Logf("status %q, disk %q, status reads at the project alias %d, block reads %d",
		got, disk, k.statusReads.Load(), k.blockReads.Load())
	if k.statusReads.Load() == 0 || k.blockReads.Load() == 0 {
		t.Error("the original Diff skipped the normal read despite a changed status")
	}
	expectFileMenuRollbackNormalRead(t, h, d, k.Client, wantDifferences)
	if mode == "both" && (d.after == nil || !strings.Contains(d.after.view.TextSnapshot().String(), strings.TrimSpace(disk))) {
		t.Error("the original Diff did not show the new working-copy text")
	}
}

func TestFileGitMenuDiffRollbackIndexWrite(t *testing.T) {
	for _, mode := range []string{"replace", "remove", "both"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t, &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}})
			checkFileMenuDiffRollbackIndexWrite(t, h, mode, func(string) {})
		})
	}
}

func TestFileGitMenuDiffRollbackWorktreeWrite(t *testing.T) {
	root, alias := newFileMenuRollbackRepository(t)
	const external = "external working copy edit\n"
	k := &rollbackDiffKernel{
		gitKernel: gitKernel{Client: core.NewClient()},
		afterRestore: func(_ context.Context, root string) error {
			return os.WriteFile(filepath.Join(root, rollbackDiffPath), []byte(external), 0o600)
		},
	}
	h := newHarness(t, k)
	p, d := openFileMenuRollbackDiff(t, h, root, alias)
	openFileMenuRollback(h)
	confirmFileMenuRollback(t, h, p, d)
	expectTreeFileBytes(t, root, rollbackDiffPath, external)
	expectFileMenuRollbackIndex(t, root, gitRun(t, root, "rev-parse", "HEAD:"+rollbackDiffPath))
	if d.err != "" || d.differences() != 1 || d.after == nil || !strings.Contains(d.after.view.TextSnapshot().String(), strings.TrimSuffix(external, "\n")) {
		t.Errorf("original Diff did not display working-copy text %q: differences=%d, error=%q", external, d.differences(), d.err)
	}
}

func TestFileGitMenuDiffRollbackClean(t *testing.T) {
	for _, mode := range []string{"unstaged", "staged"} {
		t.Run(mode, func(t *testing.T) {
			root, alias := newFileMenuRollbackRepository(t)
			if mode == "staged" {
				gitRun(t, root, "add", "--", rollbackDiffPath)
			}
			h := newHarness(t, &gitKernel{Client: core.NewClient()})
			p, d := openFileMenuRollbackDiff(t, h, root, alias)
			if d.staged != (mode == "staged") {
				t.Fatalf("initial Diff staged = %v, want %s", d.staged, mode)
			}
			openFileMenuRollback(h)
			confirmFileMenuRollback(t, h, p, d)
			expectTreeFileBytes(t, root, rollbackDiffPath, "before f.txt\n")
			expectFileMenuRollbackIndex(t, root, gitRun(t, root, "rev-parse", "HEAD:"+rollbackDiffPath))
			if d.err != "" || d.differences() != 0 || !h.shows(h.shared("git.diff.noDifferences")) {
				t.Error("original Diff did not display a clean rollback")
			}
		})
	}
}

func TestFileGitMenuDiffRollbackPartialFailure(t *testing.T) {
	root, alias := newFileMenuRollbackRepository(t)
	const added, addedText = "added.txt", "keep this addition\n"
	if err := os.WriteFile(filepath.Join(root, added), []byte(addedText), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "--", added)
	blob := gitRun(t, root, "rev-parse", ":"+added)
	k := &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}, failPath: added}
	h := newHarness(t, k)
	p, d := openFileMenuRollbackDiff(t, h, root, alias)
	// Core plans a restore for f.txt followed by a separate unstage for added.txt.
	h.app.openRollback(p, []core.GitChange{changeNamed(t, p, rollbackDiffPath), changeNamed(t, p, added)})
	h.redraw()
	confirmFileMenuRollback(t, h, p, d)
	if !h.shows("test rollback step failed") {
		t.Error("rollback failure was not displayed")
	}
	expectTreeFileBytes(t, root, rollbackDiffPath, "before f.txt\n")
	expectFileMenuRollbackIndex(t, root, gitRun(t, root, "rev-parse", "HEAD:"+rollbackDiffPath))
	expectTreeFileBytes(t, root, added, addedText)
	if got := gitRun(t, root, "rev-parse", ":"+added); got != blob {
		t.Errorf("failed step changed the staged addition from %s to %s", blob, got)
	}
	expectFileMenuRollbackNormalRead(t, h, d, k.Client, 0)
}

func TestFileGitMenuDiffRollbackNeedsVerifiedStatus(t *testing.T) {
	for _, mode := range []string{"read-error", "no-repository", "incomplete", "other-checkout"} {
		t.Run(mode, func(t *testing.T) {
			root, alias := newFileMenuRollbackRepository(t)
			var answer core.GitStatus
			var err error
			switch mode {
			case "read-error":
				err = errors.New("test status read failed")
			case "no-repository":
				answer.Changes = []core.GitChange{}
			case "incomplete":
				answer.RepositoryRoot, answer.Branch = ".", "main"
			case "other-checkout":
				answer = core.GitStatus{RepositoryRoot: t.TempDir(), Branch: "main", Changes: []core.GitChange{}}
			}
			k := &rollbackDiffKernel{
				gitKernel:  gitKernel{Client: core.NewClient()},
				statusRoot: alias,
				readStatus: func(context.Context, string) (core.GitStatus, error) {
					return answer, err
				},
			}
			h := newHarness(t, k)
			p, d := openFileMenuRollbackDiff(t, h, root, alias)
			openFileMenuRollback(h)
			confirmFileMenuRollback(t, h, p, d)
			if k.statusReads.Load() == 0 || k.blockReads.Load() == 0 {
				t.Error("an unverified status did not fall through to the normal Diff read")
			}
			if err != nil && !h.shows(err.Error()) {
				t.Error("the status failure was not displayed")
			}
			expectTreeFileBytes(t, root, rollbackDiffPath, "before f.txt\n")
			expectFileMenuRollbackIndex(t, root, gitRun(t, root, "rev-parse", "HEAD:"+rollbackDiffPath))
			expectFileMenuRollbackNormalRead(t, h, d, k.Client, 0)
		})
	}
}

func TestFileGitMenuDiffRollbackSharesStatusAcrossTabs(t *testing.T) {
	root, alias := newFileMenuRollbackRepository(t)
	const other = "other.txt"
	if err := os.WriteFile(filepath.Join(root, other), []byte("before other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "--", other)
	gitRun(t, root, "commit", "-m", "track other.txt")
	if err := os.WriteFile(filepath.Join(root, other), []byte("after other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k := &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}, statusRoot: alias}
	h := newHarness(t, k)
	p, first := openFileMenuRollbackDiff(t, h, root, alias)
	fileMenuDiffClick(h, h.treeRowHit(other).Bounds)
	second := fileMenuDiffReady(h, p, other)
	// Measure the explicit refresh independently of file watcher notifications.
	h.app.closeGitObservation(p)
	h.settle()
	firstGen, secondGen := first.gen, second.gen
	h.app.openRollback(p, []core.GitChange{changeNamed(t, p, rollbackDiffPath), changeNamed(t, p, other)})
	h.redraw()
	h.clickShared("git.rollback.confirm")
	h.settleUntil("both original tabs refreshed", func() bool {
		return !p.review.rollback.open && first.gen > firstGen && second.gen > secondGen && !first.loading && !second.loading
	})
	h.settle()

	if k.statusReads.Load() != 1 || k.blockReads.Load() != 0 {
		t.Errorf("two clean tabs used %d status and %d block reads", k.statusReads.Load(), k.blockReads.Load())
	}
	if p.diffs.find(first.id) != first || p.selectedDiff(p.docs.group) != second || len(p.diffs.list) != 2 ||
		first.err != "" || second.err != "" || first.differences() != 0 || second.differences() != 0 {
		t.Error("rollback did not clear both original Diff tabs")
	}
	expectTreeFileBytes(t, root, rollbackDiffPath, "before f.txt\n")
	expectTreeFileBytes(t, root, other, "before other\n")
	if got := gitRun(t, root, "status", "--short"); got != "" {
		t.Errorf("status after both restores = %q, want clean", got)
	}
}

func TestRestoredDiffPathsUseCompleteStatusEntries(t *testing.T) {
	restored := []core.GitChange{
		{Path: "gone.txt"}, {Path: "new.txt"}, {Path: "old.txt"}, {Path: "scratch.txt"}, {Path: "loose"},
		{Path: "loose/deep/file.txt"}, {Path: "loosely/file.txt"}, {Path: "keep.txt"},
	}
	changes := []core.GitChange{
		{Path: "gone.txt", Status: "D ", Staged: true},
		{Path: "new.txt", OriginalPath: "old.txt", Status: "R ", Staged: true},
		{Path: "scratch.txt", Status: "??", Untracked: true},
		{Path: "loose/", Status: "??", Untracked: true, UntrackedFileCount: 104},
	}
	want := map[string]bool{"loosely/file.txt": true, "keep.txt": true}
	if got := restoredPathsAbsentFromStatus(restored, changes); !maps.Equal(got, want) {
		t.Errorf("clean paths = %v, want %v", got, want)
	}
	if got := restoredPathsAbsentFromStatus(restored, []core.GitChange{{Status: " M"}}); got != nil {
		t.Errorf("an entry missing its path proved clean paths: %v", got)
	}
}

func expectFileMenuRollbackNormalRead(t *testing.T, h *harness, d *diffTab, client *core.Client, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), reviewTimeout)
	defer cancel()
	if _, err := client.PlanDiffBlocks(ctx, d.target()); err != nil {
		expectFileMenuRollbackPlanError(t, h, d, err)
		return
	}
	if d.err != "" || d.differences() != want || h.shows(h.shared("git.diff.noDifferences")) != (want == 0) {
		t.Errorf("normal read had differences=%d, error=%q; want %d differences", d.differences(), d.err, want)
	}
}
