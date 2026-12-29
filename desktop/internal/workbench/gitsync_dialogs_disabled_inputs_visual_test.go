//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualGitSyncDialogsBusyDisabledInputs captures paired idle and busy states for the
// Fetch, Pull, Diverged, and Push Rejected Git sync dialogs across dark zh-Hans and light en.
func TestVisualGitSyncDialogsBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			captureGitSyncFetchPair(t, out, look)
			captureGitSyncPullPair(t, out, look)
			captureGitSyncDivergedPair(t, out, look)
			captureGitSyncPushRejectedPair(t, out, look)
		})
	}
}

func captureGitSyncFetchPair(t *testing.T, out string, look visualDialogLook) {
	t.Helper()
	requireTestGit(t)
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	initRepoWithBareOrigin(t, dir)
	kernel := &blockingSyncDialogsKernel{
		gitKernel:        &gitKernel{Client: core.NewClient()},
		skipBlockedFetch: true,
	}
	h, session := newVisualDialogHarness(t, kernel, look)
	h.app.delays = logDelays{}
	p := h.openLog(t, dir)
	s := &p.log.sync

	h.app.post(func(a *App) { a.openFetchOptions(p) })
	h.await("fetch dialog defaults loaded", func() bool { return s.dialog == syncDialogFetch && !s.settingsLoading })
	h.app.post(func(a *App) {
		s.onlyRemote = true
		s.remote.SetText("origin")
	})
	pumpBusyFrame(t, h)
	h.settleChain()

	var gate *blockingGate
	captureDialogPair(t, out, "git-sync-fetch", look.theme, session, func() {
		gate = startBlockedSync(t, h, p, kernel, dir)
	}, func() {
		releaseBlockedSync(t, h, p, kernel, gate)
	})
}

func captureGitSyncPullPair(t *testing.T, out string, look visualDialogLook) {
	t.Helper()
	requireTestGit(t)
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha := filepath.Join(parent, "alpha")
	beta := filepath.Join(parent, "beta")
	initRepoWithBareOrigin(t, alpha)
	initRepoWithBareOrigin(t, beta)
	kernel := &blockingSyncDialogsKernel{
		gitKernel:        &gitKernel{Client: core.NewClient()},
		skipBlockedFetch: true,
	}
	h, session := newVisualDialogHarness(t, kernel, look)
	h.app.delays = logDelays{}
	p := h.openWorkspaceFolder(parent)
	s := &p.log.sync

	h.app.post(func(a *App) { a.openPullDialog(p) })
	h.await("pull dialog loaded", func() bool { return s.dialog == syncDialogPull && !s.pull.loading })
	pumpBusyFrame(t, h)
	h.settleChain()

	var gate *blockingGate
	captureDialogPair(t, out, "git-sync-pull", look.theme, session, func() {
		repo, source, _, _ := s.pull.selection()
		gate = startBlockedRun(t, h, p, kernel, repo.root, "git_pull", h.app.text.Sync.Updating(source.ShortName))
	}, func() {
		releaseBlockedSync(t, h, p, kernel, gate)
	})
}

func captureGitSyncDivergedPair(t *testing.T, out string, look visualDialogLook) {
	t.Helper()
	requireTestGit(t)
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	initRepoWithBareOrigin(t, dir)
	kernel := &blockingSyncDialogsKernel{
		gitKernel:        &gitKernel{Client: core.NewClient()},
		skipBlockedFetch: true,
	}
	h, session := newVisualDialogHarness(t, kernel, look)
	h.app.delays = logDelays{}
	p := h.openLog(t, dir)
	s := &p.log.sync

	h.app.post(func(a *App) {
		s.dialog = syncDialogDiverged
		s.branch = "main"
		s.root = dir
		s.preflight = core.GitPullPreflight{Upstream: "origin/main", Ahead: 1, Behind: 1, Diverged: true}
	})
	pumpBusyFrame(t, h)
	h.settleChain()

	var gate *blockingGate
	captureDialogPair(t, out, "git-sync-diverged", look.theme, session, func() {
		gate = startBlockedRun(t, h, p, kernel, dir, "git_pull", h.app.text.Sync.Updating("main"))
	}, func() {
		releaseBlockedSync(t, h, p, kernel, gate)
	})
}

func captureGitSyncPushRejectedPair(t *testing.T, out string, look visualDialogLook) {
	t.Helper()
	requireTestGit(t)
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	initRepoWithBareOrigin(t, dir)
	kernel := &blockingSyncDialogsKernel{
		gitKernel:        &gitKernel{Client: core.NewClient()},
		skipBlockedFetch: true,
	}
	h, session := newVisualDialogHarness(t, kernel, look)
	h.app.delays = logDelays{}
	p := h.openLog(t, dir)
	s := &p.log.sync

	h.app.post(func(a *App) {
		s.dialog = syncDialogPushRejected
		s.pushUpdate = pushUpdateState{
			push: rejectedPush{root: dir, branch: "main", upstream: "origin/main"},
			plan: core.GitPushUpdatePlan{
				Strategies:      []core.GitPullStrategy{core.GitPullMerge, core.GitPullRebase},
				DefaultStrategy: core.GitPullRebase,
			},
		}
	})
	pumpBusyFrame(t, h)
	h.settleChain()

	var gate *blockingGate
	captureDialogPair(t, out, "git-sync-push-rejected", look.theme, session, func() {
		gate = startBlockedRun(t, h, p, kernel, dir, "git_push_update", pushUpdateLabel(h.app.language(), "main"))
	}, func() {
		releaseBlockedSync(t, h, p, kernel, gate)
	})
}
