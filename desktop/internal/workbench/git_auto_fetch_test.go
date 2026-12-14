package workbench

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// pushRemoteOnlyBranch pushes a branch named remote-only to remote from a fresh clone, so a
// fetch of a repository with remote as origin shows origin/remote-only.
func pushRemoteOnlyBranch(t *testing.T, remote string) {
	t.Helper()
	clone := filepath.Join(t.TempDir(), "clone")
	gitRun(t, filepath.Dir(clone), "clone", "-q", "-b", "main", remote, clone)
	gitRun(t, clone, "checkout", "-q", "-b", "remote-only")
	gitRun(t, clone, "push", "-q", "origin", "remote-only")
}

// fetched reports whether dir has fetched the remote-only branch of its origin.
func fetched(t *testing.T, dir string) bool {
	t.Helper()
	return strings.Contains(gitRun(t, dir, "branch", "-r", "--format=%(refname:short)"), "origin/remote-only")
}

// Turning the switch on fetches every repository of the open project at once, without the
// status line or a notification, and arms the next fetch on Core's schedule.
func TestAutoFetchFetchesEveryRepositoryQuietlyAndArmsTheNext(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	pushRemoteOnlyBranch(t, addBareRemote(t, alpha))
	pushRemoteOnlyBranch(t, addBareRemote(t, beta))

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	if p.autoFetch.timer != nil || p.autoFetch.cancel != nil {
		t.Fatal("the background fetch runs while the switch is off")
	}
	h.app.setGitAutoFetch(true, 0)
	if !h.app.settings.GitAutoFetch {
		t.Fatal("the switch was not stored")
	}
	h.awaitWithin(syncTimeout, "the background fetch", func() bool {
		return !p.autoFetch.ended.IsZero() && p.autoFetch.timer != nil
	})
	for _, dir := range []string{alpha, beta} {
		if !fetched(t, dir) {
			t.Fatalf("%s was not fetched", filepath.Base(dir))
		}
	}
	if p.log.sync.busy || h.app.notice != "" || p.autoFetch.failures != 0 || p.autoFetch.paused {
		t.Fatalf("busy = %v, notice = %q, state = %+v", p.log.sync.busy, h.app.notice, p.autoFetch)
	}
	choices := h.app.autoFetchChoices
	if choices.DefaultIntervalSeconds == 0 || len(choices.Choices) == 0 {
		t.Fatalf("the settings page has no intervals from Core: %+v", choices)
	}

	// Turning it off disarms the next fetch.
	h.app.setGitAutoFetch(false, 0)
	if p.autoFetch.timer != nil {
		t.Fatal("the next fetch stays armed with the switch off")
	}
}

// A fetch that comes due while the window is in the background waits for it to be activated.
func TestAutoFetchWaitsForTheWindowToBeActive(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha")
	alpha := filepath.Join(parent, "alpha")
	pushRemoteOnlyBranch(t, addBareRemote(t, alpha))

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.app.windowInactive = true
	h.app.setGitAutoFetch(true, 0)
	h.settleUntil("the fetch kept for later", func() bool { return p.autoFetch.deferred })
	if p.autoFetch.cancel != nil || fetched(t, alpha) {
		t.Fatal("the background fetch ran while the window was in the background")
	}

	h.app.windowInactive = false
	h.app.resumeAutoFetch()
	h.awaitWithin(syncTimeout, "the background fetch", func() bool {
		return !p.autoFetch.ended.IsZero() && p.autoFetch.cancel == nil
	})
	if p.autoFetch.deferred || !fetched(t, alpha) {
		t.Fatalf("activating the window did not run the kept fetch: %+v", p.autoFetch)
	}
}

// authFailingFetchKernel refuses every fetch for lacking credentials.
type authFailingFetchKernel struct {
	gitKernel
	fetches atomic.Int32
}

func (k *authFailingFetchKernel) GitFetch(ctx context.Context, root string, options *core.GitFetchOptions) error {
	k.fetches.Add(1)
	return &core.Error{Code: core.CodeGitAuthenticationFailed, Message: "Authentication failed"}
}

// A background fetch that needs credentials never asks for them: it pauses, says so once, and
// starts again after a sync the user started works.
func TestAutoFetchPausesOnAuthenticationFailureUntilAUserSyncWorks(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	addBareRemote(t, filepath.Join(parent, "alpha"))
	addBareRemote(t, filepath.Join(parent, "beta"))

	kernel := &authFailingFetchKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	p := h.openWorkspaceFolder(parent)
	h.app.setGitAutoFetch(true, 0)
	h.awaitWithin(syncTimeout, "the paused background fetch", func() bool { return p.autoFetch.paused })
	h.settle()
	want := i18n.Shared(h.app.language(), "desktop.git.autoFetch.paused")
	if h.app.notice != want {
		t.Fatalf("notice = %q, want %q", h.app.notice, want)
	}
	// The first repository's refusal stops the run: the second is not tried either.
	if n := kernel.fetches.Load(); n != 1 {
		t.Fatalf("fetches = %d, want 1", n)
	}
	if p.autoFetch.timer != nil || p.autoFetch.failures != 1 {
		t.Fatalf("the paused fetch is still armed: %+v", p.autoFetch)
	}

	// A failed sync of the user's leaves it paused; one that worked arms it again.
	h.app.autoFetchSyncEnded(p, context.DeadlineExceeded)
	if !p.autoFetch.paused {
		t.Fatal("a failed sync lifted the pause")
	}
	h.app.autoFetchSyncEnded(p, nil)
	h.settleUntil("the next background fetch armed", func() bool { return p.autoFetch.timer != nil })
	if p.autoFetch.paused || p.autoFetch.failures != 0 || kernel.fetches.Load() != 1 {
		t.Fatalf("state = %+v, fetches = %d", p.autoFetch, kernel.fetches.Load())
	}
}

type gatedAutoFetchKernel struct {
	gitKernel
	mu          sync.Mutex
	fetchGates  []chan struct{}
	fetchCount  atomic.Int32
	statusCount atomic.Int32
	fetchErr    error
}

func (k *gatedAutoFetchKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	k.statusCount.Add(1)
	return k.gitKernel.GitStatus(ctx, root)
}

func (k *gatedAutoFetchKernel) GitFetch(ctx context.Context, _ string, _ *core.GitFetchOptions) error {
	k.fetchCount.Add(1)
	k.mu.Lock()
	var gate chan struct{}
	if len(k.fetchGates) > 0 {
		gate = k.fetchGates[0]
		k.fetchGates = k.fetchGates[1:]
	}
	err := k.fetchErr
	k.mu.Unlock()
	if gate != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-gate:
		}
	}
	return err
}

func TestAutoFetchTabsSyncCancelAndAuthFailureReload(t *testing.T) {
	t.Run("SecondTabInheritsAutoFetchChoices", func(t *testing.T) {
		h, alpha, beta := newTabsHarness(t)
		h.open(alpha)
		h.app.loadAutoFetchChoices()
		h.await("first tab autoFetchChoices", func() bool { return len(h.app.autoFetchChoices.Choices) > 0 })

		h.app.openProject(beta)
		h.settleTabs()
		tab2 := h.app.sessions.active
		if tab2 == h.app {
			t.Fatal("expected second tab to be active")
		}
		if len(tab2.autoFetchChoices.Choices) == 0 {
			t.Fatalf("second tab has empty autoFetchChoices (Choices=%v, Default=%d)",
				tab2.autoFetchChoices.Choices, tab2.autoFetchChoices.DefaultIntervalSeconds)
		}
	})

	t.Run("ManualSyncCancelDoesNotImmediatelyRefireAutoFetch", func(t *testing.T) {
		parent := newWorkspaceFolder(t, "alpha")
		gate := make(chan struct{})
		defer func() {
			select {
			case <-gate:
			default:
				close(gate)
			}
		}()
		k := &gatedAutoFetchKernel{
			gitKernel:  gitKernel{Client: core.NewClient()},
			fetchGates: []chan struct{}{gate},
		}
		h := newHarness(t, k)
		p := h.openWorkspaceFolder(parent)
		h.settle()
		h.app.loadAutoFetchChoices()
		h.await("first tab autoFetchChoices", func() bool { return len(h.app.autoFetchChoices.Choices) > 0 })

		h.app.setGitAutoFetch(true, 0)
		h.await("auto fetch started", func() bool { return k.fetchCount.Load() == 1 })

		h.app.autoFetchSyncStarted(p)
		p.autoFetch.paused = false
		h.app.autoFetchSyncEnded(p, nil)
		h.await("cancelled auto fetch cleaned up", func() bool { return p.autoFetch.cancel == nil })
		h.settle()

		if got := k.fetchCount.Load(); got > 1 {
			t.Fatalf("cancelling auto-fetch for manual sync caused immediate re-fetch (fetchCount=%d)", got)
		}
	})

	t.Run("AuthFailureOnFirstRepoSkipsStatusReload", func(t *testing.T) {
		parent := newWorkspaceFolder(t, "alpha", "beta")
		k := &gatedAutoFetchKernel{
			gitKernel: gitKernel{Client: core.NewClient()},
			fetchErr:  &core.Error{Code: core.CodeGitAuthenticationFailed, Message: "auth failed"},
		}
		h := newHarness(t, k)
		p := h.openWorkspaceFolder(parent)
		h.settle()
		beforeStatus := k.statusCount.Load()

		h.app.setGitAutoFetch(true, 0)
		h.awaitWithin(syncTimeout, "paused on auth failure", func() bool { return p.autoFetch.paused })
		h.settle()

		afterStatus := k.statusCount.Load()
		if afterStatus > beforeStatus {
			t.Fatalf("auth failure on first repo triggered status reload (statusCount %d -> %d)",
				beforeStatus, afterStatus)
		}
	})
}
