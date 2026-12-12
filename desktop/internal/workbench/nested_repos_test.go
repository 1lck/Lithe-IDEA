package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

type countingDiscoveryKernel struct {
	gitKernel
	discoverCalls atomic.Int64
	override      func(context.Context, string) (core.WorkspaceRepositoriesResult, error)
}

func (k *countingDiscoveryKernel) DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
	k.discoverCalls.Add(1)
	if k.override != nil {
		return k.override(ctx, root)
	}
	return k.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
}

type resyncSearchWatch struct{}

func (*resyncSearchWatch) Changes([]string) app.DirectoryChanges {
	return app.DirectoryChanges{Resync: true}
}
func (*resyncSearchWatch) Close() {}

func openNestedObservationWorkspace(t *testing.T, kernel *countingDiscoveryKernel) (*harness, *project, string) {
	t.Helper()
	requireTestGit(t)
	parent := t.TempDir()
	initNestedTestRepo(t, parent, "parent.txt", "initial parent")
	initNestedTestRepo(t, filepath.Join(parent, "sub"), "sub.txt", "initial sub")

	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
	h.app.worktreePace = quickWorktreePace
	h.open(parent)
	p := h.app.project
	h.settleUntil("initial nested repository discovery and metadata observation", func() bool {
		return p.git.isRepository() && p.indexing.loaded && p.nested.grouped &&
			p.observe.metadata != nil && !p.observe.running
	})
	h.settleChain()
	return h, p, parent
}

// Once initial repository discovery has completed, publishing Git status, editing ordinary files,
// and writing .git/index must not re-run workspace.repositories (#2889).
func TestNestedRepoDiscoverySkipsGitStatusPublishedAndOrdinaryEdits(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, parent := openNestedObservationWorkspace(t, kernel)

	// Stage a change in the nested repo first so we also verify status refreshes keep working.
	if err := os.WriteFile(filepath.Join(parent, "sub", "sub.txt"), []byte("dirty sub\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel.discoverCalls.Store(0)

	// 1. gitStatusPublished and reloadGit must reuse cached discovery while still refreshing
	//    nested repository statuses.
	h.app.gitStatusPublished(p)
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("gitStatusPublished called workspace.repositories %d times, want 0", got)
	}
	h.app.reloadGit(p)
	h.settleUntil("nested repo dirty status refreshed via cached discovery", func() bool {
		return len(p.changesOf("sub")) == 1
	})
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("reloadGit called workspace.repositories %d times, want 0", got)
	}

	// 2. Ordinary working-tree file edits must not trigger workspace.repositories.
	if err := os.WriteFile(filepath.Join(parent, "parent.txt"), []byte("edited parent\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reportWorktreeChanges(h, p, "parent.txt", "sub/sub.txt")
	h.settleUntil("edited parent.txt reflected in Git status", func() bool {
		return listsChange(p, "parent.txt")
	})
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("ordinary file edits called workspace.repositories %d times, want 0", got)
	}

	// 3. Staging (.git/index write) must not trigger workspace.repositories.
	gitRun(t, parent, "add", "parent.txt")
	h.settleUntil("staged parent.txt reflected in Git status", func() bool {
		return p.git.stagedCount() == 1
	})
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf(".git/index write called workspace.repositories %d times, want 0", got)
	}
}

func TestNestedRepoDiscoveryTriggersOnStructuralAndIgnoreChanges(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, parent := openNestedObservationWorkspace(t, kernel)

	// 1. Directory add triggers re-discovery and picks up the new nested repo.
	kernel.discoverCalls.Store(0)
	added := filepath.Join(parent, "added")
	initNestedTestRepo(t, added, "added.txt", "initial added")
	reportWorktreeChanges(h, p, "added")
	h.settleUntil("added nested repo discovered", func() bool {
		return slices.Equal(nestedRepoIDs(p), []string{"added", "sub"}) && kernel.discoverCalls.Load() >= 1
	})
	// Wait for build/tree background observers triggered by reportWorktreeChanges before
	// deleting `added`, because Windows refuses RemoveAll while a scan still holds it.
	h.settleChain()

	// 2. Directory removal triggers re-discovery and drops the removed nested repo.
	kernel.discoverCalls.Store(0)
	if err := os.RemoveAll(added); err != nil {
		t.Fatal(err)
	}
	reportWorktreeChanges(h, p, "added")
	h.settleUntil("removed nested repo pruned", func() bool {
		return slices.Equal(nestedRepoIDs(p), []string{"sub"}) && kernel.discoverCalls.Load() >= 1
	})

	// 3. .git/index writes inside nested repos must not trigger re-discovery, whereas
	//    .git/HEAD, .git/config, .git/info/exclude, .git/worktrees, and .git creation must.
	kernel.discoverCalls.Store(0)
	reportWorktreeChanges(h, p, "sub/.git/index", "sub/.git/index.lock", "sub/.git/COMMIT_EDITMSG")
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("nested .git index writes called workspace.repositories %d times, want 0", got)
	}

	for _, rel := range []string{
		"sub/.git/HEAD",
		"sub/.git/config",
		"sub/.git/info/exclude",
		"sub/.git/worktrees/wt1",
		"sub/.git",
	} {
		kernel.discoverCalls.Store(0)
		reportWorktreeChanges(h, p, rel)
		h.settleUntil("structural git change "+rel+" triggers discovery", func() bool {
			return kernel.discoverCalls.Load() == 1
		})
	}

	// 4. Watcher overflow / resync triggers re-discovery.
	kernel.discoverCalls.Store(0)
	slot := &documentWatch{}
	slot.finish(&resyncSearchWatch{}, nil)
	slot.state()
	replaceSearchWatchForTest(p, slot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, slot)
	h.settleUntil("watcher resync triggers discovery", func() bool {
		return kernel.discoverCalls.Load() == 1
	})
}

func TestNestedRepoDiscoveryActivationFallbackIsBounded(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	requireTestGit(t)
	parent := t.TempDir()
	initNestedTestRepo(t, parent, "parent.txt", "initial parent")
	initNestedTestRepo(t, filepath.Join(parent, "sub"), "sub.txt", "initial sub")

	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
	h.app.worktreePace = quickWorktreePace
	h.app.now = func() time.Time { return now }
	h.open(parent)
	p := h.app.project
	h.settleUntil("initial discovery ready", func() bool {
		return p.git.isRepository() && p.indexing.loaded && p.nested.grouped &&
			p.observe.metadata != nil && !p.observe.running
	})
	h.settleChain()
	kernel.discoverCalls.Store(0)

	// Rapid focus toggle within the debounce window must not spam workspace.repositories.
	now = now.Add(5 * time.Second)
	h.config.OnFocusLost()
	h.config.OnActivate()
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("rapid window activation called workspace.repositories %d times, want 0", got)
	}

	// Once the cooldown elapses, activating the window runs fallback discovery once.
	now = now.Add(nestedRepoActivationInterval)
	h.config.OnFocusLost()
	h.config.OnActivate()
	h.settleUntil("activation fallback triggers discovery", func() bool {
		return kernel.discoverCalls.Load() == 1
	})

	// Another immediate toggle stays debounced.
	h.config.OnFocusLost()
	h.config.OnActivate()
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 1 {
		t.Fatalf("immediate repeat activation called workspace.repositories %d times, want 1", got)
	}
}

func TestNestedRepoDiscoveryParentMetadataExcludeAndIndex(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, parent := openNestedObservationWorkspace(t, kernel)
	if p.observe.metadata == nil {
		t.Fatal("missing git metadata observation context")
	}

	// Plain index write via metadata watcher must not trigger repository re-discovery.
	kernel.discoverCalls.Store(0)
	h.app.finishGitObservation(p, gitChangeScope{
		status: true,
		nestedStructural: gitMetadataPathsAffectRepos(*p.observe.metadata, []string{
			filepath.Join(p.observe.metadata.GitDirectory, "index"),
			filepath.Join(p.observe.metadata.GitDirectory, "index.lock"),
		}, []core.GitMetadataEvent{{Kind: "metadata", IndexOnly: true}, {Kind: "metadata", IndexOnly: true}}, nil),
	})
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("metadata index write called workspace.repositories %d times, want 0", got)
	}

	// Changing .git/info/exclude via metadata watcher must trigger repository re-discovery.
	excludePath := filepath.Join(p.observe.metadata.GitCommonDirectory, "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, []byte("sub/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.finishGitObservation(p, gitChangeScope{
		status:           true,
		history:          true,
		nestedStructural: gitMetadataPathsAffectRepos(*p.observe.metadata, []string{excludePath}, []core.GitMetadataEvent{{Kind: "metadata"}}, nil),
	})
	h.settleUntil("info/exclude metadata change triggers discovery", func() bool {
		return kernel.discoverCalls.Load() == 1
	})
	_ = parent
}

func TestNestedRepoDiscoveryLogsAndSurfacesTruncation(t *testing.T) {
	requireTestGit(t)
	parent := t.TempDir()
	initNestedTestRepo(t, parent, "parent.txt", "initial parent")
	initNestedTestRepo(t, filepath.Join(parent, "sub"), "sub.txt", "initial sub")

	logger := &treeRecordingLog{}
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	kernel.override = func(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
		res, err := kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
		res.Truncated = true
		return res, err
	}

	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.app.logSink = logger
	h.app.delays = logDelays{}
	h.open(parent)
	p := h.app.project
	h.settleUntil("truncated discovery settled", func() bool {
		return p.nested.discoveredOnce && p.nested.grouped
	})

	if !p.nested.truncated || p.nested.maxDirectories != 4096 || p.nested.maxDepth != 16 {
		t.Fatalf("unexpected truncation state: truncated=%v maxDirectories=%d maxDepth=%d",
			p.nested.truncated, p.nested.maxDirectories, p.nested.maxDepth)
	}

	truncationLogs := func() int {
		logger.mu.Lock()
		defer logger.mu.Unlock()
		count := 0
		for _, ev := range logger.events {
			if ev.Event == backgroundFailedEvent && ev.Level == core.LevelWarn && ev.Fields["operation"] == "workspace_repositories_truncated" {
				count++
			}
		}
		return count
	}
	if got := truncationLogs(); got != 1 {
		t.Fatalf("truncation log count = %d, want 1", got)
	}

	// Re-running discovery while still truncated must not spam duplicate logs.
	h.app.loadNestedRepos(p)
	h.settle()
	if got := truncationLogs(); got != 1 {
		t.Fatalf("repeat truncated discovery emitted %d logs, want 1", got)
	}

	h.click(center(h.button(itemCommit)))
	h.settle()
	wantText := i18n.SharedFormat(h.app.language(), "desktop.nested.discoveryTruncated", map[string]string{
		"maxDirectories": "4096",
		"maxDepth":       "16",
	})
	if !h.shows(wantText) {
		t.Fatalf("Commit tool window did not show truncation notice %q", wantText)
	}
}

func TestNestedRepoInvalidateWhileDiscoveringSchedulesRerun(t *testing.T) {
	requireTestGit(t)
	parent := t.TempDir()
	initNestedTestRepo(t, parent, "parent.txt", "initial parent")
	initNestedTestRepo(t, filepath.Join(parent, "sub"), "sub.txt", "initial sub")

	inFlight := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unlock)

	var callCount atomic.Int64
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	kernel.override = func(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
		if n := callCount.Add(1); n == 2 {
			close(inFlight)
			select {
			case <-release:
			case <-ctx.Done():
				return core.WorkspaceRepositoriesResult{}, ctx.Err()
			}
		}
		return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
	}

	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
	h.open(parent)
	p := h.app.project
	h.settleUntil("initial discovery ready", func() bool {
		return p.nested.discoveredOnce && p.nested.grouped && !p.nested.discovering
	})

	// Trigger an in-flight discovery and add a nested repo before invalidating mid-flight.
	h.app.loadNestedRepos(p)
	select {
	case <-inFlight:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for in-flight discovery")
	}

	initNestedTestRepo(t, filepath.Join(parent, "late"), "late.txt", "initial late")
	p.nested.invalidateDiscovery()
	if !p.nested.discoveryPending {
		t.Fatal("invalidateDiscovery while discovering did not mark discoveryPending")
	}

	unlock()
	h.settleUntil("pending re-discovery picked up late nested repo", func() bool {
		return !p.nested.discovering && kernel.discoverCalls.Load() >= 3 &&
			slices.Equal(nestedRepoIDs(p), []string{"late", "sub"})
	})

	// Entering safe mode mid-flight must clear discoveryPending without re-running discovery.
	blocked := make(chan struct{})
	releaseSafe := make(chan struct{})
	var releaseSafeOnce sync.Once
	unlockSafe := func() { releaseSafeOnce.Do(func() { close(releaseSafe) }) }
	t.Cleanup(unlockSafe)

	kernel.discoverCalls.Store(0)
	kernel.override = func(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
		if kernel.discoverCalls.Load() == 1 {
			close(blocked)
			select {
			case <-releaseSafe:
			case <-ctx.Done():
				return core.WorkspaceRepositoriesResult{}, ctx.Err()
			}
		}
		return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
	}
	h.app.loadNestedRepos(p)
	select {
	case <-blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for safe-mode test discovery")
	}

	h.app.applyProjectTrust(p, false)
	if !p.nested.discoveryPending {
		t.Fatal("expected invalidateDiscovery during safe-mode switch to mark pending before completion")
	}
	unlockSafe()
	h.settle()
	if p.nested.discoveryPending {
		t.Fatal("safe mode completion did not clear discoveryPending")
	}
	if got := kernel.discoverCalls.Load(); got != 1 {
		t.Fatalf("safe mode re-ran discovery: discoverCalls = %d, want 1", got)
	}
}
