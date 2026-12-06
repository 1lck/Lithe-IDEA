package workbench

import (
	"context"
	"errors"
	"fmt"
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

// The hooks run after a real restore, or after a real HEAD-to-index read.
// Returning from each hook releases the next read without depending on timing.
type rollbackDiffKernel struct {
	gitKernel
	afterRestore    func(context.Context, string) error
	afterStagedRead func(context.Context, string) error
	stagedReadReady atomic.Bool
	failPath        string
}

func (k *rollbackDiffKernel) GitRunRollbackStep(ctx context.Context, root string, step core.GitRollbackStep) error {
	if k.failPath != "" && slices.Contains(step.Paths, k.failPath) {
		return errors.New("test rollback step failed")
	}
	if err := k.gitKernel.GitRunRollbackStep(ctx, root, step); err != nil {
		return err
	}
	if k.afterRestore != nil {
		return k.afterRestore(ctx, root)
	}
	k.stagedReadReady.Store(k.afterStagedRead != nil)
	return nil
}

func (k *rollbackDiffKernel) GitDiff(ctx context.Context, request core.GitDiffRequest) ([]core.GitDiffFile, error) {
	files, err := k.gitKernel.GitDiff(ctx, request)
	if err == nil && request.Staged && request.Path == rollbackDiffPath && k.stagedReadReady.Swap(false) {
		err = k.afterStagedRead(ctx, request.Root)
	}
	return files, err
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

func checkFileMenuDiffRollbackIndexWrite(t *testing.T, h *harness, duringReload bool, capture func(string)) {
	t.Helper()
	root, alias := newFileMenuRollbackRepository(t)
	blob := gitRun(t, root, "hash-object", "-w", rollbackDiffPath)
	writeIndex := func(ctx context.Context, root string) error {
		cmd := exec.CommandContext(ctx, "git", "-C", root, "update-index", "--cacheinfo", "100644,"+blob+","+rollbackDiffPath)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("writing the test index: %w\n%s", err, output)
		}
		return nil
	}
	k := h.app.kernel.(*rollbackDiffKernel)
	if duringReload {
		k.afterStagedRead = writeIndex
	} else {
		k.afterRestore = writeIndex
	}
	p, d := openFileMenuRollbackDiff(t, h, root, alias)
	capture("before-rollback")
	openFileMenuRollback(h)
	confirmFileMenuRollback(t, h, p, d)
	capture("after-rollback")

	expectTreeFileBytes(t, root, rollbackDiffPath, "before f.txt\n")
	expectFileMenuRollbackIndex(t, root, blob)
	if got := gitRun(t, root, "status", "--short", "--", rollbackDiffPath); got != "MM f.txt" {
		t.Fatalf("status = %q, want MM f.txt", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), reviewTimeout)
	defer cancel()
	for _, staged := range []bool{true, false} {
		files, err := k.Client.GitDiff(ctx, core.GitDiffRequest{Root: root, Path: rollbackDiffPath, Staged: staged})
		if err != nil || len(files) != 1 {
			t.Fatalf("Core diff (staged=%v) returned %d files, error %v", staged, len(files), err)
		}
	}
	// The pinned Core can reject the temporary-index diff. Preserve that normal
	// error, and allow newer Git implementations that return the actual patch.
	expectFileMenuRollbackNormalRead(t, h, d, k.Client, 1)
}

func TestFileGitMenuDiffRollbackIndexWrite(t *testing.T) {
	for _, timing := range []string{"after-restore", "between-reads"} {
		t.Run(timing, func(t *testing.T) {
			h := newHarness(t, &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}})
			checkFileMenuDiffRollbackIndexWrite(t, h, timing == "between-reads", func(string) {})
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

func TestFileGitMenuDiffRollbackReadFailure(t *testing.T) {
	root, alias := newFileMenuRollbackRepository(t)
	k := &rollbackDiffKernel{
		gitKernel: gitKernel{Client: core.NewClient()},
		afterStagedRead: func(context.Context, string) error {
			return errors.New("test staged diff read failed")
		},
	}
	h := newHarness(t, k)
	p, d := openFileMenuRollbackDiff(t, h, root, alias)
	openFileMenuRollback(h)
	confirmFileMenuRollback(t, h, p, d)
	if k.stagedReadReady.Load() {
		t.Error("the verification did not read the staged diff")
	}
	expectTreeFileBytes(t, root, rollbackDiffPath, "before f.txt\n")
	expectFileMenuRollbackIndex(t, root, gitRun(t, root, "rev-parse", "HEAD:"+rollbackDiffPath))
	expectFileMenuRollbackNormalRead(t, h, d, k.Client, 0)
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
