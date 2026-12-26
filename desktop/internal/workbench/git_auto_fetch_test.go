package workbench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

const autoFetchTestTimeout = 10 * time.Second

func workspaceRepoRoot(t *testing.T, p *project, name string) (root, key string) {
	t.Helper()
	for _, repo := range p.workspaceRepositories() {
		if repo.name == name {
			return repo.root, branchOrgRepoKey(p, repo.root)
		}
	}
	t.Fatalf("repository %q not found in %+v", name, p.workspaceRepositories())
	return "", ""
}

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
	if p.log.sync.active() || h.app.notice != "" || p.autoFetch.failures != 0 || p.autoFetch.paused {
		t.Fatalf("busy = %v, notice = %q, failures = %d, paused = %v, pausedRepoKey = %q",
			p.log.sync.active(), h.app.notice, p.autoFetch.failures, p.autoFetch.paused, p.autoFetch.pausedRepoKey)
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
	if got := fetched(t, alpha); p.autoFetch.deferred || !got {
		t.Fatalf("activating the window did not run the kept fetch: deferred=%v ended=%v cancel=%v fetched=%v",
			p.autoFetch.deferred, p.autoFetch.ended, p.autoFetch.cancel != nil, got)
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
		t.Fatalf("the paused fetch is still armed: timer=%v failures=%d paused=%v pausedRepoKey=%q",
			p.autoFetch.timer != nil, p.autoFetch.failures, p.autoFetch.paused, p.autoFetch.pausedRepoKey)
	}

	// A failed sync of the user's leaves it paused; one that worked arms it again.
	h.app.autoFetchSyncEnded(p, context.DeadlineExceeded)
	if !p.autoFetch.paused {
		t.Fatal("a failed sync lifted the pause")
	}
	h.app.autoFetchSyncEnded(p, nil)
	h.settleUntil("the next background fetch armed", func() bool { return p.autoFetch.timer != nil })
	if p.autoFetch.paused || p.autoFetch.failures != 0 || kernel.fetches.Load() != 1 {
		t.Fatalf("paused=%v pausedRepoKey=%q failures=%d timer=%v fetches=%d",
			p.autoFetch.paused, p.autoFetch.pausedRepoKey, p.autoFetch.failures, p.autoFetch.timer != nil, kernel.fetches.Load())
	}
}

type gatedAutoFetchKernel struct {
	gitKernel
	mu             sync.Mutex
	fetchGates     []chan struct{}
	gatesByRoot    map[string]chan struct{}
	errByRoot      map[string]error
	ignoreCancel   map[string]bool
	cancelledRoots []string
	fetchedRoots   []string
	fetchCount     atomic.Int32
	lastFetchOp    string
	statusReads    map[string][]string
}

// A root-status publication or rediscovery can read the same repositories
// while a fetch is pending. Attribute reads to the operation that requested them.
func (k *gatedAutoFetchKernel) recordStatus(ctx context.Context, root string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.statusReads != nil {
		id := core.OriginOf(ctx).Operation
		k.statusReads[id] = append(k.statusReads[id], filepath.Clean(root))
	}
}

func (k *gatedAutoFetchKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	k.recordStatus(ctx, root)
	return k.gitKernel.GitStatus(ctx, root)
}

func (k *gatedAutoFetchKernel) GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error) {
	k.recordStatus(ctx, root)
	return k.gitKernel.GitStatusWithIgnored(ctx, root)
}

func (k *gatedAutoFetchKernel) GitFetch(ctx context.Context, root string, _ *core.GitFetchOptions) error {
	k.fetchCount.Add(1)
	k.mu.Lock()
	var gate chan struct{}
	if g, ok := k.gatesByRoot[filepath.Clean(root)]; ok {
		gate = g
	} else if len(k.fetchGates) > 0 {
		gate = k.fetchGates[0]
		k.fetchGates = k.fetchGates[1:]
	}
	err := k.errByRoot[filepath.Clean(root)]
	ignoreCancel := k.ignoreCancel[filepath.Clean(root)]
	k.lastFetchOp = core.OriginOf(ctx).Operation
	k.fetchedRoots = append(k.fetchedRoots, filepath.Clean(root))
	k.mu.Unlock()
	if gate != nil {
		if ignoreCancel {
			<-gate
		} else {
			select {
			case <-ctx.Done():
				k.mu.Lock()
				k.cancelledRoots = append(k.cancelledRoots, filepath.Clean(root))
				k.mu.Unlock()
				return ctx.Err()
			case <-gate:
			}
		}
	}
	return err
}

func (k *gatedAutoFetchKernel) wasCancelled(root string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Contains(k.cancelledRoots, filepath.Clean(root))
}

func (k *gatedAutoFetchKernel) fetchedRootCount(root string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	target := filepath.Clean(root)
	n := 0
	for _, r := range k.fetchedRoots {
		if r == target {
			n++
		}
	}
	return n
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

	for _, tc := range []struct {
		name       string
		failAt     int
		wantReload bool
	}{
		{"AuthFailureOnFirstRepoSkipsStatusReload", 1, false},
		{"AuthFailureAfterSuccessReloadsStatus", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := newWorkspaceFolder(t, "alpha", "beta")
			k := &gatedAutoFetchKernel{
				gitKernel:   gitKernel{Client: core.NewClient()},
				statusReads: make(map[string][]string),
			}
			h := newHarness(t, k)
			p := h.openWorkspaceFolder(parent)
			h.awaitWithin(autoFetchTestTimeout, "two workspace repositories", func() bool {
				return p.git.loaded && len(p.workspaceRepositories()) == 2
			})
			targets := h.app.autoFetchEnabledTargets(p)
			if len(targets) != 2 {
				t.Fatalf("got %d fetch targets, want 2", len(targets))
			}
			failed := targets[tc.failAt-1]
			k.mu.Lock()
			k.errByRoot = map[string]error{
				filepath.Clean(failed.repo.root): &core.Error{Code: core.CodeGitAuthenticationFailed, Message: "auth failed"},
			}
			k.mu.Unlock()
			// An independent workspace refresh can read both repositories while
			// the fetch is pending. Exercise that overlap without relying on OS watches.
			fetch, refresh := operation{id: core.NewOperation()}, operation{id: core.NewOperation()}
			h.app.within(fetch, func(a *App) { a.setGitAutoFetch(true, 0) })
			h.app.within(refresh, func(a *App) { a.refreshNestedRepoStatuses(p) })
			h.awaitWithin(autoFetchTestTimeout, "paused on auth failure", func() bool { return p.autoFetch.paused })
			h.settle()

			if got := k.fetchCount.Load(); got != int32(tc.failAt) || p.autoFetch.pausedRepoKey != failed.key {
				t.Fatalf("paused after %d fetches on %q, want %d on %q", got, p.autoFetch.pausedRepoKey, tc.failAt, failed.key)
			}
			k.mu.Lock()
			defer k.mu.Unlock()
			if k.lastFetchOp != fetch.id {
				t.Fatalf("fetch operation = %q, want %q", k.lastFetchOp, fetch.id)
			}
			roots := []string{filepath.Clean(targets[0].repo.root), filepath.Clean(targets[1].repo.root)}
			slices.Sort(roots)
			for _, op := range []operation{refresh, fetch} {
				want := roots
				if op.id == fetch.id && !tc.wantReload {
					want = nil
				}
				got := k.statusReads[op.id]
				slices.Sort(got)
				if !slices.Equal(got, want) {
					t.Fatalf("status reads for operation %s after %d successes = %q, want %q", op.id, tc.failAt-1, got, want)
				}
			}
		})
	}
}

func TestAutoFetchSkipsDisabledRepositoriesAndResumesWhenReEnabled(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	pushRemoteOnlyBranch(t, addBareRemote(t, alpha))
	pushRemoteOnlyBranch(t, addBareRemote(t, beta))

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.awaitWithin(autoFetchTestTimeout, "workspace repositories", func() bool {
		return p.git.loaded && len(p.workspaceRepositories()) == 2
	})
	_, alphaKey := workspaceRepoRoot(t, p, "alpha")
	_, betaKey := workspaceRepoRoot(t, p, "beta")
	h.awaitWithin(autoFetchTestTimeout, "published auto-fetch repos", func() bool {
		return len(h.app.autoFetchReposSnapshot()) == 2
	})

	h.app.setGitAutoFetchRepoEnabled(betaKey, false)
	h.app.setGitAutoFetch(true, 0)
	h.awaitWithin(autoFetchTestTimeout, "alpha background fetch", func() bool {
		return !p.autoFetch.ended.IsZero() && p.autoFetch.timer != nil
	})
	if !fetched(t, alpha) {
		t.Fatal("enabled repository alpha was not fetched")
	}
	if fetched(t, beta) {
		t.Fatal("disabled repository beta was fetched")
	}
	flushed := false
	h.app.flushSettings(autoFetchTestTimeout, func() { flushed = true })
	h.awaitWithin(autoFetchTestTimeout, "settings flushed", func() bool { return flushed })
	var saved settings
	if found, err := h.app.store.Load(settingsFile, &saved); err != nil || !found {
		t.Fatalf("reload settings: found=%v err=%v", found, err)
	}
	if !slices.Contains(saved.GitAutoFetchDisabledRepos, betaKey) {
		t.Fatalf("saved GitAutoFetchDisabledRepos = %v, want %q", saved.GitAutoFetchDisabledRepos, betaKey)
	}

	// Re-enabling beta fetches it without waiting for the next interval.
	h.app.setGitAutoFetchRepoEnabled(betaKey, true)
	h.awaitWithin(autoFetchTestTimeout, "re-enabled beta background fetch", func() bool {
		return fetched(t, beta) && p.autoFetch.cancel == nil
	})

	// Disabling every repository stops arming the timer.
	h.app.setGitAutoFetchRepoEnabled(alphaKey, false)
	h.app.setGitAutoFetchRepoEnabled(betaKey, false)
	h.settle()
	if p.autoFetch.timer != nil || p.autoFetch.planning {
		t.Fatalf("expected no active timer or plan when all repositories are disabled: timer=%v planning=%v", p.autoFetch.timer != nil, p.autoFetch.planning)
	}

	// Resetting clears exclusions and arms background fetch again.
	h.app.resetGitAutoFetchRepos()
	h.awaitWithin(autoFetchTestTimeout, "auto-fetch re-armed after reset", func() bool {
		return len(h.app.settings.GitAutoFetchDisabledRepos) == 0 && (p.autoFetch.timer != nil || p.autoFetch.cancel != nil || p.autoFetch.planning)
	})

	// Closing the project clears the published repository snapshot.
	h.app.disposeProject(p)
	if repos := h.app.autoFetchReposSnapshot(); len(repos) != 0 {
		t.Fatalf("autoFetchReposSnapshot() after disposeProject = %+v, want empty", repos)
	}
}

func TestAutoFetchDisabledRepoAuthErrorRaceDoesNotPause(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	addBareRemote(t, alpha)
	addBareRemote(t, beta)

	gate := make(chan struct{})
	closed := false
	release := func() {
		if !closed {
			closed = true
			close(gate)
		}
	}
	defer release()

	k := &gatedAutoFetchKernel{
		gitKernel:    gitKernel{Client: core.NewClient()},
		gatesByRoot:  map[string]chan struct{}{},
		errByRoot:    map[string]error{},
		ignoreCancel: map[string]bool{},
	}
	h := newHarness(t, k)
	p := h.openWorkspaceFolder(parent)
	h.awaitWithin(autoFetchTestTimeout, "workspace repositories", func() bool {
		return p.git.loaded && len(p.workspaceRepositories()) == 2
	})
	alphaRoot, alphaKey := workspaceRepoRoot(t, p, "alpha")
	betaRoot, _ := workspaceRepoRoot(t, p, "beta")
	k.mu.Lock()
	k.gatesByRoot[filepath.Clean(alphaRoot)] = gate
	k.ignoreCancel[filepath.Clean(alphaRoot)] = true
	k.errByRoot[filepath.Clean(alphaRoot)] = &core.Error{Code: core.CodeGitAuthenticationFailed, Message: "Authentication failed"}
	k.mu.Unlock()

	h.app.setGitAutoFetch(true, 0)
	h.awaitWithin(autoFetchTestTimeout, "alpha fetch started", func() bool {
		return k.fetchedRootCount(alphaRoot) == 1
	})

	// Disable alpha before its remote returns an authentication failure instead of context.Canceled.
	h.app.setGitAutoFetchRepoEnabled(alphaKey, false)
	release()

	h.awaitWithin(autoFetchTestTimeout, "beta fetched without pausing", func() bool {
		return k.fetchedRootCount(betaRoot) == 1 && p.autoFetch.cancel == nil && !p.autoFetch.ended.IsZero()
	})
	if p.autoFetch.paused || p.autoFetch.pausedRepoKey != "" || p.autoFetch.failures != 0 || h.app.notice != "" {
		t.Fatalf("unexpected pause/failure after disabled repo returned auth error: paused=%v key=%q failures=%d notice=%q",
			p.autoFetch.paused, p.autoFetch.pausedRepoKey, p.autoFetch.failures, h.app.notice)
	}
}

func TestAutoFetchDisablingInFlightRepositoryAbortsOnlyThatRepo(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	addBareRemote(t, alpha)
	addBareRemote(t, beta)

	gate := make(chan struct{})
	defer func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	}()
	k := &gatedAutoFetchKernel{
		gitKernel:   gitKernel{Client: core.NewClient()},
		gatesByRoot: map[string]chan struct{}{},
	}
	h := newHarness(t, k)
	p := h.openWorkspaceFolder(parent)
	h.awaitWithin(autoFetchTestTimeout, "workspace repositories", func() bool {
		return p.git.loaded && len(p.workspaceRepositories()) == 2
	})
	alphaRoot, alphaKey := workspaceRepoRoot(t, p, "alpha")
	betaRoot, _ := workspaceRepoRoot(t, p, "beta")
	k.mu.Lock()
	k.gatesByRoot[filepath.Clean(alphaRoot)] = gate
	k.mu.Unlock()

	h.app.setGitAutoFetch(true, 0)
	h.awaitWithin(autoFetchTestTimeout, "alpha fetch started", func() bool {
		return k.fetchedRootCount(alphaRoot) == 1
	})

	h.app.setGitAutoFetchRepoEnabled(alphaKey, false)
	h.awaitWithin(autoFetchTestTimeout, "alpha aborted and beta finished", func() bool {
		return k.wasCancelled(alphaRoot) && k.fetchedRootCount(betaRoot) == 1 && p.autoFetch.cancel == nil && !p.autoFetch.ended.IsZero()
	})
	if p.autoFetch.paused || p.autoFetch.failures != 0 {
		t.Fatalf("unexpected failure/pause state after disabling in-flight repo: paused=%v pausedRepoKey=%q failures=%d",
			p.autoFetch.paused, p.autoFetch.pausedRepoKey, p.autoFetch.failures)
	}
}

func TestAutoFetchDisablingAuthFailedRepositoryResumesRemainingRepos(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	addBareRemote(t, alpha)
	addBareRemote(t, beta)

	k := &gatedAutoFetchKernel{
		gitKernel: gitKernel{Client: core.NewClient()},
		errByRoot: map[string]error{},
	}
	h := newHarness(t, k)
	p := h.openWorkspaceFolder(parent)
	h.awaitWithin(autoFetchTestTimeout, "workspace repositories", func() bool {
		return p.git.loaded && len(p.workspaceRepositories()) == 2
	})
	alphaRoot, alphaKey := workspaceRepoRoot(t, p, "alpha")
	betaRoot, betaKey := workspaceRepoRoot(t, p, "beta")
	k.mu.Lock()
	k.errByRoot[filepath.Clean(alphaRoot)] = &core.Error{Code: core.CodeGitAuthenticationFailed, Message: "Authentication failed"}
	k.mu.Unlock()

	h.app.setGitAutoFetch(true, 0)
	h.awaitWithin(autoFetchTestTimeout, "paused on alpha auth failure", func() bool {
		return p.autoFetch.paused && p.autoFetch.pausedRepoKey == alphaKey
	})

	repos := h.app.autoFetchReposSnapshot()
	var alphaSnap, betaSnap settingswindow.GitAutoFetchRepo
	for _, r := range repos {
		switch r.Key {
		case alphaKey:
			alphaSnap = r
		case betaKey:
			betaSnap = r
		}
	}
	if !alphaSnap.AuthPaused || betaSnap.AuthPaused {
		t.Fatalf("unexpected AuthPaused snapshot: alpha=%+v beta=%+v", alphaSnap, betaSnap)
	}

	h.app.setGitAutoFetchRepoEnabled(alphaKey, false)
	h.awaitWithin(autoFetchTestTimeout, "resumed and fetched beta", func() bool {
		return !p.autoFetch.paused && p.autoFetch.pausedRepoKey == "" && k.fetchedRootCount(betaRoot) == 1 && p.autoFetch.cancel == nil
	})
	for _, r := range h.app.autoFetchReposSnapshot() {
		if r.AuthPaused {
			t.Fatalf("expected AuthPaused cleared after disabling %s, got %+v", alphaKey, r)
		}
	}
}

func TestAutoFetchDisabledReposBoundedAndRemoteScoped(t *testing.T) {
	if got := normalizeAutoFetchDisabledRepos(nil); got != nil {
		t.Fatalf("normalize(nil) = %v, want nil", got)
	}
	raw := make([]string, 0, gitAutoFetchMaxDisabledRepos+10)
	raw = append(raw, "  ", "")
	for i := 0; i < gitAutoFetchMaxDisabledRepos+5; i++ {
		raw = append(raw, fmt.Sprintf("/repo/%d", i))
	}
	raw = append(raw, " /repo/0 ") // re-disabled entry stays at tail
	got := normalizeAutoFetchDisabledRepos(raw)
	if len(got) != gitAutoFetchMaxDisabledRepos {
		t.Fatalf("len = %d, want %d", len(got), gitAutoFetchMaxDisabledRepos)
	}
	if got[len(got)-1] != "/repo/0" {
		t.Fatalf("tail = %q, want /repo/0", got[len(got)-1])
	}
	if slices.Contains(got, "/repo/1") {
		t.Fatalf("expected oldest entry /repo/1 to be evicted")
	}

	localKey := branchOrgRepoKey(nil, "/srv/app")
	remoteProj := &project{root: "/placeholder", remote: &remoteProject{connectionID: "conn-1"}}
	remoteKey := branchOrgRepoKey(remoteProj, "/srv/app")
	if localKey == remoteKey || !strings.HasPrefix(remoteKey, "remote:conn-1:") {
		t.Fatalf("remote key not scoped: local=%q remote=%q", localKey, remoteKey)
	}
}

func TestAutoFetchDisabledReposSyncsAcrossTabs(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	tab2 := h.app.sessions.active
	if tab2 == h.app {
		t.Fatal("expected second tab to be active")
	}
	key := branchOrgRepoKey(nil, filepath.Join(alpha, "nested"))
	h.app.setGitAutoFetchRepoEnabled(key, false)
	if !tab2.isAutoFetchRepoKeyDisabled(key) || !slices.Contains(tab2.settings.GitAutoFetchDisabledRepos, key) {
		t.Fatalf("tab2 missing disabled repo key %q: %v", key, tab2.settings.GitAutoFetchDisabledRepos)
	}
	cloned := h.app.settings.clone()
	cloned.GitAutoFetchDisabledRepos[0] = "mutated"
	if h.app.settings.GitAutoFetchDisabledRepos[0] != key {
		t.Fatal("settings.clone() did not detach GitAutoFetchDisabledRepos")
	}
}

func TestAutoFetchResetReposWithActiveTimerResumesImmediately(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	alpha, beta := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	pushRemoteOnlyBranch(t, addBareRemote(t, alpha))
	pushRemoteOnlyBranch(t, addBareRemote(t, beta))

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.awaitWithin(autoFetchTestTimeout, "workspace repositories", func() bool {
		return p.git.loaded && len(p.workspaceRepositories()) == 2
	})
	_, betaKey := workspaceRepoRoot(t, p, "beta")

	h.app.setGitAutoFetchRepoEnabled(betaKey, false)
	h.app.setGitAutoFetch(true, 0)
	h.awaitWithin(autoFetchTestTimeout, "alpha fetched with active timer", func() bool {
		return !p.autoFetch.ended.IsZero() && p.autoFetch.timer != nil && p.autoFetch.cancel == nil && !p.autoFetch.planning
	})
	if fetched(t, beta) {
		t.Fatal("disabled repository beta was fetched before reset")
	}

	// Resetting clears beta's exclusion and must immediately fetch beta even though alpha's timer is armed.
	h.app.resetGitAutoFetchRepos()
	h.awaitWithin(autoFetchTestTimeout, "beta fetched immediately after reset", func() bool {
		return fetched(t, beta) && !p.autoFetch.ended.IsZero() && p.autoFetch.timer != nil && p.autoFetch.cancel == nil && !p.autoFetch.planning
	})
	if len(h.app.settings.GitAutoFetchDisabledRepos) != 0 {
		t.Fatalf("GitAutoFetchDisabledRepos = %v, want empty", h.app.settings.GitAutoFetchDisabledRepos)
	}

	// Resetting only unrelated exclusions must not disturb the armed timer or reset ended.
	endedBefore := p.autoFetch.ended
	genBefore := p.autoFetch.gen
	h.app.setGitAutoFetchRepoEnabled(branchOrgRepoKey(nil, filepath.Join(t.TempDir(), "unrelated")), false)
	h.app.resetGitAutoFetchRepos()
	if !p.autoFetch.ended.Equal(endedBefore) || p.autoFetch.gen != genBefore {
		t.Fatalf("reset of unrelated key disrupted active schedule: ended %v -> %v, gen %d -> %d",
			endedBefore, p.autoFetch.ended, genBefore, p.autoFetch.gen)
	}
}

func TestAutoFetchPublishReposRootSameNameSubtitle(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "app")
	nested := filepath.Join(parent, "app")
	requireTestGit(t)
	for _, dir := range []string{parent, nested} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "init")
		gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "README.md")
		gitRun(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "initial")
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.open(parent)
	p := h.app.project
	h.awaitWithin(autoFetchTestTimeout, "workspace repositories", func() bool {
		return p.git.loaded && len(p.workspaceRepositories()) == 2
	})
	h.awaitWithin(autoFetchTestTimeout, "published auto-fetch repos", func() bool {
		return len(h.app.autoFetchReposSnapshot()) == 2
	})

	ownID := p.ownID()
	rootRepo, nestedRepo := workspaceRepository{}, workspaceRepository{}
	for _, repo := range p.workspaceRepositories() {
		if repo.id == ownID {
			rootRepo = repo
		} else {
			nestedRepo = repo
		}
	}
	if rootRepo.root == "" || nestedRepo.root == "" {
		t.Fatalf("expected root and nested repos, got %+v", p.workspaceRepositories())
	}
	rootKey := branchOrgRepoKey(p, rootRepo.root)
	nestedKey := branchOrgRepoKey(p, nestedRepo.root)
	var rootSnap, nestedSnap settingswindow.GitAutoFetchRepo
	for _, snap := range h.app.autoFetchReposSnapshot() {
		switch snap.Key {
		case rootKey:
			rootSnap = snap
		case nestedKey:
			nestedSnap = snap
		}
	}
	if rootSnap.Name != "app" || rootSnap.Path != rootRepo.root || rootSnap.Path == "." {
		t.Fatalf("root snapshot = %+v, want Name=%q Path=%q (not \".\")", rootSnap, "app", rootRepo.root)
	}
	if nestedSnap.Name != "app" || nestedSnap.Path != nestedRepo.root {
		t.Fatalf("nested snapshot = %+v, want Name=%q Path=%q", nestedSnap, "app", nestedRepo.root)
	}
}
