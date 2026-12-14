package workbench

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type toggleGitStatusKernel struct {
	gitKernel
	mu  sync.Mutex
	err error
}

func (k *toggleGitStatusKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	k.mu.Lock()
	err := k.err
	k.mu.Unlock()
	if err != nil {
		return core.GitStatus{}, err
	}
	return k.gitKernel.GitStatus(ctx, root)
}

func (k *toggleGitStatusKernel) setError(err error) {
	k.mu.Lock()
	k.err = err
	k.mu.Unlock()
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
