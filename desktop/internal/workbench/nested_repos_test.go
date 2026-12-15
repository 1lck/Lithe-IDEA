package workbench

import (
	"context"
	"fmt"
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
	overrideMu    sync.RWMutex
	override      func(context.Context, string) (core.WorkspaceRepositoriesResult, error)
}

func (k *countingDiscoveryKernel) setOverride(fn func(context.Context, string) (core.WorkspaceRepositoriesResult, error)) {
	k.overrideMu.Lock()
	k.override = fn
	k.overrideMu.Unlock()
}

func (k *countingDiscoveryKernel) DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
	k.discoverCalls.Add(1)
	k.overrideMu.RLock()
	fn := k.override
	k.overrideMu.RUnlock()
	if fn != nil {
		return fn(ctx, root)
	}
	return k.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
}

type controlledDirectoryWatch struct {
	mu     sync.Mutex
	names  []string
	resync bool
	closed bool
}

func (w *controlledDirectoryWatch) Changes([]string) app.DirectoryChanges {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := app.DirectoryChanges{Names: w.names, Resync: w.resync}
	w.names = nil
	w.resync = false
	return out
}

func (w *controlledDirectoryWatch) Close() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
}

func (w *controlledDirectoryWatch) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func nestedDiscoverySettled(p *project) bool {
	return p.nested.discoveredOnce &&
		p.nested.grouped &&
		!p.nested.discovering &&
		!p.nested.discoveryPending &&
		!p.nested.dirCheckRunning &&
		len(p.nested.dirCheckPending) == 0
}

func nestedDiscoveryState(p *project) string {
	return fmt.Sprintf(
		"discoveredOnce=%v grouped=%v discovering=%v discoveryPending=%v dirCheckRunning=%v dirCheckPending=%d repos=%v",
		p.nested.discoveredOnce,
		p.nested.grouped,
		p.nested.discovering,
		p.nested.discoveryPending,
		p.nested.dirCheckRunning,
		len(p.nested.dirCheckPending),
		nestedRepoIDs(p),
	)
}

func awaitNestedDiscoveryStage(t *testing.T, h *harness, p *project, stage string, condition func() bool) {
	t.Helper()
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("pump before stage %q: %v", stage, err)
	}
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for {
		if condition() {
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump after stage %q: %v", stage, err)
			}
			return
		}
		select {
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump during stage %q: %v", stage, err)
			}
		case <-deadline.C:
			t.Fatalf("timed out in stage %q: %s (%s)", stage, nestedDiscoveryState(p), h.taskState())
		}
	}
}

func awaitNestedChannelOrWake(t *testing.T, h *harness, p *project, stage string, ch <-chan struct{}) {
	t.Helper()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ch:
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump after stage %q: %v", stage, err)
			}
			return
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump during stage %q: %v", stage, err)
			}
		case <-deadline.C:
			t.Fatalf("timed out in stage %q: %s (%s)", stage, nestedDiscoveryState(p), h.taskState())
		}
	}
}

// silenceWorkspaceFolderWatches replaces native folder watches with quiet synthetic handles
// so OS directory notifications from test setup/teardown cannot race with injected watch batches.
func silenceWorkspaceFolderWatches(t *testing.T, h *harness, p *project) {
	t.Helper()
	for _, slot := range p.tree.watches {
		slot.close()
	}
	treeSlot := &documentWatch{}
	treeSlot.finish(&controlledDirectoryWatch{}, nil)
	treeSlot.state()
	p.tree.watches = map[string]*documentWatch{"": treeSlot}

	searchSlot := &documentWatch{}
	searchSlot.finish(&controlledDirectoryWatch{}, nil)
	searchSlot.state()
	replaceSearchWatchForTest(p, searchSlot)
	p.search.watchReady, p.search.watchAvailable = true, true

	h.settle()
	awaitNestedDiscoveryStage(t, h, p, "workspace folder watches silenced", func() bool {
		return nestedDiscoverySettled(p)
	})
}

func reportTreeWatchChangesForTest(t *testing.T, h *harness, p *project, dir string, names ...string) {
	t.Helper()
	watch := &controlledDirectoryWatch{names: append([]string(nil), names...)}
	slot := &documentWatch{}
	slot.finish(watch, nil)
	slot.state()
	if p.tree.watches == nil {
		p.tree.watches = make(map[string]*documentWatch)
	}
	if prev := p.tree.watches[dir]; prev != nil && prev != slot {
		prev.close()
	}
	p.tree.watches[dir] = slot
	t.Cleanup(slot.close)
	h.app.drainTreeWatch(p, dir, slot)
}

func addNestedRepoAndSettle(t *testing.T, kernel *countingDiscoveryKernel, h *harness, p *project, parent string) string {
	t.Helper()
	kernel.discoverCalls.Store(0)
	added := filepath.Join(parent, "added")
	initNestedTestRepo(t, added, "added.txt", "initial added")
	reportWorktreeChanges(h, p, "added")
	awaitNestedDiscoveryStage(t, h, p, "added nested repo discovered", func() bool {
		return slices.Equal(nestedRepoIDs(p), []string{"added", "sub"}) &&
			nestedDiscoverySettled(p) &&
			kernel.discoverCalls.Load() == 1
	})
	// Wait for build/tree background observers triggered by reportWorktreeChanges before
	// deleting `added`, because Windows refuses RemoveAll while a scan still holds it.
	h.settleChain()
	return added
}

func assertNestedIndexWritesDoNotRediscover(t *testing.T, kernel *countingDiscoveryKernel, h *harness, p *project) {
	t.Helper()
	kernel.discoverCalls.Store(0)
	reportWorktreeChanges(h, p, "sub/.git/index", "sub/.git/index.lock", "sub/.git/COMMIT_EDITMSG")
	h.settle()
	awaitNestedDiscoveryStage(t, h, p, "nested git index writes quiescent", func() bool {
		return nestedDiscoverySettled(p)
	})
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("nested .git index writes called workspace.repositories %d times, want 0", got)
	}
	if !slices.Equal(nestedRepoIDs(p), []string{"sub"}) {
		t.Fatalf("nestedRepoIDs = %v, want [sub]", nestedRepoIDs(p))
	}
}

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
	awaitNestedDiscoveryStage(t, h, p, "initial nested repository discovery and metadata observation", func() bool {
		return p.git.isRepository() && p.indexing.loaded && nestedDiscoverySettled(p) &&
			slices.Equal(nestedRepoIDs(p), []string{"sub"}) &&
			p.observe.metadata != nil && !p.observe.running && len(p.observe.watches) > 0
	})
	h.settleChain()
	awaitNestedDiscoveryStage(t, h, p, "initial nested repository discovery quiescent", func() bool {
		return p.git.isRepository() && p.indexing.loaded && nestedDiscoverySettled(p) &&
			slices.Equal(nestedRepoIDs(p), []string{"sub"}) &&
			p.observe.metadata != nil && !p.observe.running && len(p.observe.watches) > 0
	})
	return h, p, parent
}

// Once initial repository discovery has completed, publishing Git status, editing ordinary files,
// and writing .git/index must not re-run workspace.repositories (#2889).
func TestNestedRepoDiscoverySkipsGitStatusPublishedAndOrdinaryEdits(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, parent := openNestedObservationWorkspace(t, kernel)
	// Silence workspace folder watches without touching p.observe.watches so git add still exercises
	// live .git metadata observation while OS folder events cannot race with injected batches.
	silenceWorkspaceFolderWatches(t, h, p)
	if !slices.Equal(nestedRepoIDs(p), []string{"sub"}) || !nestedDiscoverySettled(p) ||
		p.observe.metadata == nil || p.observe.running || len(p.observe.watches) == 0 {
		t.Fatalf("unexpected initial discovery/observation state: %s observeRunning=%v observeWatches=%d",
			nestedDiscoveryState(p), p.observe.running, len(p.observe.watches))
	}

	// Stage a change in the nested repo first so we also verify status refreshes keep working.
	if err := os.WriteFile(filepath.Join(parent, "sub", "sub.txt"), []byte("dirty sub\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel.discoverCalls.Store(0)

	// 1. gitStatusPublished and reloadGit must reuse cached discovery while still refreshing
	//    nested repository statuses.
	nestedStatusRev := p.nested.statusRevision
	h.app.gitStatusPublished(p)
	h.settle()
	awaitNestedDiscoveryStage(t, h, p, "gitStatusPublished quiescent", func() bool {
		return p.nested.statusRevision > nestedStatusRev && len(p.changesOf("sub")) == 1 && nestedDiscoverySettled(p)
	})
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("gitStatusPublished called workspace.repositories %d times, want 0", got)
	}
	gitRev := p.git.revision
	nestedStatusRev = p.nested.statusRevision
	h.app.reloadGit(p)
	awaitNestedDiscoveryStage(t, h, p, "nested repo dirty status refreshed via cached discovery", func() bool {
		return p.git.revision > gitRev && p.gitRead.generation == 0 && !p.gitRead.pending &&
			p.nested.statusRevision > nestedStatusRev && len(p.changesOf("sub")) == 1 && nestedDiscoverySettled(p)
	})
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("reloadGit called workspace.repositories %d times, want 0", got)
	}

	// 2. Ordinary working-tree file edits must not trigger workspace.repositories.
	if err := os.WriteFile(filepath.Join(parent, "parent.txt"), []byte("edited parent\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRev = p.git.revision
	reportWorktreeChanges(h, p, "parent.txt", "sub/sub.txt")
	awaitNestedDiscoveryStage(t, h, p, "edited parent.txt reflected in Git status", func() bool {
		return p.git.revision > gitRev && p.gitRead.generation == 0 && !p.gitRead.pending &&
			listsChange(p, "parent.txt") && nestedDiscoverySettled(p)
	})
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("ordinary file edits called workspace.repositories %d times, want 0", got)
	}

	// 3. Staging (.git/index write) must not trigger workspace.repositories.
	gitRun(t, parent, "add", "parent.txt")
	awaitNestedDiscoveryStage(t, h, p, "staged parent.txt reflected in Git status", func() bool {
		return p.git.stagedCount() == 1 && p.gitRead.generation == 0 && !p.gitRead.pending &&
			!p.observe.running && nestedDiscoverySettled(p)
	})
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf(".git/index write called workspace.repositories %d times, want 0", got)
	}
}

func TestNestedRepoDiscoveryTriggersOnStructuralAndIgnoreChanges(t *testing.T) {
	t.Run("directory add and remove", func(t *testing.T) {
		kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h, p, parent := openNestedObservationWorkspace(t, kernel)
		silenceWorkspaceFolderWatches(t, h, p)

		// 1. Directory add triggers re-discovery and picks up the new nested repo.
		added := addNestedRepoAndSettle(t, kernel, h, p, parent)

		// 2. Directory removal triggers re-discovery and drops the removed nested repo.
		kernel.discoverCalls.Store(0)
		if err := os.RemoveAll(added); err != nil {
			t.Fatal(err)
		}
		reportWorktreeChanges(h, p, "added")
		awaitNestedDiscoveryStage(t, h, p, "removed nested repo pruned", func() bool {
			return slices.Equal(nestedRepoIDs(p), []string{"sub"}) &&
				nestedDiscoverySettled(p) &&
				kernel.discoverCalls.Load() == 1
		})
	})

	t.Run("nested git index writes do not trigger discovery", func(t *testing.T) {
		kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h, p, _ := openNestedObservationWorkspace(t, kernel)
		silenceWorkspaceFolderWatches(t, h, p)

		if !slices.Equal(nestedRepoIDs(p), []string{"sub"}) || !nestedDiscoverySettled(p) {
			t.Fatalf("unexpected initial discovery state: %s", nestedDiscoveryState(p))
		}
		assertNestedIndexWritesDoNotRediscover(t, kernel, h, p)
	})

	t.Run("structural nested git changes trigger discovery", func(t *testing.T) {
		kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h, p, _ := openNestedObservationWorkspace(t, kernel)
		silenceWorkspaceFolderWatches(t, h, p)

		for _, rel := range []string{
			"sub/.git/HEAD",
			"sub/.git/config",
			"sub/.git/info/exclude",
			"sub/.git/worktrees/wt1",
			"sub/.git",
		} {
			kernel.discoverCalls.Store(0)
			reportWorktreeChanges(h, p, rel)
			awaitNestedDiscoveryStage(t, h, p, "structural git change "+rel+" triggers discovery", func() bool {
				return nestedDiscoverySettled(p) && kernel.discoverCalls.Load() == 1
			})
		}
	})

	t.Run("watcher resync triggers discovery", func(t *testing.T) {
		kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h, p, _ := openNestedObservationWorkspace(t, kernel)
		silenceWorkspaceFolderWatches(t, h, p)

		kernel.discoverCalls.Store(0)
		resyncWatch := &controlledDirectoryWatch{resync: true}
		slot := &documentWatch{}
		slot.finish(resyncWatch, nil)
		slot.state()
		replaceSearchWatchForTest(p, slot)
		t.Cleanup(slot.close)
		p.search.watchReady, p.search.watchAvailable = true, true
		h.app.drainProjectSearchWatch(p, slot)
		awaitNestedDiscoveryStage(t, h, p, "watcher resync triggers discovery", func() bool {
			return nestedDiscoverySettled(p) && kernel.discoverCalls.Load() == 1
		})
		if !resyncWatch.isClosed() {
			t.Fatal("watcher resync did not close superseded watch")
		}
		h.settle()
	})
}

func TestNestedRepoDiscoveryOverlappingRemovalWatchers(t *testing.T) {
	t.Run("in-flight removal queues second watcher discovery before index check", func(t *testing.T) {
		kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h, p, parent := openNestedObservationWorkspace(t, kernel)
		silenceWorkspaceFolderWatches(t, h, p)
		added := addNestedRepoAndSettle(t, kernel, h, p, parent)

		firstEntered := make(chan struct{})
		secondEntered := make(chan struct{})
		releaseFirst := make(chan struct{})
		releaseSecond := make(chan struct{})
		var firstEnterOnce, secondEnterOnce, releaseFirstOnce, releaseSecondOnce sync.Once
		unlockFirst := func() { releaseFirstOnce.Do(func() { close(releaseFirst) }) }
		unlockSecond := func() { releaseSecondOnce.Do(func() { close(releaseSecond) }) }
		t.Cleanup(func() {
			unlockFirst()
			unlockSecond()
		})
		var removalSeq atomic.Int64
		kernel.setOverride(func(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
			switch removalSeq.Add(1) {
			case 1:
				firstEnterOnce.Do(func() { close(firstEntered) })
				select {
				case <-releaseFirst:
				case <-ctx.Done():
					return core.WorkspaceRepositoriesResult{}, ctx.Err()
				}
			case 2:
				secondEnterOnce.Do(func() { close(secondEntered) })
				select {
				case <-releaseSecond:
				case <-ctx.Done():
					return core.WorkspaceRepositoriesResult{}, ctx.Err()
				}
			}
			return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
		})

		kernel.discoverCalls.Store(0)
		if err := os.RemoveAll(added); err != nil {
			t.Fatal(err)
		}

		// Entrypoint 1: recursive/search watch reports directory removal.
		reportWorktreeChanges(h, p, "added")
		awaitNestedChannelOrWake(t, h, p, "first removal discovery in flight", firstEntered)

		// Entrypoint 2: per-directory tree watch reports the same removal while discovery #1 is in flight.
		reportTreeWatchChangesForTest(t, h, p, "", "added")
		if !p.nested.discoveryPending {
			t.Fatalf("expected overlapping removal watch to mark discoveryPending: %s", nestedDiscoveryState(p))
		}

		// Release discovery #1; repo list already drops `added`, while queued discovery #2 starts.
		unlockFirst()
		awaitNestedChannelOrWake(t, h, p, "second removal discovery started", secondEntered)
		awaitNestedDiscoveryStage(t, h, p, "first removal discovery applied while second is blocked", func() bool {
			return slices.Equal(nestedRepoIDs(p), []string{"sub"})
		})
		if !p.nested.discovering || nestedDiscoverySettled(p) {
			t.Fatalf("expected removal phase still active while discovery #2 is in flight: %s", nestedDiscoveryState(p))
		}
		if got := kernel.discoverCalls.Load(); got != 2 {
			t.Fatalf("removal phase discoverCalls while second blocked = %d, want 2", got)
		}

		unlockSecond()
		awaitNestedDiscoveryStage(t, h, p, "second removal discovery settled", func() bool {
			return slices.Equal(nestedRepoIDs(p), []string{"sub"}) && nestedDiscoverySettled(p)
		})
		if got := kernel.discoverCalls.Load(); got != 2 {
			t.Fatalf("removal phase discoverCalls = %d, want 2", got)
		}

		kernel.setOverride(nil)
		assertNestedIndexWritesDoNotRediscover(t, kernel, h, p)
	})

	t.Run("late tree watch arrival runs dir-check discovery before index check", func(t *testing.T) {
		kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h, p, parent := openNestedObservationWorkspace(t, kernel)
		silenceWorkspaceFolderWatches(t, h, p)
		added := addNestedRepoAndSettle(t, kernel, h, p, parent)

		if err := os.RemoveAll(added); err != nil {
			t.Fatal(err)
		}
		kernel.discoverCalls.Store(0)

		// Entrypoint 1: search watch removes `added` completely before tree watch arrives.
		reportWorktreeChanges(h, p, "added")
		awaitNestedDiscoveryStage(t, h, p, "first removal discovery settled", func() bool {
			return slices.Equal(nestedRepoIDs(p), []string{"sub"}) && nestedDiscoverySettled(p)
		})
		if got := kernel.discoverCalls.Load(); got != 1 {
			t.Fatalf("first removal discoverCalls = %d, want 1", got)
		}

		secondEntered := make(chan struct{})
		releaseSecond := make(chan struct{})
		var secondEnterOnce, releaseSecondOnce sync.Once
		unlockSecond := func() { releaseSecondOnce.Do(func() { close(releaseSecond) }) }
		t.Cleanup(unlockSecond)
		var gated atomic.Bool
		kernel.setOverride(func(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
			if gated.CompareAndSwap(false, true) {
				secondEnterOnce.Do(func() { close(secondEntered) })
				select {
				case <-releaseSecond:
				case <-ctx.Done():
					return core.WorkspaceRepositoriesResult{}, ctx.Err()
				}
			}
			return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
		})

		// Entrypoint 2: late tree directory watch triggers background os.Stat dir check -> discovery #2.
		reportTreeWatchChangesForTest(t, h, p, "", "added")
		awaitNestedChannelOrWake(t, h, p, "late tree watch dir-check discovery started", secondEntered)
		if !p.nested.discovering || nestedDiscoverySettled(p) {
			t.Fatalf("expected dir-check discovery still active while blocked: %s", nestedDiscoveryState(p))
		}
		if got := kernel.discoverCalls.Load(); got != 2 {
			t.Fatalf("late tree watch discoverCalls while blocked = %d, want 2", got)
		}

		unlockSecond()
		awaitNestedDiscoveryStage(t, h, p, "late dir-check discovery settled", func() bool {
			return slices.Equal(nestedRepoIDs(p), []string{"sub"}) && nestedDiscoverySettled(p)
		})
		if got := kernel.discoverCalls.Load(); got != 2 {
			t.Fatalf("removal phase discoverCalls after late dir-check = %d, want 2", got)
		}

		kernel.setOverride(nil)
		assertNestedIndexWritesDoNotRediscover(t, kernel, h, p)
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
	kernel.setOverride(func(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
		res, err := kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
		res.Truncated = true
		return res, err
	})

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
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, parent := openNestedObservationWorkspace(t, kernel)
	silenceWorkspaceFolderWatches(t, h, p)

	inFlight := make(chan struct{})
	release := make(chan struct{})
	var inFlightOnce, releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unlock)

	var gated atomic.Bool
	kernel.discoverCalls.Store(0)
	kernel.setOverride(func(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
		if gated.CompareAndSwap(false, true) {
			inFlightOnce.Do(func() { close(inFlight) })
			select {
			case <-release:
			case <-ctx.Done():
				return core.WorkspaceRepositoriesResult{}, ctx.Err()
			}
		}
		return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
	})

	// Trigger an in-flight discovery and add a nested repo before invalidating mid-flight.
	h.app.loadNestedRepos(p)
	awaitNestedChannelOrWake(t, h, p, "in-flight discovery started", inFlight)

	initNestedTestRepo(t, filepath.Join(parent, "late"), "late.txt", "initial late")
	p.nested.invalidateDiscovery()
	if !p.nested.discoveryPending {
		t.Fatal("invalidateDiscovery while discovering did not mark discoveryPending")
	}

	unlock()
	awaitNestedDiscoveryStage(t, h, p, "pending re-discovery picked up late nested repo", func() bool {
		return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"late", "sub"})
	})
	if got := kernel.discoverCalls.Load(); got != 2 {
		t.Fatalf("pending re-discovery discoverCalls = %d, want 2", got)
	}

	// Entering safe mode mid-flight must clear discoveryPending without re-running discovery.
	blocked := make(chan struct{})
	releaseSafe := make(chan struct{})
	var blockedOnce, releaseSafeOnce sync.Once
	unlockSafe := func() { releaseSafeOnce.Do(func() { close(releaseSafe) }) }
	t.Cleanup(unlockSafe)

	var safeGated atomic.Bool
	kernel.discoverCalls.Store(0)
	kernel.setOverride(func(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
		if safeGated.CompareAndSwap(false, true) {
			blockedOnce.Do(func() { close(blocked) })
			select {
			case <-releaseSafe:
			case <-ctx.Done():
				return core.WorkspaceRepositoriesResult{}, ctx.Err()
			}
		}
		return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
	})
	h.app.loadNestedRepos(p)
	awaitNestedChannelOrWake(t, h, p, "safe-mode test discovery started", blocked)

	h.app.applyProjectTrust(p, false)
	if !p.nested.discoveryPending {
		t.Fatal("expected invalidateDiscovery during safe-mode switch to mark pending before completion")
	}
	unlockSafe()
	h.settle()
	if p.nested.discovering || p.nested.discoveryPending {
		t.Fatalf("safe mode completion did not clear discovery state: %s", nestedDiscoveryState(p))
	}
	if got := kernel.discoverCalls.Load(); got != 1 {
		t.Fatalf("safe mode re-ran discovery: discoverCalls = %d, want 1", got)
	}
}
