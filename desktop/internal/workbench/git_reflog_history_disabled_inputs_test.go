package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type blockingReflogHistoryKernel struct {
	*gitKernel
	mu          sync.Mutex
	reflogGate  *blockingGate
	branchGate  *blockingGate
	historyGate *blockingGate
	err         error
	resetCalls  atomic.Int32
}

func (k *blockingReflogHistoryKernel) wait(ctx context.Context, gate *blockingGate) error {
	if gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
		k.mu.Lock()
		err := k.err
		k.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

func (k *blockingReflogHistoryKernel) GitReflog(ctx context.Context, root string, limit int) (core.GitReflog, error) {
	k.mu.Lock()
	gate := k.reflogGate
	k.mu.Unlock()
	if err := k.wait(ctx, gate); err != nil {
		return core.GitReflog{}, err
	}
	return k.gitKernel.GitReflog(ctx, root, limit)
}

func (k *blockingReflogHistoryKernel) GitCheckoutRevision(ctx context.Context, root, revision string) error {
	k.mu.Lock()
	gate := k.branchGate
	k.mu.Unlock()
	if err := k.wait(ctx, gate); err != nil {
		return err
	}
	return k.gitKernel.GitCheckoutRevision(ctx, root, revision)
}

func (k *blockingReflogHistoryKernel) GitRevert(ctx context.Context, root, revision string) error {
	k.mu.Lock()
	gate := k.historyGate
	k.mu.Unlock()
	if err := k.wait(ctx, gate); err != nil {
		return err
	}
	return k.gitKernel.GitRevert(ctx, root, revision)
}

func (k *blockingReflogHistoryKernel) GitReset(ctx context.Context, root, revision string, mode core.GitResetMode) error {
	k.resetCalls.Add(1)
	return k.gitKernel.GitReset(ctx, root, revision, mode)
}

func reflogRepoSelectHit(t testing.TB, h *harness) gfx.Hit {
	t.Helper()
	label := h.app.text.Sync.Pull.Repository
	hits := h.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if hit.Role == gfx.RoleCombobox && !hit.IsLabel && hit.Label == label && !hit.Offscreen {
			return hit
		}
	}
	t.Fatalf("no repository RoleCombobox hit labeled %q found", label)
	return gfx.Hit{}
}

func setupLostCommitRepo(t *testing.T) (dir, lost string) {
	t.Helper()
	requireTestGit(t)
	dir = newTestRepository(t)
	gitRun(t, dir, "checkout", "--", "changed.txt")
	commitFile(t, dir, "kept.txt", "kept")
	commitFile(t, dir, "lost.txt", "lost")
	lost = gitRun(t, dir, "rev-parse", "HEAD")
	gitRun(t, dir, "reset", "-q", "--hard", "HEAD~1")
	return dir, lost
}

func TestGitReflogDialogDisabledSelectAndDoubleClickGuardsWhileBusy(t *testing.T) {
	t.Run("multi-repo-select-disabled-while-loading-and-busy", func(t *testing.T) {
		parent := newWorkspaceFolder(t, "alpha", "beta")
		alpha := filepath.Join(parent, "alpha")
		beta := filepath.Join(parent, "beta")

		kernel := &blockingReflogHistoryKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
			err:       errors.New("blocked operation"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		loadGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.reflogGate = loadGate
		kernel.mu.Unlock()

		p := h.openWorkspaceFolder(parent)
		if resolved, err := filepath.EvalSymlinks(alpha); err == nil {
			alpha = resolved
		}
		if resolved, err := filepath.EvalSymlinks(beta); err == nil {
			beta = resolved
		}
		s := &p.reflog
		h.app.post(func(a *App) { a.openGitReflog(p, surfacePalette) })
		pumpBusyFrame(t, h)
		loadGate.AwaitStarted(t, "GitReflog(initial)")
		pumpBusyFrame(t, h)
		if !s.open || !s.loading {
			t.Fatalf("reflog state while loading: open=%v loading=%v", s.open, s.loading)
		}

		repoHit := reflogRepoSelectHit(t, h)
		if !repoHit.Disabled {
			t.Fatal("repository select disabled = false while s.loading is true, want true")
		}
		h.sendClick(center(repoHit.Bounds))
		h.app.post(func(a *App) { a.selectGitReflogRepository(p, 1) })
		pumpBusyFrame(t, h)
		if s.repo != 0 || s.root != alpha {
			t.Fatalf("repository changed while loading: repo=%d root=%q, want 0 (%q)", s.repo, s.root, alpha)
		}

		kernel.mu.Lock()
		kernel.reflogGate = nil
		kernel.mu.Unlock()
		loadGate.Release()
		h.await("reflog initial load settled", func() bool { return !s.loading })
		h.settle()

		if reflogRepoSelectHit(t, h).Disabled {
			t.Fatal("repository select remained disabled after loading finished")
		}

		branchGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.branchGate = branchGate
		kernel.mu.Unlock()
		h.app.post(func(a *App) { a.checkoutRevisionAt(p, alpha, "HEAD") })
		pumpBusyFrame(t, h)
		branchGate.AwaitStarted(t, "GitCheckoutRevision")
		pumpBusyFrame(t, h)
		if !h.app.branch.busy || s.loading {
			t.Fatalf("unexpected busy flags: branch.busy=%v reflog.loading=%v", h.app.branch.busy, s.loading)
		}

		if !reflogRepoSelectHit(t, h).Disabled {
			t.Fatal("repository select disabled = false while branch.busy is true, want true")
		}
		h.app.post(func(a *App) { a.selectGitReflogRepository(p, 1) })
		pumpBusyFrame(t, h)
		if s.repo != 0 || s.root != alpha {
			t.Fatalf("repository changed while branch.busy: repo=%d root=%q, want 0 (%q)", s.repo, s.root, alpha)
		}

		branchGate.Release()
		h.await("branch checkout settled", func() bool { return !h.app.branch.busy })
		h.settle()

		if reflogRepoSelectHit(t, h).Disabled {
			t.Fatal("repository select remained disabled after branch.busy cleared")
		}
		h.app.post(func(a *App) { a.selectGitReflogRepository(p, 1) })
		h.await("switched reflog repo settled", func() bool { return !s.loading && s.root == beta })
		if s.repo != 1 || s.root != beta {
			t.Fatalf("repository after recovery switch = %d (%q), want 1 (%q)", s.repo, s.root, beta)
		}
		h.app.post(func(a *App) { a.closeGitReflog(p) })
	})

	t.Run("double-click-and-actions-guarded-while-busy", func(t *testing.T) {
		dir, lost := setupLostCommitRepo(t)
		kernel := &blockingReflogHistoryKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
			err:       errors.New("blocked operation"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		p := h.openCommit(dir)
		s := &p.reflog
		lang := h.app.language()

		h.app.post(func(a *App) { a.openGitReflog(p, surfacePalette) })
		h.await("reflog loaded", func() bool { return !s.loading && len(s.reflog.Entries) >= 3 })
		h.settle()

		lostIdx := -1
		for i, entry := range s.reflog.Entries {
			if entry.OID == lost {
				lostIdx = i
				break
			}
		}
		if lostIdx < 0 {
			t.Fatalf("lost commit %s not found in reflog %+v", lost, s.reflog.Entries)
		}
		lostEntry := s.reflog.Entries[lostIdx]

		// 1) While refreshing (s.loading = true) with entries still shown, double-clicking must not open New Branch or close Reflog.
		refreshGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.reflogGate = refreshGate
		kernel.mu.Unlock()
		h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.gitReflog.refresh")).Bounds))
		refreshGate.AwaitStarted(t, "GitReflog(refresh)")
		pumpBusyFrame(t, h)
		if !s.loading || !s.open {
			t.Fatalf("expected reflog open and loading during refresh: open=%v loading=%v", s.open, s.loading)
		}

		lostBounds := h.labelBounds("lost")
		if lostBounds == (gfx.Rect{}) {
			t.Fatal("missing painted label for lost commit in reflog list")
		}
		lostPoint := center(lostBounds)
		if err := h.driver.DoubleClick(lostPoint.X, lostPoint.Y); err != nil {
			t.Fatalf("double-click during refresh: %v", err)
		}
		pumpBusyFrame(t, h)
		if !s.open || h.app.branch.dialog != branchDialogNone {
			t.Fatalf("double-click during loading mutated state: reflog.open=%v branch.dialog=%v", s.open, h.app.branch.dialog)
		}

		kernel.mu.Lock()
		kernel.reflogGate = nil
		kernel.mu.Unlock()
		refreshGate.Release()
		h.await("reflog refresh settled", func() bool { return !s.loading })
		h.settle()

		// 2) While a.branch.busy is true, double-clicking or calling runGitReflogAction/beginBranchAt must not close Reflog or overwrite branch dialog state.
		branchGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.branchGate = branchGate
		kernel.mu.Unlock()
		h.app.post(func(a *App) { a.checkoutRevisionAt(p, dir, "HEAD") })
		pumpBusyFrame(t, h)
		branchGate.AwaitStarted(t, "GitCheckoutRevision")
		pumpBusyFrame(t, h)
		if !h.app.branch.busy || s.loading {
			t.Fatalf("unexpected busy state: branch.busy=%v reflog.loading=%v", h.app.branch.busy, s.loading)
		}

		lostPoint = center(h.labelBounds("lost"))
		if err := h.driver.DoubleClick(lostPoint.X, lostPoint.Y); err != nil {
			t.Fatalf("double-click while branch.busy: %v", err)
		}
		pumpBusyFrame(t, h)
		if !s.open || h.app.branch.dialog != branchDialogNone {
			t.Fatalf("double-click while branch.busy mutated state: reflog.open=%v branch.dialog=%v", s.open, h.app.branch.dialog)
		}
		h.app.post(func(a *App) {
			a.runGitReflogAction(p, lostEntry, gitReflogNewBranch)
			a.runGitReflogAction(p, lostEntry, gitReflogCheckout)
			a.runGitReflogAction(p, lostEntry, gitReflogReset)
			a.beginBranchAt(p, dir, lost)
		})
		pumpBusyFrame(t, h)
		if !s.open || h.app.branch.dialog != branchDialogNone || p.gitHistory.reset.open {
			t.Fatalf("reflog actions while branch.busy mutated state: reflog.open=%v branch.dialog=%v reset.open=%v",
				s.open, h.app.branch.dialog, p.gitHistory.reset.open)
		}

		branchGate.Release()
		h.await("branch busy settled", func() bool { return !h.app.branch.busy })
		h.settle()

		// 3) While p.historyBusy() is true, double-clicking must not close Reflog or open New Branch.
		historyGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.historyGate = historyGate
		kernel.mu.Unlock()
		h.app.post(func(a *App) {
			p.gitHistory.confirm = historyConfirmState{
				open:      true,
				operation: gitOperationRevert,
				revision:  s.reflog.Entries[0].OID,
				subject:   s.reflog.Entries[0].Subject,
				root:      dir,
			}
			a.runCherryPick(p)
		})
		pumpBusyFrame(t, h)
		historyGate.AwaitStarted(t, "GitRevert")
		pumpBusyFrame(t, h)
		if !p.historyBusy() || !s.open {
			t.Fatalf("expected historyBusy and reflog open: historyBusy=%v reflog.open=%v", p.historyBusy(), s.open)
		}

		lostPoint = center(h.labelBounds("lost"))
		if err := h.driver.DoubleClick(lostPoint.X, lostPoint.Y); err != nil {
			t.Fatalf("double-click while historyBusy: %v", err)
		}
		pumpBusyFrame(t, h)
		if !s.open || h.app.branch.dialog != branchDialogNone {
			t.Fatalf("double-click while historyBusy mutated state: reflog.open=%v branch.dialog=%v", s.open, h.app.branch.dialog)
		}

		historyGate.Release()
		h.await("history busy settled", func() bool { return !p.historyBusy() })
		h.settle()

		// 4) Once idle again, double-clicking recovers and opens New Branch on the lost commit.
		lostPoint = center(h.labelBounds("lost"))
		if err := h.driver.DoubleClick(lostPoint.X, lostPoint.Y); err != nil {
			t.Fatalf("double-click after recovery: %v", err)
		}
		h.settle()
		if s.open {
			t.Fatal("reflog dialog stayed open after double-click recovery")
		}
		if b := &h.app.branch; b.dialog != branchDialogCreate || b.target.FullName != lost {
			t.Fatalf("after double-click recovery: dialog=%v target=%q, want branchDialogCreate on %s", b.dialog, b.target.FullName, lost)
		}
		h.app.post(func(a *App) { a.cancelBranchDialog() })
	})
}

func TestHistoryResetDialogModeButtonsDisabledWhileBusy(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	gitRun(t, dir, "checkout", "--", "changed.txt")
	commitFile(t, dir, "second.txt", "second")
	initial := gitRun(t, dir, "rev-parse", "HEAD~1")
	second := gitRun(t, dir, "rev-parse", "HEAD")

	kernel := &blockingReflogHistoryKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		err:       errors.New("revert blocked"),
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openCommit(dir)
	lang := h.app.language()

	softLabel := i18n.Shared(lang, "git.resetSoft")
	mixedLabel := i18n.Shared(lang, "git.resetMixed")
	hardLabel := i18n.Shared(lang, "git.resetHard")
	resetLabel := i18n.Shared(lang, "native.reset")
	cancelLabel := i18n.Shared(lang, "desktop.gitReview.cancel")

	h.app.post(func(a *App) { a.beginHistoryReset(p, dir, initial) })
	h.settle()
	if !p.gitHistory.reset.open || p.gitHistory.reset.mode != core.GitResetMixed {
		t.Fatalf("reset dialog initial state: %+v", p.gitHistory.reset)
	}
	for _, label := range []string{softLabel, mixedLabel, hardLabel, resetLabel, cancelLabel} {
		if h.pageHit(label).Disabled {
			t.Fatalf("%q disabled while idle, want false", label)
		}
	}

	historyGate := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.historyGate = historyGate
	kernel.mu.Unlock()
	h.app.post(func(a *App) {
		p.gitHistory.confirm = historyConfirmState{
			open:      true,
			operation: gitOperationRevert,
			revision:  second,
			subject:   "second",
			root:      dir,
		}
		a.runCherryPick(p)
	})
	pumpBusyFrame(t, h)
	historyGate.AwaitStarted(t, "GitRevert")
	pumpBusyFrame(t, h)
	if !p.historyBusy() || !p.gitHistory.reset.open {
		t.Fatalf("unexpected busy state: historyBusy=%v reset.open=%v", p.historyBusy(), p.gitHistory.reset.open)
	}

	for _, label := range []string{softLabel, mixedLabel, hardLabel, resetLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while historyBusy is true, want true", label)
		}
	}
	if h.pageHit(cancelLabel).Disabled {
		t.Fatalf("%q cancel button disabled = true while busy, want false", cancelLabel)
	}

	h.sendClick(center(h.pageHit(hardLabel).Bounds))
	h.app.post(func(a *App) {
		a.runHistoryReset(p)
		a.beginHistoryReset(p, dir, second)
	})
	pumpBusyFrame(t, h)
	if p.gitHistory.reset.mode != core.GitResetMixed || p.gitHistory.reset.revision != initial || kernel.resetCalls.Load() != 0 {
		t.Fatalf("reset dialog mutated while busy: state=%+v resetCalls=%d", p.gitHistory.reset, kernel.resetCalls.Load())
	}

	historyGate.Release()
	h.await("history busy settled", func() bool { return !p.historyBusy() })
	h.settle()

	for _, label := range []string{softLabel, mixedLabel, hardLabel, resetLabel} {
		if h.pageHit(label).Disabled {
			t.Fatalf("%q remained disabled after historyBusy cleared", label)
		}
	}
	h.sendClick(center(h.pageHit(hardLabel).Bounds))
	h.settle()
	if p.gitHistory.reset.mode != core.GitResetHard {
		t.Fatalf("reset mode after recovery click = %v, want GitResetHard", p.gitHistory.reset.mode)
	}
	h.sendClick(center(h.pageHit(cancelLabel).Bounds))
	h.settle()
	if p.gitHistory.reset.open {
		t.Fatal("reset dialog did not close on cancel after recovery")
	}
}
