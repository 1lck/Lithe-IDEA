package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// holdRollbackStatus delays only the first successful post-restore read. Git has
// already produced the snapshot when the test receives it.
func holdRollbackStatus(k *rollbackDiffKernel) (<-chan core.GitStatus, func()) {
	sampled := make(chan core.GitStatus, 1)
	release := make(chan struct{})
	var held atomic.Bool
	k.readStatus = func(ctx context.Context, root string) (core.GitStatus, error) {
		status, err := k.Client.GitStatus(ctx, root)
		if err == nil && held.CompareAndSwap(false, true) {
			sampled <- status
			select {
			case <-release:
			case <-ctx.Done():
				return core.GitStatus{}, ctx.Err()
			}
		}
		return status, err
	}
	return sampled, sync.OnceFunc(func() { close(release) })
}

func confirmRollbackUntilStatus(t *testing.T, h *harness, p *project, sampled <-chan core.GitStatus) {
	t.Helper()
	if !p.review.rollback.open {
		t.Fatal("expected a whole-file rollback confirmation")
	}
	h.sendNamed(h.shared("git.rollback.confirm"))
	// The confirmation closes before the write completes. Keep pumping until
	// the write callback has started the status read held by the test.
	h.await("the rollback write to finish", func() bool {
		return !p.review.rollback.open && !p.review.rollback.busy
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case status := <-sampled:
		if status.RepositoryRoot == "" || status.Branch == "" || status.Changes == nil || len(status.Changes) != 0 {
			t.Fatalf("the held post-restore status is not a complete clean snapshot: %+v", status)
		}
	case <-ctx.Done():
		t.Fatalf("waiting for the post-restore Git status to be sampled: %v", ctx.Err())
	}
}

func TestFileGitMenuDiffRollbackRejectsSupersededStatus(t *testing.T) {
	t.Run("status-only", func(t *testing.T) {
		checkFileGitMenuDiffSupersededStatus(t, newHarness(t, &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}}), false, nil)
	})
	t.Run("newer-diff", func(t *testing.T) {
		checkFileGitMenuDiffSupersededStatus(t, newHarness(t, &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}}), true, nil)
	})
}

func checkFileGitMenuDiffSupersededStatus(t *testing.T, h *harness, newerDiff bool, capture func(string)) {
	t.Helper()
	root, alias := newFileMenuRollbackRepository(t)
	k := h.app.kernel.(*rollbackDiffKernel)
	k.statusRoot = alias
	sampled, release := holdRollbackStatus(k)
	defer release()
	p, d := openFileMenuRollbackDiff(t, h, root, alias)
	// The test controls the ordering of both status requests.
	h.app.closeGitObservation(p)
	h.settle()
	wantGen := d.gen + 1
	openFileMenuRollback(h)
	confirmRollbackUntilStatus(t, h, p, sampled)
	oldStatus := p.gitStatusGeneration.Load()
	expectTreeFileBytes(t, root, rollbackDiffPath, "before f.txt\n")
	expectFileMenuRollbackIndex(t, root, gitRun(t, root, "rev-parse", "HEAD:"+rollbackDiffPath))

	const newer = "newer staged text\n"
	if err := os.WriteFile(filepath.Join(root, rollbackDiffPath), []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "--", rollbackDiffPath)
	if newerDiff {
		// A branch or sync write publishes its own status and leaves the held read running, so
		// the held read still ends after the newer Diff loads. A reload would stop it at once.
		status, err := k.Client.GitStatus(t.Context(), p.root)
		if err != nil {
			t.Fatal(err)
		}
		if h.app.setGit(p, gitState{loaded: true, status: status}, p.gitStatusGeneration.Add(1)) {
			h.app.gitStatusPublished(p)
		}
	} else {
		// A reload replaces the held read; an automatic read would wait for it (loadGit).
		h.app.reloadGit(p)
	}
	h.await("newer project status to publish", func() bool {
		change, found := p.git.changeAt(rollbackDiffPath)
		return p.gitStatusGeneration.Load() > oldStatus && found && change.Status == "M "
	})
	if newerDiff {
		h.app.loadDiff(p, d)
		h.await("the newer Diff to load", func() bool { return d.gen == wantGen && !d.loading })
		expectRollbackDiffUpdate(t, h, p, d, root, newer, wantGen, k.blockReads.Load())
	}
	release()
	h.await("the original Diff to finish", func() bool { return d.gen >= wantGen && !d.loading })
	h.settleChain()
	if capture != nil {
		capture("after-delayed-status")
	}
	expectRollbackDiffUpdate(t, h, p, d, root, newer, wantGen, k.blockReads.Load())
}

func TestWorktreeRollbackRejectsSupersededStatus(t *testing.T) {
	root, linked := newWorktreeRepository(t)
	const file = "changed.txt"
	if err := os.WriteFile(filepath.Join(linked, file), []byte("linked first edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k := &rollbackDiffKernel{gitKernel: gitKernel{Client: core.NewClient()}, statusRoot: linked}
	sampled, release := holdRollbackStatus(k)
	defer release()
	h := newHarness(t, k)
	h.openWorktrees(t, root)
	p := h.app.project
	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.Changes)
	changes := h.awaitWorktreeChanges("the linked checkout's edit", linked, stagedAs(file, false))
	d := h.app.openDiffIn(p, linked, changes[0], surfaceButton)
	if d == nil {
		t.Fatal("no Diff tab opened for the linked checkout's edit")
	}
	h.await("linked checkout Diff to load", func() bool { return !d.loading })
	if d.err != "" || d.root != linked || d.differences() != 1 {
		t.Fatalf("initial linked Diff root=%q, differences=%d, error=%q", d.root, d.differences(), d.err)
	}
	h.app.closeGitObservation(p)
	h.settle()
	wantGen := d.gen + 1
	h.rightClickNamed(file)
	h.clickNamed(h.shared("git.rollback"))
	if p.review.rollback.root != linked {
		t.Fatalf("rollback targets %q, want %q", p.review.rollback.root, linked)
	}
	confirmRollbackUntilStatus(t, h, p, sampled)
	staleEntry := p.worktrees.changes[linked]
	expectTreeFileBytes(t, linked, file, "first\n")

	const newer = "linked newer staged text\n"
	if err := os.WriteFile(filepath.Join(linked, file), []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, linked, "add", "--", file)
	h.app.loadWorktreeChanges(p, linked)
	h.awaitWorktreeChanges("newer linked Changes to publish", linked, stagedAs(file, true))
	newEntry := p.worktrees.changes[linked]
	if newEntry == staleEntry {
		t.Fatal("the worktree Changes entry was not replaced")
	}
	release()
	h.await("the original linked Diff to finish", func() bool { return d.gen >= wantGen && !d.loading })
	h.settleChain()
	if p.worktrees.changes[linked] != newEntry {
		t.Fatal("the newer linked Changes entry was replaced")
	}
	expectRollbackDiffUpdate(t, h, p, d, linked, newer, wantGen, k.blockReads.Load())
	expectTreeFileBytes(t, root, file, "second\n")
}

func expectRollbackDiffUpdate(t *testing.T, h *harness, p *project, d *diffTab, root, text string, gen int, reads int32) {
	t.Helper()
	path := d.change.Path
	expectTreeFileBytes(t, root, path, text)
	blob := gitRun(t, root, "hash-object", "--", path)
	if index := gitRun(t, root, "rev-parse", ":"+path); index != blob {
		t.Errorf("index %s = %s, want %s", path, index, blob)
	}
	if status := gitRun(t, root, "status", "--short", "--", path); status != "M  "+path {
		t.Errorf("status for %s = %q, want a staged modification", path, status)
	}
	empty := h.shows(h.shared("git.diff.noDifferences"))
	t.Logf("Diff %d generation=%d, differences=%d, empty=%v, error=%q, block reads=%d; index=%s",
		d.id, d.gen, d.differences(), empty, d.err, reads, blob)
	if p.selectedDiff(p.docs.group) != d || len(p.diffs.list) != 1 || d.gen != gen || reads != 1 {
		t.Error("expected the original Diff with exactly one load of the newer content")
	}
	if d.err != "" || d.differences() != 1 || empty || d.after.view == nil ||
		!strings.Contains(d.after.view.TextSnapshot().String(), strings.TrimSuffix(text, "\n")) {
		t.Errorf("the original Diff did not show %q", text)
	}
}
