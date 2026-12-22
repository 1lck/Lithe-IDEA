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

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type reconcileDeletedCall struct {
	root    string
	changes []core.GitChange
	remote  bool
}

type reconcileDeletedSpyKernel struct {
	Kernel
	mu          sync.Mutex
	calls       []reconcileDeletedCall
	reconcileFn func(ctx context.Context, root string, changes []core.GitChange) ([]string, error)
}

func (k *reconcileDeletedSpyKernel) GitReconcileDeletedSelection(ctx context.Context, root string, changes []core.GitChange) ([]string, error) {
	k.mu.Lock()
	k.calls = append(k.calls, reconcileDeletedCall{
		root:    root,
		changes: slices.Clone(changes),
		remote:  core.RemoteWorkspaceOf(ctx) != nil,
	})
	fn := k.reconcileFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root, changes)
	}
	if r, ok := k.Kernel.(interface {
		GitReconcileDeletedSelection(context.Context, string, []core.GitChange) ([]string, error)
	}); ok {
		return r.GitReconcileDeletedSelection(ctx, root, changes)
	}
	return nil, nil
}

type reconcileDeletedGitSpy struct {
	gitKernel
	spy *reconcileDeletedSpyKernel
}

func (k *reconcileDeletedGitSpy) GitReconcileDeletedSelection(ctx context.Context, root string, changes []core.GitChange) ([]string, error) {
	return k.spy.GitReconcileDeletedSelection(ctx, root, changes)
}

func (k *reconcileDeletedSpyKernel) snapshotCalls() []reconcileDeletedCall {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.calls)
}

func gitCachedFiles(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(gitRun(t, dir, "diff", "--cached", "--name-only"))
}

func findGitChangeStatus(changes []core.GitChange, path string) (string, bool) {
	for _, ch := range changes {
		if ch.Path == path {
			return ch.Status, true
		}
	}
	return "", false
}

func openGitReconcileProject(t *testing.T, h *harness, dir string) *project {
	t.Helper()
	p := h.openTree(t, dir)
	h.await("initial git status loaded", func() bool {
		return p.git.loaded && p.git.isRepository()
	})
	return p
}

func TestReconcileDeletedSelectionOnTreeAndCommitPanelDelete(t *testing.T) {
	dir := newTestRepository(t)
	writeTreeFiles(t, dir, "tracked.txt")
	gitRun(t, dir, "add", "tracked.txt")
	gitRun(t, dir, "commit", "-qm", "initial tracked")

	writeTreeFiles(t, dir, "staged-trash.txt", "staged-perm.txt", "commit-del.txt", "unselected.txt")
	gitRun(t, dir, "add", "staged-trash.txt", "staged-perm.txt", "commit-del.txt", "unselected.txt")

	h := newHarness(t, gitKernel{core.NewClient()})
	p := openGitReconcileProject(t, h, dir)
	stubTreeTrash(t)

	// 1. Project Tree Move to Trash on a staged addition.
	h.app.post(func(a *App) { a.removeTreeItems(p, []string{"staged-trash.txt"}, false) })
	h.await("staged-trash.txt removed and status refreshed", func() bool {
		_, err := os.Stat(filepath.Join(dir, "staged-trash.txt"))
		_, stillStaged := findGitChangeStatus(p.git.status.Changes, "staged-trash.txt")
		return errors.Is(err, os.ErrNotExist) && !stillStaged
	})

	// 2. Project Tree Delete Permanently on a staged addition.
	h.app.post(func(a *App) { a.removeTreeItems(p, []string{"staged-perm.txt"}, true) })
	h.await("staged-perm.txt removed and status refreshed", func() bool {
		_, err := os.Stat(filepath.Join(dir, "staged-perm.txt"))
		_, stillStaged := findGitChangeStatus(p.git.status.Changes, "staged-perm.txt")
		return errors.Is(err, os.ErrNotExist) && !stillStaged
	})

	// 3. Commit panel Delete path (openTreeRemoval -> Delete Permanently button).
	h.app.post(func(a *App) { a.openTreeRemoval(p, []string{"commit-del.txt"}) })
	h.redraw()
	h.clickNamed(h.shared("desktop.files.deletePermanently"))
	h.await("commit-del.txt removed and status refreshed", func() bool {
		_, err := os.Stat(filepath.Join(dir, "commit-del.txt"))
		_, stillStaged := findGitChangeStatus(p.git.status.Changes, "commit-del.txt")
		return errors.Is(err, os.ErrNotExist) && !stillStaged
	})

	// 4. Deleting a tracked file keeps it as a tracked deletion.
	h.app.post(func(a *App) { a.removeTreeItems(p, []string{"tracked.txt"}, true) })
	h.await("tracked.txt deleted status refreshed", func() bool {
		status, ok := findGitChangeStatus(p.git.status.Changes, "tracked.txt")
		return ok && strings.ContainsRune(status, 'D')
	})

	if got := gitCachedFiles(t, dir); got != "unselected.txt" {
		t.Fatalf("git cached files = %q, want %q", got, "unselected.txt")
	}
}

func TestReconcileDeletedSelectionHandlesDirectoryAndPartialDeleteFailure(t *testing.T) {
	t.Run("partial directory trash unstages only missing file", func(t *testing.T) {
		dir := newTestRepository(t)
		writeTreeFiles(t, dir, "dir/gone.txt", "dir/kept.txt")
		gitRun(t, dir, "add", "dir/gone.txt", "dir/kept.txt")

		h := newHarness(t, gitKernel{core.NewClient()})
		p := openGitReconcileProject(t, h, dir)
		previous := treeMoveToTrash
		t.Cleanup(func() { treeMoveToTrash = previous })
		treeMoveToTrash = func(full string) error {
			if err := os.Remove(filepath.Join(full, "gone.txt")); err != nil {
				return err
			}
			return errors.New("simulated partial trash failure")
		}

		h.app.post(func(a *App) { a.removeTreeItems(p, []string{"dir"}, false) })
		h.await("partial directory deletion reconciled", func() bool {
			_, goneErr := os.Stat(filepath.Join(dir, "dir", "gone.txt"))
			_, gonePresent := findGitChangeStatus(p.git.status.Changes, "dir/gone.txt")
			_, keptPresent := findGitChangeStatus(p.git.status.Changes, "dir/kept.txt")
			return errors.Is(goneErr, os.ErrNotExist) && !gonePresent && keptPresent
		})

		if got := gitCachedFiles(t, dir); got != "dir/kept.txt" {
			t.Fatalf("cached files after partial failure = %q, want %q", got, "dir/kept.txt")
		}
	})

	t.Run("full directory delete on unborn HEAD unstages all staged additions", func(t *testing.T) {
		dir := t.TempDir()
		gitRun(t, dir, "init", "-q")
		writeTreeFiles(t, dir, "dir/a.txt", "dir/sub/b.txt", "keep.txt")
		gitRun(t, dir, "add", ".")

		h := newHarness(t, gitKernel{core.NewClient()})
		p := openGitReconcileProject(t, h, dir)

		h.app.post(func(a *App) { a.removeTreeItems(p, []string{"dir"}, true) })
		h.await("unborn directory delete reconciled", func() bool {
			_, dirErr := os.Stat(filepath.Join(dir, "dir"))
			_, aPresent := findGitChangeStatus(p.git.status.Changes, "dir/a.txt")
			_, bPresent := findGitChangeStatus(p.git.status.Changes, "dir/sub/b.txt")
			return errors.Is(dirErr, os.ErrNotExist) && !aPresent && !bPresent
		})

		if got := strings.TrimSpace(gitRun(t, dir, "ls-files")); got != "keep.txt" {
			t.Fatalf("ls-files = %q, want %q", got, "keep.txt")
		}
	})
}

// The index changes before the window processes finishRemoval. Wait for the
// deletion guard to clear before issuing another write against the parent.
func removeStagedNestedAddition(t *testing.T, h *harness, p *project, sub string) {
	t.Helper()
	h.app.post(func(a *App) { a.removeTreeItems(p, []string{"subrepo/added.txt"}, true) })
	h.await("nested addition deleted and removal finished", func() bool {
		_, err := os.Stat(filepath.Join(sub, "added.txt"))
		return errors.Is(err, os.ErrNotExist) && !p.tree.removalConflicts("subrepo")
	})
	if got := gitCachedFiles(t, sub); got != "keep.txt" {
		t.Fatalf("nested cached files = %q, want %q", got, "keep.txt")
	}
}

func TestReconcileDeletedSelectionHandlesSubdirProjectAndNestedRepo(t *testing.T) {
	t.Run("nested repo addition reconciles nested root and deleting repo root skips it", func(t *testing.T) {
		root := newTestRepository(t)
		sub := filepath.Join(root, "subrepo")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		gitRun(t, sub, "init", "-q")
		gitRun(t, sub, "config", "user.name", "Test")
		gitRun(t, sub, "config", "user.email", "test@example.com")
		writeTreeFiles(t, sub, "base.txt")
		gitRun(t, sub, "add", "base.txt")
		gitRun(t, sub, "commit", "-qm", "sub base")
		writeTreeFiles(t, sub, "added.txt", "keep.txt")
		gitRun(t, sub, "add", "added.txt", "keep.txt")

		base := gitKernel{core.NewClient()}
		spy := &reconcileDeletedSpyKernel{Kernel: base}
		h := newHarness(t, &reconcileDeletedGitSpy{gitKernel: base, spy: spy})
		p := openGitReconcileProject(t, h, root)
		h.await("nested repo discovered with snapshot", func() bool {
			for _, repo := range p.nested.repos {
				if repo.name == "subrepo" && repo.hasSnapshot() && len(repo.changes) == 2 {
					return true
				}
			}
			return false
		})

		removeStagedNestedAddition(t, h, p, sub)
		wantSub, err := filepath.EvalSymlinks(sub)
		if err != nil {
			t.Fatal(err)
		}
		calls := spy.snapshotCalls()
		gotRoot := ""
		if len(calls) == 1 {
			if resolved, err := filepath.EvalSymlinks(calls[0].root); err == nil {
				gotRoot = resolved
			} else {
				gotRoot = calls[0].root
			}
		}
		if len(calls) != 1 || filepath.Clean(gotRoot) != filepath.Clean(wantSub) {
			t.Fatalf("calls after nested file delete = %+v, want 1 call for %s", calls, wantSub)
		}

		// Let the status and tree reads started by finishRemoval release the directory.
		h.settleChain()
		// Deleting the nested repo root itself must not reconcile against the deleted repo.
		spy.mu.Lock()
		spy.calls = nil
		spy.mu.Unlock()
		h.app.post(func(a *App) { a.removeTreeItems(p, []string{"subrepo"}, true) })
		h.await("nested repo directory removed", func() bool {
			_, err := os.Stat(sub)
			return errors.Is(err, os.ErrNotExist) && !p.tree.removalConflicts("subrepo")
		})
		h.settleChain()
		if calls := spy.snapshotCalls(); len(calls) != 0 {
			t.Fatalf("calls after deleting nested repo root = %+v, want 0", calls)
		}
	})

	t.Run("non-Git symlink workspace reconciles nested repo staged addition", func(t *testing.T) {
		realWS := t.TempDir()
		sub := filepath.Join(realWS, "subrepo")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		gitRun(t, sub, "init", "-q")
		gitRun(t, sub, "config", "user.name", "Test")
		gitRun(t, sub, "config", "user.email", "test@example.com")
		writeTreeFiles(t, sub, "base.txt")
		gitRun(t, sub, "add", "base.txt")
		gitRun(t, sub, "commit", "-qm", "sub base")
		writeTreeFiles(t, sub, "added.txt", "keep.txt")
		gitRun(t, sub, "add", "added.txt", "keep.txt")

		linkWS := filepath.Join(t.TempDir(), "ws-link")
		if err := os.Symlink(realWS, linkWS); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("directory symlink unavailable: %v", err)
			}
			t.Fatal(err)
		}
		base := gitKernel{core.NewClient()}
		spy := &reconcileDeletedSpyKernel{Kernel: base}
		h := newHarness(t, &reconcileDeletedGitSpy{gitKernel: base, spy: spy})
		p := h.openTree(t, linkWS)
		h.await("non-Git symlink workspace nested repo discovered", func() bool {
			if !p.git.loaded || p.git.isRepository() {
				return false
			}
			for _, repo := range p.nested.repos {
				if repo.name == "subrepo" && repo.hasSnapshot() && len(repo.changes) == 2 {
					return true
				}
			}
			return false
		})

		removeStagedNestedAddition(t, h, p, sub)
		if calls := spy.snapshotCalls(); len(calls) != 1 {
			t.Fatalf("calls after non-Git symlink nested delete = %+v, want 1", calls)
		}
	})

	t.Run("project opened at subdirectory reconciles enclosing repo root", func(t *testing.T) {
		repo := newTestRepository(t)
		writeTreeFiles(t, repo, "pkg/added.txt", "pkg/keep.txt")
		gitRun(t, repo, "add", "pkg/added.txt", "pkg/keep.txt")

		h := newHarness(t, gitKernel{core.NewClient()})
		p := openGitReconcileProject(t, h, filepath.Join(repo, "pkg"))

		h.app.post(func(a *App) { a.removeTreeItems(p, []string{"added.txt"}, true) })
		h.await("subdir project staged addition unstaged", func() bool {
			_, err := os.Stat(filepath.Join(repo, "pkg", "added.txt"))
			_, present := findGitChangeStatus(p.git.status.Changes, "pkg/added.txt")
			return errors.Is(err, os.ErrNotExist) && !present
		})
		if got := gitCachedFiles(t, repo); got != "pkg/keep.txt" {
			t.Fatalf("repo cached files = %q, want %q", got, "pkg/keep.txt")
		}
	})
}

func TestReconcileDeletedSelectionSkippedInSafeMode(t *testing.T) {
	dir := newTestRepository(t)
	writeTreeFiles(t, dir, "safe.txt")
	spy := &reconcileDeletedSpyKernel{Kernel: gitKernel{core.NewClient()}}
	h := newHarness(t, spy)
	p := h.openTree(t, dir)
	h.app.post(func(a *App) {
		p.trust.codeAllowed.Store(false)
		p.git = gitState{
			loaded:   true,
			safeMode: true,
			status: core.GitStatus{
				RepositoryRoot: dir,
				Changes:        []core.GitChange{{Path: "safe.txt", Status: "A ", Staged: true}},
			},
		}
		a.removeTreeItems(p, []string{"safe.txt"}, true)
	})
	h.await("safe mode file deleted", func() bool {
		_, err := os.Stat(filepath.Join(dir, "safe.txt"))
		p.tree.writeMu.Lock()
		removing := p.tree.removing["safe.txt"]
		p.tree.writeMu.Unlock()
		return errors.Is(err, os.ErrNotExist) && removing == 0
	})
	h.settleChain()
	if calls := spy.snapshotCalls(); len(calls) != 0 {
		t.Fatalf("safe mode calls = %+v, want 0", calls)
	}
}

func TestReconcileDeletedSelectionLogsFailureAndTimeoutButNotCancel(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		wantEvent bool
	}{
		{
			name:      "core process failure",
			err:       &core.Error{Command: "git.reconcileDeletedSelection", Code: core.CodeProcessFailed, Message: "index locked"},
			wantEvent: true,
		},
		{
			name:      "deadline exceeded",
			err:       context.DeadlineExceeded,
			wantEvent: true,
		},
		{
			name:      "canceled",
			err:       context.Canceled,
			wantEvent: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := newTestRepository(t)
			writeTreeFiles(t, dir, "staged.txt")
			gitRun(t, dir, "add", "staged.txt")

			spy := &reconcileDeletedSpyKernel{
				Kernel: gitKernel{core.NewClient()},
				reconcileFn: func(context.Context, string, []core.GitChange) ([]string, error) {
					return nil, tc.err
				},
			}
			h := newHarness(t, spy)
			logger := &notificationReadLog{}
			h.app.logSink = logger
			p := openGitReconcileProject(t, h, dir)

			h.app.post(func(a *App) { a.removeTreeItems(p, []string{"staged.txt"}, true) })
			h.await("file deleted and reconcile attempted", func() bool {
				_, err := os.Stat(filepath.Join(dir, "staged.txt"))
				p.tree.writeMu.Lock()
				removing := p.tree.removing["staged.txt"]
				p.tree.writeMu.Unlock()
				return errors.Is(err, os.ErrNotExist) && len(spy.snapshotCalls()) == 1 && removing == 0
			})
			h.settleChain()

			var found []notificationReadLogEntry
			for _, entry := range logger.snapshot() {
				if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "git_reconcile_deleted_selection" {
					found = append(found, entry)
				}
			}
			if tc.wantEvent {
				if len(found) != 1 || found[0].level != core.LevelWarn {
					t.Fatalf("log entries = %+v, want 1 WARN git_reconcile_deleted_selection", found)
				}
			} else if len(found) != 0 {
				t.Fatalf("log entries = %+v, want none for canceled context", found)
			}
		})
	}
}

func TestReconcileDeletedSelectionRunsAfterRemoteRemoval(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	k.initRemoteFS(map[string]string{
		"src/added.go": "package src\n",
	}, "src")
	p := h.openRemoteTestProject(t)
	spy := &reconcileDeletedSpyKernel{Kernel: k}
	h.app.post(func(a *App) {
		a.kernel = spy
		p.trust.codeAllowed.Store(true)
		p.git = gitState{
			loaded: true,
			status: core.GitStatus{
				RepositoryRoot: p.root,
				Changes: []core.GitChange{
					{Path: "src/added.go", Status: "A ", Staged: true},
					{Path: "src/other.go", Status: "A ", Staged: true},
				},
			},
		}
		a.removeTreeItems(p, []string{"src/added.go"}, true)
	})
	h.await("remote file deleted and reconcile called", func() bool {
		_, exists := k.file(remoteTestFolder + "/src/added.go")
		return !exists && len(spy.snapshotCalls()) == 1
	})
	calls := spy.snapshotCalls()
	if !calls[0].remote {
		t.Fatal("remote deletion reconciled without RemoteWorkspace context binding")
	}
	if calls[0].root != p.root {
		t.Fatalf("reconcile root = %q, want %q", calls[0].root, p.root)
	}
	if len(calls[0].changes) != 1 || calls[0].changes[0].Path != "src/added.go" {
		t.Fatalf("reconcile changes = %+v, want [src/added.go]", calls[0].changes)
	}
}
