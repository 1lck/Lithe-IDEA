package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type toggleGitStatusKernel struct {
	gitKernel
	mu       sync.Mutex
	err      error
	failRoot string
}

func (k *toggleGitStatusKernel) gitStatus(ctx context.Context, root string, read func(context.Context, string) (core.GitStatus, error)) (core.GitStatus, error) {
	k.mu.Lock()
	err := k.err
	failRoot := k.failRoot
	k.mu.Unlock()
	if err != nil && (failRoot == "" || filepath.Clean(failRoot) == filepath.Clean(root)) {
		return core.GitStatus{}, err
	}
	return read(ctx, root)
}

func (k *toggleGitStatusKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	return k.gitStatus(ctx, root, k.gitKernel.GitStatus)
}

func (k *toggleGitStatusKernel) GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error) {
	return k.gitStatus(ctx, root, k.gitKernel.GitStatusWithIgnored)
}

func (k *toggleGitStatusKernel) setFailure(err error, failRoot string) {
	k.mu.Lock()
	k.err = err
	k.failRoot = failRoot
	k.mu.Unlock()
}

func (k *toggleGitStatusKernel) setError(err error) {
	k.setFailure(err, "")
}

func openFailedGitLogHarness(t *testing.T, statusErr error) (*harness, *toggleGitStatusKernel, string) {
	t.Helper()
	requireTestGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "readme.txt")
	gitRun(t, dir, "commit", "-m", "initial log commit")

	kernel := &toggleGitStatusKernel{
		gitKernel: gitKernel{Client: core.NewClient()},
		err:       statusErr,
	}
	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
	h.open(dir)
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.await("loaded git status error", func() bool {
		p := h.app.project
		return p != nil && p.git.loaded && p.git.err != nil
	})
	h.settle()
	return h, kernel, dir
}

func TestGitLogShowsStatusErrorAndRecoversOnRetry(t *testing.T) {
	statusErr := &core.Error{
		Command: "git.status",
		Code:    core.CodeProcessStartFailed,
		Message: "Could not inspect Git executable",
	}
	h, kernel, _ := openFailedGitLogHarness(t, statusErr)
	p := h.app.project

	wantErr := h.app.text.Git.Failed(statusErr.Error())
	if !h.shows(wantErr) {
		t.Fatalf("expected Git Log to show %q, got labels %v", wantErr, h.driver.Snapshot().Labels)
	}
	if !h.shows(h.app.text.Git.Retry) {
		t.Fatalf("expected Git Log to show Retry button %q", h.app.text.Git.Retry)
	}
	if h.shows(h.app.text.Git.NotRepository) {
		t.Fatalf("Git Log must not show %q when git.status failed", h.app.text.Git.NotRepository)
	}

	kernel.setError(nil)
	h.clickNamed(h.app.text.Git.Retry)
	h.settleUntil("recovered git log history", func() bool {
		return p.git.err == nil && p.git.isRepository() && !p.log.loading && len(p.log.graph.Rows) > 0
	})
	if !h.shows("initial log commit") {
		t.Fatal("expected Git Log to show initial commit after Retry")
	}
}

func TestGitLogToolbarRefreshRetriesFailedStatus(t *testing.T) {
	statusErr := &core.Error{
		Command: "git.status",
		Code:    core.CodeProcessStartFailed,
		Message: "Could not inspect Git executable",
	}
	h, kernel, _ := openFailedGitLogHarness(t, statusErr)
	p := h.app.project

	if h.shows(h.app.text.Git.NotRepository) {
		t.Fatalf("Git Log must not show %q when git.status failed", h.app.text.Git.NotRepository)
	}

	kernel.setError(nil)
	h.clickNamed(h.app.text.Git.RefreshLog)
	h.settleUntil("recovered git log history via toolbar refresh", func() bool {
		return p.git.err == nil && p.git.isRepository() && !p.log.loading && len(p.log.graph.Rows) > 0
	})
	if !h.shows("initial log commit") {
		t.Fatal("expected Git Log to show initial commit after toolbar Refresh")
	}
}

func TestGitLogKeepsNestedRepositoryWhenFolderRootStatusFails(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	kernel := &toggleGitStatusKernel{
		gitKernel: gitKernel{Client: core.NewClient()},
	}
	h := newHarness(t, kernel)
	p := h.openWorkspaceFolder(parent)
	alphaID := repositoryID(t, p, "alpha")
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.settleUntil("alpha's history", func() bool {
		return p.logRepoID() == alphaID && !p.log.loading && len(p.log.graph.Rows) == 1
	})
	if !h.shows("initial alpha") {
		t.Fatal("expected initial alpha commit in Git Log")
	}

	// Add a new commit in alpha, then fail only the non-repository folder root's GitStatus.
	alphaDir := filepath.Join(parent, "alpha")
	if err := os.WriteFile(filepath.Join(alphaDir, "alpha.txt"), []byte("third\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, alphaDir, "add", "alpha.txt")
	gitRun(t, alphaDir, "commit", "-m", "second alpha")

	kernel.setFailure(&core.Error{
		Command: "git.status",
		Code:    core.CodeProcessStartFailed,
		Message: "Could not inspect Git executable",
	}, parent)
	h.app.reloadGit(p)
	h.await("folder root status failure", func() bool { return p.git.err != nil })
	h.settle()

	if !h.shows("initial alpha") {
		t.Fatal("folder root GitStatus failure must not hide active nested repository history")
	}
	if h.shows(h.app.text.Git.Retry) {
		t.Fatalf("Git Log must not show Retry button %q while a nested repository is active", h.app.text.Git.Retry)
	}

	if _, ok := h.findPageHit(h.app.text.Git.RefreshLog); !ok {
		h.clickNamed(i18n.Shared(h.app.language(), "git.log.toolbar.moreActions"))
	}
	h.clickNamed(h.app.text.Git.RefreshLog)
	h.settleUntil("reloaded nested repository history", func() bool {
		return !p.log.loading && len(p.log.graph.Rows) == 2
	})
	if !h.shows("second alpha") {
		t.Fatal("expected toolbar Refresh to reload nested repository history even when folder root status failed")
	}
}
