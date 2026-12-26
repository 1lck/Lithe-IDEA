package workbench

import (
	"context"
	"errors"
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
	"github.com/vivaui/viva/gfx"
)

type countingDiscoveryKernel struct {
	gitKernel
	discoverCalls atomic.Int64
	refreshCalls  atomic.Int64
	classifyCalls atomic.Int64
	overrideMu    sync.RWMutex
	override      func(context.Context, string) (core.WorkspaceRepositoriesResult, error)
}

func (k *countingDiscoveryKernel) GitClassifyWorkspacePaths(ctx context.Context, platform string, paths, repositories []string) ([]core.GitWorkspacePath, error) {
	k.classifyCalls.Add(1)
	return k.gitKernel.GitClassifyWorkspacePaths(ctx, platform, paths, repositories)
}

func (k *countingDiscoveryKernel) RefreshIndexing(ctx context.Context, root, owner string, revision uint64) (core.IndexingStatus, error) {
	k.refreshCalls.Add(1)
	return k.gitKernel.RefreshIndexing(ctx, root, owner, revision)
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
	return nestedDiscoveryIdle(p) && p.nested.grouped
}

// An empty discovery has no changes to group.
func nestedDiscoveryIdle(p *project) bool {
	return p.nested.discoveredOnce &&
		!p.nested.discovering &&
		!p.nested.discoveryPending &&
		!p.nested.statusRefreshPending &&
		!p.nested.structureRunning && len(p.nested.structurePending) == 0 &&
		!p.nested.dirCheckRunning &&
		len(p.nested.dirCheckPending) == 0
}

func nestedDiscoveryState(p *project) string {
	return fmt.Sprintf(
		"discoveredOnce=%v grouped=%v discovering=%v discoveryPending=%v statusRefreshPending=%v dirCheckRunning=%v dirCheckPending=%d repos=%v",
		p.nested.discoveredOnce,
		p.nested.grouped,
		p.nested.discovering,
		p.nested.discoveryPending,
		p.nested.statusRefreshPending,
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
	installQuietWorkspaceWatches(p)
	h.settle()
	awaitNestedDiscoveryStage(t, h, p, "workspace folder watches silenced", func() bool {
		return nestedDiscoverySettled(p)
	})
}

// An empty discovery has no grouped results. Let the caller choose which
// reads must finish after detaching the native watches.
func installQuietWorkspaceWatches(p *project) {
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

// A batch of ordinary edits larger than one reading is classified in pages, not turned into a
// full re-discovery (#3002 review P2).
func TestNestedRepoDiscoveryLargeOrdinaryBatchIsClassifiedNotRescanned(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, _ := openNestedObservationWorkspace(t, kernel)
	silenceWorkspaceFolderWatches(t, h, p)
	kernel.discoverCalls.Store(0)
	kernel.classifyCalls.Store(0)
	names := make([]string, 0, 1500)
	for i := 0; i < 1500; i++ {
		names = append(names, fmt.Sprintf("bulk/file%04d.txt", i))
	}
	reportWorktreeChanges(h, p, names...)
	awaitNestedDiscoveryStage(t, h, p, "large ordinary batch classified", func() bool {
		return nestedDiscoverySettled(p)
	})
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("large ordinary batch called workspace.repositories %d times, want 0", got)
	}
	if got := kernel.classifyCalls.Load(); got < 2 {
		t.Fatalf("large batch used %d classification tasks, want multiple bounded pages", got)
	}
	if !slices.Equal(nestedRepoIDs(p), []string{"sub"}) {
		t.Fatalf("nestedRepoIDs = %v, want [sub]", nestedRepoIDs(p))
	}
}

func TestNestedRepoDiscoveryRescansOnWatchBacklogOverflow(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, _ := openNestedObservationWorkspace(t, kernel)
	silenceWorkspaceFolderWatches(t, h, p)
	kernel.discoverCalls.Store(0)
	kernel.classifyCalls.Store(0)
	h.app.observeWorkspaceStructureChanges(p, make([]string, nestedWatchBacklog+1), false)
	h.settleChain()
	if calls, tasks := kernel.discoverCalls.Load(), kernel.classifyCalls.Load(); calls != 1 || tasks != 0 {
		t.Fatalf("overflow triggered %d discoveries and %d classifications, want one discovery only", calls, tasks)
	}
	if len(p.nested.structurePending) != 0 || len(p.nested.dirCheckPending) != 0 {
		t.Fatal("overflow retained pending watch paths")
	}
	kernel.discoverCalls.Store(0)
	h.app.observeWorkspaceStructureChanges(p, []string{"sub"}, false)
	if !p.nested.structureRunning {
		t.Fatal("missing in-flight page")
	}
	h.app.observeWorkspaceStructureChanges(p, make([]string, nestedWatchBacklog+1), false)
	h.settleChain()
	if calls := kernel.discoverCalls.Load(); calls != 1 {
		t.Fatalf("a page already covered by overflow ran a second scan: %d", calls)
	}
}

func TestNestedRepoDiscoveryDiscardsInvalidatedWatchResults(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, _ := openNestedObservationWorkspace(t, kernel)
	silenceWorkspaceFolderWatches(t, h, p)
	kernel.discoverCalls.Store(0)
	h.app.observeWorkspaceStructureChanges(p, []string{"sub"}, false)
	h.app.observeWorkspaceStructureChanges(p, []string{"sub/.git/HEAD"}, false)
	if !p.nested.structureRunning || len(p.nested.structurePending) == 0 {
		t.Fatal("expected both an in-flight and a queued watch batch")
	}
	// Retire the workspace before the window can apply either batch.
	p.nested.invalidateDiscovery()
	h.settleChain()
	if kernel.discoverCalls.Load() != 0 || p.nested.structureRunning || len(p.nested.structurePending) != 0 {
		t.Fatal("invalidated events ran discovery or kept the old queue alive")
	}
}

func TestNestedRepoDiscoveryRescansWhenDirectoryProbeFails(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, _ := openNestedObservationWorkspace(t, kernel)
	silenceWorkspaceFolderWatches(t, h, p)
	kernel.discoverCalls.Store(0)
	// An embedded NUL makes Stat fail on every platform, independent of user permissions.
	p.nested.dirCheckPending = []string{"unknown\x00dir"}
	h.app.drainNestedRepoDirChecks(p)
	h.settleChain()
	if got := kernel.discoverCalls.Load(); got != 1 {
		t.Fatalf("directory probe failure triggered %d rescans, want 1", got)
	}
}

// A workspace with more repositories than one Core reading carries discovers again without
// asking a call Core must refuse (#3002 review P3).
func TestNestedRepoDiscoveryBeyondRepositoryLimitRescansWithoutCoreCall(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, _ := openNestedObservationWorkspace(t, kernel)
	silenceWorkspaceFolderWatches(t, h, p)
	beyond := make([]core.WorkspaceRepository, 0, core.MaxWatchRepositories+1)
	for i := 0; i <= core.MaxWatchRepositories; i++ {
		beyond = append(beyond, core.WorkspaceRepository{
			Path: filepath.Join(p.root, fmt.Sprintf("fake%04d", i)),
			ID:   fmt.Sprintf("fake%04d", i),
			Name: fmt.Sprintf("fake%04d", i),
		})
	}
	p.nested.discovered = beyond
	kernel.discoverCalls.Store(0)
	kernel.classifyCalls.Store(0)
	reportWorktreeChanges(h, p, "parent.txt")
	awaitNestedDiscoveryStage(t, h, p, "workspace beyond the repository limit rediscovered", func() bool {
		return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"sub"}) &&
			kernel.discoverCalls.Load() >= 1
	})
	h.settle()
	if got := kernel.classifyCalls.Load(); got != 0 {
		t.Fatalf("workspace beyond the repository limit asked Core to classify %d times, want 0", got)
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
		// Core reads the batch off the window thread, so the queued discovery appears once its
		// answer is applied; the second report must still not be lost.
		awaitNestedDiscoveryStage(t, h, p, "overlapping removal watch queues discovery", func() bool {
			return p.nested.discoveryPending
		})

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

	t.Run("late tree watch arrival for already-removed repo skips redundant discovery", func(t *testing.T) {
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

		// Entrypoint 2: late tree directory watch for the already-removed directory and deleting
		// an ephemeral temporary file must not trigger redundant workspace.repositories scans.
		reportTreeWatchChangesForTest(t, h, p, "", "added")
		reportWorktreeChanges(h, p, "ephemeral.go.tmp")
		h.settle()
		if got := kernel.discoverCalls.Load(); got != 1 {
			t.Fatalf("late removal or temp-file deletion discoverCalls = %d, want 1", got)
		}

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

	// When the recursive workspace watch is healthy, activating the window skips blind discovery
	// even after the activation fallback interval has elapsed.
	reportWorktreeChanges(h, p)
	now = now.Add(nestedRepoActivationInterval)
	h.config.OnFocusLost()
	h.config.OnActivate()
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("healthy recursive watch activation called workspace.repositories %d times, want 0", got)
	}

	// Without a healthy recursive workspace watch, rapid focus toggles within the debounce
	// window still must not spam workspace.repositories.
	p.search.watchAvailable = false
	p.nested.lastDiscoveryAt = now
	now = now.Add(5 * time.Second)
	h.config.OnFocusLost()
	h.config.OnActivate()
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("rapid window activation called workspace.repositories %d times, want 0", got)
	}

	// Once the cooldown elapses without a healthy watch, activating the window runs fallback
	// discovery once.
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
	indexRepositories, _ := metadataAffects(t, *p.observe.metadata,
		filepath.Join(p.observe.metadata.GitDirectory, "index"),
		filepath.Join(p.observe.metadata.GitDirectory, "index.lock"))
	h.app.finishGitObservation(p, gitChangeScope{
		status:           true,
		nestedStructural: indexRepositories,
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
	excludeRepositories, _ := metadataAffects(t, *p.observe.metadata, excludePath)
	h.app.finishGitObservation(p, gitChangeScope{
		status:           true,
		history:          true,
		nestedStructural: excludeRepositories,
	})
	h.settleUntil("info/exclude metadata change triggers discovery", func() bool {
		return kernel.discoverCalls.Load() == 1
	})
	_ = parent
}

func TestNestedRepoDiscoverySkipsParentMetadataHandledByObservation(t *testing.T) {
	kernel := &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h, p, parent := openNestedObservationWorkspace(t, kernel)
	silenceWorkspaceFolderWatches(t, h, p)
	h.await("indexing lease installed", func() bool {
		return p.indexing.loaded && p.indexing.gitIgnore && p.indexing.owner != "" &&
			p.indexing.status.Revision != 0 && !p.indexing.installing && !p.indexing.refreshing
	})
	if p.observe.metadata == nil {
		t.Fatal("missing git metadata observation context")
	}
	gitDir := p.observe.metadata.GitDirectory
	commonDir := gitCommonDirectory(p.observe.metadata)
	infoDir := filepath.Join(commonDir, "info")

	installStubWatch := func(dir string) (*stubGitDirWatch, *documentWatch) {
		t.Helper()
		w := &stubGitDirWatch{wake: func() {}}
		slot := &documentWatch{}
		slot.finish(w, nil)
		slot.state()
		if prev := p.observe.watches[dir]; prev != nil {
			prev.close()
		}
		p.observe.watches[dir] = slot
		w.wake = func() {
			h.app.post(func(a *App) { a.drainGitWatch(p, gitWatchTarget{dir: dir}, slot) })
		}
		t.Cleanup(slot.close)
		return w, slot
	}
	gitWatch, _ := installStubWatch(gitDir)
	infoWatch, _ := installStubWatch(infoDir)
	h.settle()
	awaitNestedDiscoveryStage(t, h, p, "stub metadata watches ready", func() bool {
		return nestedDiscoverySettled(p) && !p.observe.running && !p.indexing.refreshing
	})

	// Sanity check: confirm p.root (or its cached canonicalProject alias) aligns with metadata.GitDirectory.
	aligned := false
	for _, rootCandidate := range []string{parent, p.git.aliases.canonicalProject} {
		if rootCandidate == "" {
			continue
		}
		if rel, err := filepath.Rel(gitDir, filepath.Join(rootCandidate, ".git", "config")); err == nil && rel == "config" {
			aligned = true
			break
		}
	}
	if !aligned {
		t.Fatalf("expected p.root (%q) or canonicalProject (%q) to align with GitDirectory %q", parent, p.git.aliases.canonicalProject, gitDir)
	}

	// 1. Parent metadata paths actively watched by git_observation must not trigger immediate rediscovery.
	kernel.discoverCalls.Store(0)
	reportWorktreeChanges(h, p, ".git/info/exclude", ".git/config", ".git/config.worktree", ".git/HEAD", ".git/info")
	h.settle()
	if got := kernel.discoverCalls.Load(); got != 0 {
		t.Fatalf("parent metadata paths with active observation called workspace.repositories %d times, want 0", got)
	}

	// 2. Delivering the corresponding metadata event on the stub watch triggers RefreshIndexing -> loadNestedRepos once.
	for _, tc := range []struct {
		name     string
		watch    *stubGitDirWatch
		entry    string
		worktree string
	}{
		{"config", gitWatch, "config", ".git/config"},
		{"config.worktree", gitWatch, "config.worktree", ".git/config.worktree"},
		{"HEAD", gitWatch, "HEAD", ".git/HEAD"},
		{"info", gitWatch, "info", ".git/info"},
		{"info/exclude", infoWatch, "exclude", ".git/info/exclude"},
	} {
		kernel.discoverCalls.Store(0)
		kernel.refreshCalls.Store(0)
		tc.watch.push(app.DirectoryChanges{Names: []string{tc.entry}})
		reportWorktreeChanges(h, p, tc.worktree)
		awaitNestedDiscoveryStage(t, h, p, "parent "+tc.worktree+" observed once via metadata watch", func() bool {
			return !p.observe.running && !p.indexing.refreshing && nestedDiscoverySettled(p) &&
				kernel.refreshCalls.Load() == 1 && kernel.discoverCalls.Load() == 1
		})
		h.settle()
		if gotR, gotD := kernel.refreshCalls.Load(), kernel.discoverCalls.Load(); gotR != 1 || gotD != 1 {
			t.Fatalf("parent %s dual watch events: refresh=%d discover=%d, want 1/1", tc.worktree, gotR, gotD)
		}
	}

	// 3. Nested subrepo metadata and parent topology directories must still trigger immediate rediscovery.
	for _, rel := range []string{"sub/.git/config", "sub/.git/config.worktree", "sub/.git/info/exclude", ".git/worktrees/wt1", ".git/modules/sub"} {
		kernel.discoverCalls.Store(0)
		reportWorktreeChanges(h, p, rel)
		awaitNestedDiscoveryStage(t, h, p, rel+" triggers immediate discovery", func() bool {
			return nestedDiscoverySettled(p) && kernel.discoverCalls.Load() == 1
		})
	}

	// 4. Closing the info watch slot (even before deleting it from the map) falls back conservatively.
	p.observe.watches[infoDir].close()
	kernel.discoverCalls.Store(0)
	reportWorktreeChanges(h, p, ".git/info/exclude")
	awaitNestedDiscoveryStage(t, h, p, "closed info watch falls back to discovery", func() bool {
		return nestedDiscoverySettled(p) && kernel.discoverCalls.Load() == 1
	})
	delete(p.observe.watches, infoDir)

	// 5. With gitIgnore disabled, parent .git/config and .git/config.worktree fall back conservatively.
	p.indexing.gitIgnore = false
	for _, rel := range []string{".git/config", ".git/config.worktree"} {
		kernel.discoverCalls.Store(0)
		reportWorktreeChanges(h, p, rel)
		awaitNestedDiscoveryStage(t, h, p, "gitIgnore disabled "+rel+" falls back to discovery", func() bool {
			return nestedDiscoverySettled(p) && kernel.discoverCalls.Load() == 1
		})
	}

	// 6. Without an active parent gitdir watch, parent .git/config and .git/config.worktree fall back conservatively.
	p.indexing.gitIgnore = true
	p.observe.watches[gitDir].close()
	for _, rel := range []string{".git/config", ".git/config.worktree"} {
		kernel.discoverCalls.Store(0)
		reportWorktreeChanges(h, p, rel)
		awaitNestedDiscoveryStage(t, h, p, "closed gitdir watch "+rel+" falls back to discovery", func() bool {
			return nestedDiscoverySettled(p) && kernel.discoverCalls.Load() == 1
		})
	}
	delete(p.observe.watches, gitDir)
}

func TestParentGitMetadataHandledByObservationBoundaries(t *testing.T) {
	// parentMatches asks Core, as the window does, which watched parent metadata entries a
	// workspace path names.
	parentMatches := func(p *project, rel string) []core.GitMetadataBaseMatch {
		t.Helper()
		metadata := core.GitMetadataEffectsContext{
			GitDirectory:       p.observe.metadata.GitDirectory,
			GitCommonDirectory: p.observe.metadata.GitCommonDirectory,
		}
		matches, err := parentMetadataMatches(t.Context(), core.NewClient(), metadata, parentObservationRoots(p),
			[]core.GitWorkspacePath{{Path: rel, Effect: core.GitWorkspacePathGitStructural}}, workspacePathPlatform(true))
		if err != nil {
			t.Fatalf("parentMetadataMatches(%q): %v", rel, err)
		}
		return matches[0]
	}
	newActiveSlot := func() *documentWatch {
		slot := &documentWatch{}
		slot.finish(&stubGitDirWatch{}, nil)
		slot.state()
		t.Cleanup(slot.close)
		return slot
	}
	newClosedSlot := func() *documentWatch {
		slot := &documentWatch{}
		slot.finish(&stubGitDirWatch{}, nil)
		slot.state()
		slot.close()
		return slot
	}
	root := filepath.Join(string(filepath.Separator), "ws", "link")
	realRoot := filepath.Join(string(filepath.Separator), "real", "ws")
	commonDir := filepath.Join(realRoot, ".git")
	worktreeGitDir := filepath.Join(commonDir, "worktrees", "wt")
	infoDir := filepath.Join(commonDir, "info")

	h := newHarness(t, &countingDiscoveryKernel{gitKernel: gitKernel{Client: core.NewClient()}})
	newProject := func() *project {
		p := &project{
			ctx:  t.Context(),
			root: root,
			git: gitState{
				aliases: gitPathAliases{
					projectRoot:      root,
					canonicalProject: realRoot,
				},
			},
			indexing: projectIndexing{
				loaded:    true,
				gitIgnore: true,
				owner:     "owner-1",
				status:    core.IndexingStatus{Revision: 1},
			},
			observe: gitObservation{
				metadata: &core.GitMetadataContext{
					RepositoryRoot:     realRoot,
					GitDirectory:       worktreeGitDir,
					GitCommonDirectory: commonDir,
					WorkspaceRoot:      root,
				},
				watches: map[string]*documentWatch{
					worktreeGitDir: newActiveSlot(),
					commonDir:      newActiveSlot(),
					infoDir:        newActiveSlot(),
				},
			},
		}
		p.trust.codeAllowed.Store(true)
		return p
	}

	// Symlink alias + linked worktree: common info/exclude requires both common and info watches active.
	p := newProject()
	if !h.app.parentGitMetadataHandledByObservation(p, parentMatches(p, ".git/info/exclude")) {
		t.Fatal("expected common info/exclude via canonicalProject alias to be handled")
	}
	if !h.app.parentGitMetadataHandledByObservation(p, parentMatches(p, ".git/config.worktree")) {
		t.Fatal("expected common config.worktree via canonicalProject alias to be handled")
	}
	// Private linked-worktree info/exclude is not watched by git_observation.
	if h.app.parentGitMetadataHandledByObservation(p, parentMatches(p, ".git/worktrees/wt/info/exclude")) {
		t.Fatal("private worktree info/exclude must not be skipped")
	}
	// Nested subrepo metadata is never handled by parent observation.
	if h.app.parentGitMetadataHandledByObservation(p, parentMatches(p, "sub/.git/config.worktree")) {
		t.Fatal("nested subrepo config.worktree must not be skipped")
	}
	// Inactive common watch with still-active info watch falls back conservatively.
	p.observe.watches[commonDir] = newClosedSlot()
	if h.app.parentGitMetadataHandledByObservation(p, parentMatches(p, ".git/info/exclude")) {
		t.Fatal("info/exclude with closed common watch must fall back")
	}
	// Missing lease owner, zero revision, and safe mode all fall back conservatively.
	p = newProject()
	p.indexing.owner = ""
	if h.app.parentGitMetadataHandledByObservation(p, parentMatches(p, ".git/config")) {
		t.Fatal("empty indexing owner must fall back")
	}
	p = newProject()
	p.indexing.status.Revision = 0
	if h.app.parentGitMetadataHandledByObservation(p, parentMatches(p, ".git/config")) {
		t.Fatal("zero indexing revision must fall back")
	}
	p = newProject()
	p.trust.codeAllowed.Store(false)
	if h.app.parentGitMetadataHandledByObservation(p, parentMatches(p, ".git/config")) {
		t.Fatal("safe mode must fall back")
	}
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

type nestedStatusKernel struct {
	gitKernel
	mu         sync.Mutex
	discoverFn func(context.Context, string) (core.WorkspaceRepositoriesResult, error)
	statusFn   func(context.Context, string) (core.GitStatus, error)
	mergeFn    func(context.Context, []string, []string, []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error)
	mergeCalls atomic.Int64
}

func (k *nestedStatusKernel) setDiscoverFn(fn func(context.Context, string) (core.WorkspaceRepositoriesResult, error)) {
	k.mu.Lock()
	k.discoverFn = fn
	k.mu.Unlock()
}

func (k *nestedStatusKernel) setStatusFn(fn func(context.Context, string) (core.GitStatus, error)) {
	k.mu.Lock()
	k.statusFn = fn
	k.mu.Unlock()
}

func (k *nestedStatusKernel) setMergeFn(fn func(context.Context, []string, []string, []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error)) {
	k.mu.Lock()
	k.mergeFn = fn
	k.mu.Unlock()
}

func (k *nestedStatusKernel) DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
	k.mu.Lock()
	fn := k.discoverFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root)
	}
	return k.gitKernel.DiscoverWorkspaceRepositories(ctx, root)
}

func (k *nestedStatusKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	k.mu.Lock()
	fn := k.statusFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root)
	}
	return k.gitKernel.GitStatus(ctx, root)
}

func (k *nestedStatusKernel) MergeWorkspaceStatuses(ctx context.Context, roots, previousRoots []string, outcomes []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
	k.mergeCalls.Add(1)
	k.mu.Lock()
	fn := k.mergeFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, roots, previousRoots, outcomes)
	}
	return k.gitKernel.MergeWorkspaceStatuses(ctx, roots, previousRoots, outcomes)
}

func countLoggedOp(logger *treeRecordingLog, operation string) int {
	logger.mu.Lock()
	defer logger.mu.Unlock()
	count := 0
	for _, ev := range logger.events {
		if ev.Event == backgroundFailedEvent && ev.Level == core.LevelWarn && ev.Fields["operation"] == operation {
			count++
		}
	}
	return count
}

func TestNestedRepoStatusMergeRetainsConfirmedSnapshotOnTransientFailure(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	initNestedTestRepo(t, alpha, "alpha.txt", "initial alpha")
	initNestedTestRepo(t, beta, "beta.txt", "initial beta")
	if err := os.WriteFile(filepath.Join(alpha, "alpha.txt"), []byte("alpha changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(beta, "beta.txt"), []byte("beta changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	logger := &treeRecordingLog{}
	kernel := &nestedStatusKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.app.logSink = logger
	h.app.delays = logDelays{}
	h.open(root)
	p := h.app.project
	awaitNestedDiscoveryStage(t, h, p, "initial nested repos settled", func() bool {
		return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"alpha", "beta"})
	})
	betaRepo, ok := p.nested.repo("beta")
	if !ok {
		t.Fatal("missing beta repository")
	}
	betaRoot := betaRepo.root
	wantBranch := betaRepo.branch
	wantChanges := slices.Clone(betaRepo.changes)
	wantCount := p.changedFiles()
	if wantBranch == "" || len(wantChanges) != 1 || wantCount != 2 {
		t.Fatalf("unexpected initial beta snapshot: branch=%q changes=%v changedFiles=%d", wantBranch, wantChanges, wantCount)
	}

	// Inject a transient GitStatus failure for beta while alpha succeeds.
	wantErr := errors.New("transient beta status failure")
	alphaRefreshed := filepath.Join(alpha, "alpha-extra.txt")
	if err := os.WriteFile(alphaRefreshed, []byte("extra\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel.setStatusFn(func(ctx context.Context, path string) (core.GitStatus, error) {
		if filepath.Clean(path) == filepath.Clean(betaRoot) {
			return core.GitStatus{}, wantErr
		}
		return kernel.gitKernel.GitStatus(ctx, path)
	})

	revBefore := p.nested.statusRevision
	h.app.refreshNestedRepoStatuses(p)
	awaitNestedDiscoveryStage(t, h, p, "transient beta failure refreshed", func() bool {
		return p.nested.statusRevision > revBefore && nestedDiscoverySettled(p) && p.changedFiles() == 3
	})

	betaRepo, ok = p.nested.repo("beta")
	if !ok {
		t.Fatal("beta repository disappeared on transient failure")
	}
	if betaRepo.err == nil {
		t.Fatal("expected beta repo.err to record the transient failure")
	}
	if betaRepo.branch != wantBranch || len(betaRepo.changes) != len(wantChanges) || betaRepo.changes[0].Path != wantChanges[0].Path {
		t.Fatalf("beta snapshot was not retained: branch=%q (want %q), changes=%v (want %v)",
			betaRepo.branch, wantBranch, betaRepo.changes, wantChanges)
	}
	if got := p.branchOf("beta"); got != wantBranch {
		t.Fatalf("branchOf(beta) = %q, want %q", got, wantBranch)
	}
	if got := p.changedFiles(); got != 3 {
		t.Fatalf("changedFiles() = %d, want 3 (2 in alpha + 1 retained in beta)", got)
	}
	if got := countLoggedOp(logger, "workspace_git_status"); got != 1 {
		t.Fatalf("workspace_git_status log count = %d, want 1", got)
	}

	// Open Commit tool window and confirm beta row still denies stale actions.
	h.click(center(h.button(itemCommit)))
	h.settle()
	h.rightClickAt(h.pageHit("beta.txt").Bounds)
	assertCommitUnavailableMenu(t, h, "transient beta failure")
	h.key(gfx.KeyEscape)

	// Staging actions targeting the failed retained snapshot must refuse without mutating it.
	revStage := p.commit.stagingRevision
	betaChange := betaRepo.changes[0]
	h.app.applyStaging(p, "beta", core.StagingPlan{Operation: core.StageChanges, Paths: []string{betaChange.Path}})
	h.app.stageNestedChange(p, *betaRepo, betaChange)
	h.app.stageNestedChanges(p, *betaRepo, betaRepo.changes)
	h.app.stageWorkspace(p, core.WorkspaceStageAll{
		Operation:    core.StageChanges,
		Repositories: []core.RepositoryStaging{{ID: "beta", Paths: []string{betaChange.Path}}},
	})
	if p.commit.stagingRevision != revStage || len(p.commit.stagingQueue) != 0 || p.commit.stagingRunning {
		t.Fatalf("staging on failed beta snapshot mutated queue: rev=%d (want %d) queue=%d running=%v",
			p.commit.stagingRevision, revStage, len(p.commit.stagingQueue), p.commit.stagingRunning)
	}
	if betaAfter, ok := p.nested.repo("beta"); !ok || len(betaAfter.changes) != 1 || betaAfter.changes[0].Staged != betaChange.Staged || betaAfter.changes[0].Worktree != betaChange.Worktree {
		t.Fatalf("staging on failed beta snapshot altered retained change flags: ok=%v repo=%+v", ok, betaAfter)
	}

	// Second consecutive failure must continue retaining the confirmed snapshot.
	revBefore = p.nested.statusRevision
	h.app.refreshNestedRepoStatuses(p)
	awaitNestedDiscoveryStage(t, h, p, "second consecutive beta failure refreshed", func() bool {
		return p.nested.statusRevision > revBefore && nestedDiscoverySettled(p)
	})
	betaRepo, ok = p.nested.repo("beta")
	if !ok || betaRepo.err == nil || len(betaRepo.changes) != len(wantChanges) {
		t.Fatalf("second failure lost beta snapshot: ok=%v repo=%+v", ok, betaRepo)
	}
	if got := countLoggedOp(logger, "workspace_git_status"); got != 2 {
		t.Fatalf("workspace_git_status log count after second failure = %d, want 2", got)
	}

	// Recovery clears err and publishes the fresh status.
	kernel.setStatusFn(nil)
	if err := os.WriteFile(filepath.Join(beta, "beta-extra.txt"), []byte("recovered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	revBefore = p.nested.statusRevision
	h.app.refreshNestedRepoStatuses(p)
	awaitNestedDiscoveryStage(t, h, p, "beta recovery refreshed", func() bool {
		return p.nested.statusRevision > revBefore && nestedDiscoverySettled(p) && p.changedFiles() == 4
	})
	betaRepo, ok = p.nested.repo("beta")
	if !ok || betaRepo.err != nil || len(betaRepo.changes) != 2 {
		t.Fatalf("recovery did not publish fresh beta snapshot: ok=%v repo=%+v", ok, betaRepo)
	}
	if got := p.changedFiles(); got != 4 {
		t.Fatalf("changedFiles() after recovery = %d, want 4", got)
	}
}

func TestNestedRepoStatusMergeMissingUnconfirmedAndRemovedNotResurrected(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	initNestedTestRepo(t, alpha, "alpha.txt", "initial alpha")
	initNestedTestRepo(t, beta, "beta.txt", "initial beta")

	canonicalBeta, err := filepath.EvalSymlinks(beta)
	if err != nil {
		t.Fatal(err)
	}
	kernel := &nestedStatusKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	kernel.setStatusFn(func(ctx context.Context, path string) (core.GitStatus, error) {
		resolved, rerr := filepath.EvalSymlinks(path)
		if rerr == nil && filepath.Clean(resolved) == filepath.Clean(canonicalBeta) {
			return core.GitStatus{}, errors.New("initial beta status unavailable")
		}
		return kernel.gitKernel.GitStatus(ctx, path)
	})

	logger := &treeRecordingLog{}
	h := newHarness(t, kernel)
	h.app.logSink = logger
	h.app.delays = logDelays{}
	// Publishing root status refreshes nested statuses, and finishing an indexing
	// refresh starts another discovery. Keep both repositories hidden until those
	// startup reads finish so only the explicit discovery below logs beta's error.
	kernel.setDiscoverFn(func(context.Context, string) (core.WorkspaceRepositoriesResult, error) {
		return core.WorkspaceRepositoriesResult{}, nil
	})
	h.open(root)
	p := h.app.project
	startupIdle := func() bool {
		return p.git.loaded && p.gitRead.generation == 0 && !p.gitRead.pending && !p.observe.running &&
			p.indexing.loaded && !p.indexing.installing && !p.indexing.refreshing && !p.indexing.refreshPending &&
			p.tree.root != nil && p.tree.root.listed && !p.tree.reading && nestedDiscoveryIdle(p)
	}
	awaitNestedDiscoveryStage(t, h, p, "initial workspace reads", startupIdle)
	// A late .git notification can queue another discovery during the explicit
	// one. Detach both event sources and drain work already started by them.
	installQuietWorkspaceWatches(p)
	h.settle()
	awaitNestedDiscoveryStage(t, h, p, "startup reads after watch replacement", startupIdle)
	kernel.setDiscoverFn(nil)
	h.app.loadNestedRepos(p)
	awaitNestedDiscoveryStage(t, h, p, "initial discovery with unconfirmed beta", func() bool {
		return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"alpha", "beta"})
	})
	betaRepo, ok := p.nested.repo("beta")
	if !ok {
		t.Fatal("missing beta repository")
	}
	if betaRepo.confirmed || betaRepo.err == nil || len(betaRepo.changes) != 0 || betaRepo.branch != "" {
		t.Fatalf("unconfirmed beta should be missing, got %+v", betaRepo)
	}
	if got := p.branchOf("beta"); got != "" {
		t.Fatalf("branchOf(unconfirmed beta) = %q, want empty", got)
	}
	if got := countLoggedOp(logger, "workspace_git_status"); got != 1 {
		t.Fatalf("workspace_git_status log count = %d, want 1", got)
	}

	// Removing alpha from discovery must not resurrect its previously confirmed snapshot.
	kernel.setDiscoverFn(func(ctx context.Context, dir string) (core.WorkspaceRepositoriesResult, error) {
		res, derr := kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, dir)
		res.Repositories = slices.DeleteFunc(slices.Clone(res.Repositories), func(repo core.WorkspaceRepository) bool {
			return repo.ID == "alpha"
		})
		return res, derr
	})
	revBefore := p.nested.statusRevision
	h.app.loadNestedRepos(p)
	awaitNestedDiscoveryStage(t, h, p, "rediscovery after alpha removal", func() bool {
		return p.nested.statusRevision > revBefore && nestedDiscoverySettled(p)
	})
	if got := nestedRepoIDs(p); !slices.Equal(got, []string{"beta"}) {
		t.Fatalf("nestedRepoIDs after removal = %v, want [beta]", got)
	}
}

func TestNestedRepoStatusMergeFailClosedAndSessionIsolation(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	beta := filepath.Join(root, "beta")
	initNestedTestRepo(t, alpha, "alpha.txt", "initial alpha")
	initNestedTestRepo(t, beta, "beta.txt", "initial beta")
	if err := os.WriteFile(filepath.Join(alpha, "alpha.txt"), []byte("alpha changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	logger := &treeRecordingLog{}
	kernel := &nestedStatusKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.app.logSink = logger
	h.app.delays = logDelays{}
	h.open(root)
	p := h.app.project
	awaitNestedDiscoveryStage(t, h, p, "initial discovery settled", func() bool {
		return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"alpha", "beta"})
	})
	alphaBefore, ok := p.nested.repo("alpha")
	if !ok || !alphaBefore.confirmed || len(alphaBefore.changes) != 1 {
		t.Fatalf("unexpected initial alpha state: ok=%v repo=%+v", ok, alphaBefore)
	}

	// Merge error must fail closed without wiping confirmed snapshots.
	kernel.setMergeFn(func(context.Context, []string, []string, []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
		return core.WorkspaceStatusMergePlan{}, errors.New("synthetic merge failure")
	})
	revBefore := p.nested.statusRevision
	beforeMergeCalls := kernel.mergeCalls.Load()
	beforeMergeLogs := countLoggedOp(logger, "workspace_git_status_merge")
	h.app.refreshNestedRepoStatuses(p)
	h.settleChain()
	if kernel.mergeCalls.Load() != beforeMergeCalls+1 {
		t.Fatalf("merge error stub was not called: calls=%d, want %d", kernel.mergeCalls.Load(), beforeMergeCalls+1)
	}
	if p.nested.statusRevision != revBefore {
		t.Fatalf("merge error unexpectedly bumped statusRevision from %d to %d", revBefore, p.nested.statusRevision)
	}
	if alphaAfter, ok := p.nested.repo("alpha"); !ok || !alphaAfter.confirmed || len(alphaAfter.changes) != 1 {
		t.Fatalf("merge error corrupted alpha snapshot: ok=%v repo=%+v", ok, alphaAfter)
	}
	if got := countLoggedOp(logger, "workspace_git_status_merge"); got != beforeMergeLogs+1 {
		t.Fatalf("workspace_git_status_merge log count = %d, want %d", got, beforeMergeLogs+1)
	}

	// Malformed plan (entry count mismatch, and missing-with-nil-err) must also fail closed.
	for _, tc := range []struct {
		name string
		plan core.WorkspaceStatusMergePlan
	}{
		{
			name: "entry count mismatch",
			plan: core.WorkspaceStatusMergePlan{
				Entries: []core.WorkspaceStatusEntry{{Root: "alpha", Source: core.WorkspaceStatusCurrent}},
			},
		},
		{
			name: "missing source with nil error",
			plan: core.WorkspaceStatusMergePlan{
				Entries: []core.WorkspaceStatusEntry{
					{Root: "alpha", Source: core.WorkspaceStatusMissing},
					{Root: "beta", Source: core.WorkspaceStatusCurrent},
				},
			},
		},
	} {
		kernel.setMergeFn(func(context.Context, []string, []string, []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
			return tc.plan, nil
		})
		beforeMergeLogs = countLoggedOp(logger, "workspace_git_status_merge")
		h.app.refreshNestedRepoStatuses(p)
		h.settleChain()
		if p.nested.statusRevision != revBefore {
			t.Fatalf("%s unexpectedly bumped statusRevision from %d to %d", tc.name, revBefore, p.nested.statusRevision)
		}
		if got := countLoggedOp(logger, "workspace_git_status_merge"); got != beforeMergeLogs+1 {
			t.Fatalf("%s workspace_git_status_merge log count = %d, want %d", tc.name, got, beforeMergeLogs+1)
		}
	}

	// loadNestedRepos must also fail closed on merge error without wiping confirmed snapshots.
	kernel.setMergeFn(func(context.Context, []string, []string, []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
		return core.WorkspaceStatusMergePlan{}, errors.New("load merge failure")
	})
	beforeMergeLogs = countLoggedOp(logger, "workspace_git_status_merge")
	h.app.loadNestedRepos(p)
	h.settleChain()
	if p.nested.statusRevision != revBefore {
		t.Fatalf("loadNestedRepos merge error bumped statusRevision from %d to %d", revBefore, p.nested.statusRevision)
	}
	if got := countLoggedOp(logger, "workspace_git_status_merge"); got != beforeMergeLogs+1 {
		t.Fatalf("loadNestedRepos workspace_git_status_merge log count = %d, want %d", got, beforeMergeLogs+1)
	}

	// context.Canceled is exempt from logging while context.DeadlineExceeded is logged.
	beforeStatusLogs := countLoggedOp(logger, "workspace_git_status")
	h.app.logNestedRepoReadFailures([]nestedRepoRead{{err: context.Canceled}, {err: context.DeadlineExceeded}})
	if got := countLoggedOp(logger, "workspace_git_status"); got != beforeStatusLogs+1 {
		t.Fatalf("logNestedRepoReadFailures count = %d, want %d (skip canceled, log deadline)", got, beforeStatusLogs+1)
	}

	// Switching discoveredSession must prevent carrying prior snapshots into a new session.
	kernel.setMergeFn(nil)
	kernel.setStatusFn(func(context.Context, string) (core.GitStatus, error) {
		return core.GitStatus{}, errors.New("new session status unavailable")
	})
	p.nested.discoveredSession = "previous-session"
	h.app.loadNestedRepos(p)
	awaitNestedDiscoveryStage(t, h, p, "rediscovery under new session", func() bool {
		return p.nested.statusRevision > revBefore && nestedDiscoverySettled(p)
	})
	if alphaAfter, ok := p.nested.repo("alpha"); !ok || alphaAfter.confirmed || alphaAfter.err == nil || len(alphaAfter.changes) != 0 {
		t.Fatalf("previous session snapshot leaked into new session: ok=%v repo=%+v", ok, alphaAfter)
	}
}

func TestNestedRepoStatusRefreshDroppedInSafeMode(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	initNestedTestRepo(t, alpha, "alpha.txt", "initial alpha")

	kernel := &nestedStatusKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
	h.open(root)
	p := h.app.project
	awaitNestedDiscoveryStage(t, h, p, "initial nested repo settled", func() bool {
		return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"alpha"})
	})
	silenceWorkspaceFolderWatches(t, h, p)
	h.settle()

	if err := os.WriteFile(filepath.Join(alpha, "extra.txt"), []byte("changed after safe mode\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	alphaBefore, ok := p.nested.repo("alpha")
	if !ok || !alphaBefore.confirmed || len(alphaBefore.changes) != 1 {
		t.Fatalf("unexpected initial alpha state: ok=%v repo=%+v", ok, alphaBefore)
	}
	revBefore := p.nested.statusRevision

	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce, releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unlock)

	kernel.setStatusFn(func(ctx context.Context, path string) (core.GitStatus, error) {
		startedOnce.Do(func() { close(started) })
		select {
		case <-release:
		case <-ctx.Done():
			return core.GitStatus{}, ctx.Err()
		}
		return kernel.gitKernel.GitStatus(ctx, path)
	})

	h.app.refreshNestedRepoStatuses(p)
	awaitNestedChannelOrWake(t, h, p, "in-flight nested status refresh started", started)

	h.app.applyProjectTrust(p, false)
	if !p.safeMode() {
		t.Fatal("expected local project to enter safe mode")
	}

	unlock()
	h.settle()
	if p.nested.statusRevision != revBefore {
		t.Fatalf("safe mode published in-flight nested status refresh: statusRevision %d -> %d", revBefore, p.nested.statusRevision)
	}
	if alphaAfter, ok := p.nested.repo("alpha"); !ok || len(alphaAfter.changes) != 1 {
		t.Fatalf("safe mode published in-flight nested status changes: ok=%v repo=%+v", ok, alphaAfter)
	}
}

func TestNestedRepoGitStatusPublishedWhileDiscoveringQueuesStatusRefresh(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	initNestedTestRepo(t, sub, "sub.txt", "initial sub")

	var discoverCalls, subStatusCalls, mergeCalls atomic.Int64
	mergeEntered := make(chan struct{})
	releaseMerge := make(chan struct{})
	var mergeEnterOnce, releaseMergeOnce sync.Once
	unlockMerge := func() { releaseMergeOnce.Do(func() { close(releaseMerge) }) }
	t.Cleanup(unlockMerge)

	kernel := &nestedStatusKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.app.delays = logDelays{}
	h.open(root)
	p := h.app.project
	awaitNestedDiscoveryStage(t, h, p, "initial nested repo settled", func() bool {
		return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"sub"})
	})
	silenceWorkspaceFolderWatches(t, h, p)
	h.settle()

	canonicalSub, err := filepath.EvalSymlinks(sub)
	if err != nil {
		t.Fatal(err)
	}
	isSubPath := func(path string) bool {
		resolved, rerr := filepath.EvalSymlinks(path)
		return rerr == nil && filepath.Clean(resolved) == filepath.Clean(canonicalSub)
	}

	kernel.setDiscoverFn(func(ctx context.Context, dir string) (core.WorkspaceRepositoriesResult, error) {
		discoverCalls.Add(1)
		return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, dir)
	})
	kernel.setStatusFn(func(ctx context.Context, path string) (core.GitStatus, error) {
		if isSubPath(path) {
			subStatusCalls.Add(1)
		}
		return kernel.gitKernel.GitStatus(ctx, path)
	})
	kernel.setMergeFn(func(ctx context.Context, roots, prev []string, outcomes []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
		if mergeCalls.Add(1) == 1 {
			mergeEnterOnce.Do(func() { close(mergeEntered) })
			select {
			case <-releaseMerge:
			case <-ctx.Done():
				return core.WorkspaceStatusMergePlan{}, ctx.Err()
			}
		}
		return kernel.gitKernel.MergeWorkspaceStatuses(ctx, roots, prev, outcomes)
	})

	// Event order: discovery reads 1-change sub status -> blocks before publish ->
	// sub gains extra.txt and gitStatusPublished fires -> discovery releases ->
	// queued status-only refresh runs without re-running discovery.
	h.app.loadNestedRepos(p)
	awaitNestedChannelOrWake(t, h, p, "discovery merge blocked after reading initial status", mergeEntered)

	if err := os.WriteFile(filepath.Join(sub, "extra.txt"), []byte("dirty while discovering\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	revBefore := p.nested.statusRevision
	h.app.gitStatusPublished(p)
	unlockMerge()

	awaitNestedDiscoveryStage(t, h, p, "queued status refresh picked up extra.txt", func() bool {
		return nestedDiscoverySettled(p) && p.nested.statusRevision >= revBefore+2 && len(p.changesOf("sub")) == 2
	})
	if got := discoverCalls.Load(); got != 1 {
		t.Fatalf("workspace.repositories calls = %d, want 1 (must not re-discover for status refresh)", got)
	}
	if got := subStatusCalls.Load(); got != 2 {
		t.Fatalf("sub GitStatus calls = %d, want 2 (discovery + queued refresh)", got)
	}
	if got := len(p.changesOf("sub")); got != 2 {
		t.Fatalf("sub change count = %d, want 2 (queued refresh must pick up extra.txt)", got)
	}
}

func TestNestedRepoLoadDoesNotOverwriteNewerStatusRefresh(t *testing.T) {
	t.Run("surviving repo keeps fresher refresh snapshot", func(t *testing.T) {
		requireTestGit(t)
		root := t.TempDir()
		sub := filepath.Join(root, "sub")
		initNestedTestRepo(t, sub, "sub.txt", "initial sub")

		var discoverCalls, subStatusCalls, mergeCalls atomic.Int64
		loadMergeEntered := make(chan struct{})
		releaseLoadMerge := make(chan struct{})
		followUpEntered := make(chan struct{})
		releaseFollowUp := make(chan struct{})
		var loadMergeOnce, releaseLoadOnce, followUpOnce, releaseFollowUpOnce sync.Once
		unlockLoad := func() { releaseLoadOnce.Do(func() { close(releaseLoadMerge) }) }
		unlockFollowUp := func() { releaseFollowUpOnce.Do(func() { close(releaseFollowUp) }) }
		t.Cleanup(func() {
			unlockLoad()
			unlockFollowUp()
		})

		kernel := &nestedStatusKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		h.app.delays = logDelays{}
		h.open(root)
		p := h.app.project
		awaitNestedDiscoveryStage(t, h, p, "initial nested repo settled", func() bool {
			return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"sub"}) && len(p.changesOf("sub")) == 1
		})
		silenceWorkspaceFolderWatches(t, h, p)
		h.settle()

		canonicalSub, err := filepath.EvalSymlinks(sub)
		if err != nil {
			t.Fatal(err)
		}
		isSubPath := func(path string) bool {
			resolved, rerr := filepath.EvalSymlinks(path)
			return rerr == nil && filepath.Clean(resolved) == filepath.Clean(canonicalSub)
		}

		kernel.setDiscoverFn(func(ctx context.Context, dir string) (core.WorkspaceRepositoriesResult, error) {
			discoverCalls.Add(1)
			return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, dir)
		})
		kernel.setStatusFn(func(ctx context.Context, path string) (core.GitStatus, error) {
			if isSubPath(path) && subStatusCalls.Add(1) == 3 {
				followUpOnce.Do(func() { close(followUpEntered) })
				select {
				case <-releaseFollowUp:
				case <-ctx.Done():
					return core.GitStatus{}, ctx.Err()
				}
			}
			return kernel.gitKernel.GitStatus(ctx, path)
		})
		kernel.setMergeFn(func(ctx context.Context, roots, prev []string, outcomes []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
			if mergeCalls.Add(1) == 1 {
				loadMergeOnce.Do(func() { close(loadMergeEntered) })
				select {
				case <-releaseLoadMerge:
				case <-ctx.Done():
					return core.WorkspaceStatusMergePlan{}, ctx.Err()
				}
			}
			return kernel.gitKernel.MergeWorkspaceStatuses(ctx, roots, prev, outcomes)
		})

		// Event order: loadNestedRepos reads 1-change sub and blocks -> refreshNestedRepoStatuses
		// reads 2-change sub and commits -> loadNestedRepos completes -> must preserve 2-change sub
		// before follow-up refresh runs.
		h.app.loadNestedRepos(p)
		awaitNestedChannelOrWake(t, h, p, "loadNestedRepos blocked after reading initial status", loadMergeEntered)

		if err := os.WriteFile(filepath.Join(sub, "extra.txt"), []byte("dirty from refresh\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.refreshNestedRepoStatuses(p)
		awaitNestedDiscoveryStage(t, h, p, "newer refreshNestedRepoStatuses committed 2 changes", func() bool {
			return p.nested.discovering && len(p.changesOf("sub")) == 2
		})

		unlockLoad()
		awaitNestedDiscoveryStage(t, h, p, "loadNestedRepos completed", func() bool {
			return !p.nested.discovering
		})
		// While follow-up refresh is still blocked, loadNestedRepos must not have clobbered the
		// fresher 2-change snapshot with its stale 1-change read.
		if repo, ok := p.nested.repo("sub"); !ok || len(repo.changes) != 2 {
			t.Fatalf("loadNestedRepos overwrote fresher refresh snapshot: ok=%v repo=%+v", ok, repo)
		}
		revAfterLoad := p.nested.statusRevision
		awaitNestedChannelOrWake(t, h, p, "follow-up status refresh started", followUpEntered)
		unlockFollowUp()
		awaitNestedDiscoveryStage(t, h, p, "follow-up status refresh settled", func() bool {
			return nestedDiscoverySettled(p) && p.nested.statusRevision > revAfterLoad && len(p.changesOf("sub")) == 2
		})
		if got := discoverCalls.Load(); got != 1 {
			t.Fatalf("workspace.repositories calls = %d, want 1", got)
		}
	})

	t.Run("removed repo is dropped when superseded discovery finishes", func(t *testing.T) {
		requireTestGit(t)
		root := t.TempDir()
		alpha := filepath.Join(root, "alpha")
		beta := filepath.Join(root, "beta")
		initNestedTestRepo(t, alpha, "alpha.txt", "initial alpha")
		initNestedTestRepo(t, beta, "beta.txt", "initial beta")

		var discoverCalls, betaStatusCalls, mergeCalls atomic.Int64
		loadMergeEntered := make(chan struct{})
		releaseLoadMerge := make(chan struct{})
		followUpEntered := make(chan struct{})
		releaseFollowUp := make(chan struct{})
		var loadMergeOnce, releaseLoadOnce, followUpOnce, releaseFollowUpOnce sync.Once
		unlockLoad := func() { releaseLoadOnce.Do(func() { close(releaseLoadMerge) }) }
		unlockFollowUp := func() { releaseFollowUpOnce.Do(func() { close(releaseFollowUp) }) }
		t.Cleanup(func() {
			unlockLoad()
			unlockFollowUp()
		})

		kernel := &nestedStatusKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		h.app.delays = logDelays{}
		h.open(root)
		p := h.app.project
		awaitNestedDiscoveryStage(t, h, p, "initial alpha and beta settled", func() bool {
			return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"alpha", "beta"}) && len(p.changesOf("beta")) == 1
		})
		silenceWorkspaceFolderWatches(t, h, p)
		h.settle()

		canonicalBeta, err := filepath.EvalSymlinks(beta)
		if err != nil {
			t.Fatal(err)
		}
		isBetaPath := func(path string) bool {
			resolved, rerr := filepath.EvalSymlinks(path)
			return rerr == nil && filepath.Clean(resolved) == filepath.Clean(canonicalBeta)
		}

		kernel.setDiscoverFn(func(ctx context.Context, dir string) (core.WorkspaceRepositoriesResult, error) {
			discoverCalls.Add(1)
			res, derr := kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, dir)
			res.Repositories = slices.DeleteFunc(slices.Clone(res.Repositories), func(repo core.WorkspaceRepository) bool {
				return repo.ID == "alpha"
			})
			return res, derr
		})
		kernel.setStatusFn(func(ctx context.Context, path string) (core.GitStatus, error) {
			if isBetaPath(path) && betaStatusCalls.Add(1) == 3 {
				followUpOnce.Do(func() { close(followUpEntered) })
				select {
				case <-releaseFollowUp:
				case <-ctx.Done():
					return core.GitStatus{}, ctx.Err()
				}
			}
			return kernel.gitKernel.GitStatus(ctx, path)
		})
		kernel.setMergeFn(func(ctx context.Context, roots, prev []string, outcomes []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
			if mergeCalls.Add(1) == 1 {
				loadMergeOnce.Do(func() { close(loadMergeEntered) })
				select {
				case <-releaseLoadMerge:
				case <-ctx.Done():
					return core.WorkspaceStatusMergePlan{}, ctx.Err()
				}
			}
			return kernel.gitKernel.MergeWorkspaceStatuses(ctx, roots, prev, outcomes)
		})

		h.app.loadNestedRepos(p)
		awaitNestedChannelOrWake(t, h, p, "removal discovery blocked in merge", loadMergeEntered)

		if err := os.WriteFile(filepath.Join(beta, "beta-extra.txt"), []byte("dirty beta\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.refreshNestedRepoStatuses(p)
		awaitNestedDiscoveryStage(t, h, p, "overlapping refresh committed 2 beta changes", func() bool {
			return p.nested.discovering && len(p.changesOf("beta")) == 2
		})

		revBefore := p.nested.statusRevision
		unlockLoad()
		awaitNestedDiscoveryStage(t, h, p, "superseded discovery completed", func() bool {
			return !p.nested.discovering
		})
		if got := nestedRepoIDs(p); !slices.Equal(got, []string{"beta"}) {
			t.Fatalf("nestedRepoIDs after superseded removal discovery = %v, want [beta]", got)
		}
		if got := len(p.changesOf("beta")); got != 2 {
			t.Fatalf("beta change count after superseded removal discovery = %d, want 2", got)
		}
		if p.nested.statusRevision != revBefore+1 {
			t.Fatalf("statusRevision after superseded removal discovery = %d, want %d", p.nested.statusRevision, revBefore+1)
		}
		revAfterLoad := p.nested.statusRevision
		awaitNestedChannelOrWake(t, h, p, "follow-up status refresh started after removal", followUpEntered)
		unlockFollowUp()
		awaitNestedDiscoveryStage(t, h, p, "superseded removal discovery settled", func() bool {
			return nestedDiscoverySettled(p) && p.nested.statusRevision > revAfterLoad && slices.Equal(nestedRepoIDs(p), []string{"beta"}) && len(p.changesOf("beta")) == 2
		})
		if got := discoverCalls.Load(); got != 1 {
			t.Fatalf("workspace.repositories calls = %d, want 1", got)
		}
	})

	t.Run("added repo is adopted alongside fresher refresh snapshot", func(t *testing.T) {
		requireTestGit(t)
		root := t.TempDir()
		beta := filepath.Join(root, "beta")
		initNestedTestRepo(t, beta, "beta.txt", "initial beta")

		var discoverCalls, betaStatusCalls, mergeCalls atomic.Int64
		loadMergeEntered := make(chan struct{})
		releaseLoadMerge := make(chan struct{})
		followUpEntered := make(chan struct{})
		releaseFollowUp := make(chan struct{})
		var loadMergeOnce, releaseLoadOnce, followUpOnce, releaseFollowUpOnce sync.Once
		unlockLoad := func() { releaseLoadOnce.Do(func() { close(releaseLoadMerge) }) }
		unlockFollowUp := func() { releaseFollowUpOnce.Do(func() { close(releaseFollowUp) }) }
		t.Cleanup(func() {
			unlockLoad()
			unlockFollowUp()
		})

		kernel := &nestedStatusKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h := newHarness(t, kernel)
		h.app.delays = logDelays{}
		h.open(root)
		p := h.app.project
		awaitNestedDiscoveryStage(t, h, p, "initial beta settled", func() bool {
			return nestedDiscoverySettled(p) && slices.Equal(nestedRepoIDs(p), []string{"beta"}) && len(p.changesOf("beta")) == 1
		})
		silenceWorkspaceFolderWatches(t, h, p)
		h.settle()

		// Add gamma after initial discovery so the overlapping loadNestedRepos discovers [beta, gamma]
		// while refreshNestedRepoStatuses only knows about [beta].
		gamma := filepath.Join(root, "gamma")
		initNestedTestRepo(t, gamma, "gamma.txt", "initial gamma")
		if err := os.WriteFile(filepath.Join(gamma, "gamma-extra.txt"), []byte("dirty gamma\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		canonicalBeta, err := filepath.EvalSymlinks(beta)
		if err != nil {
			t.Fatal(err)
		}
		isBetaPath := func(path string) bool {
			resolved, rerr := filepath.EvalSymlinks(path)
			return rerr == nil && filepath.Clean(resolved) == filepath.Clean(canonicalBeta)
		}

		kernel.setDiscoverFn(func(ctx context.Context, dir string) (core.WorkspaceRepositoriesResult, error) {
			discoverCalls.Add(1)
			return kernel.gitKernel.DiscoverWorkspaceRepositories(ctx, dir)
		})
		kernel.setStatusFn(func(ctx context.Context, path string) (core.GitStatus, error) {
			if isBetaPath(path) && betaStatusCalls.Add(1) == 3 {
				followUpOnce.Do(func() { close(followUpEntered) })
				select {
				case <-releaseFollowUp:
				case <-ctx.Done():
					return core.GitStatus{}, ctx.Err()
				}
			}
			return kernel.gitKernel.GitStatus(ctx, path)
		})
		kernel.setMergeFn(func(ctx context.Context, roots, prev []string, outcomes []core.WorkspaceStatusOutcome) (core.WorkspaceStatusMergePlan, error) {
			if mergeCalls.Add(1) == 1 {
				loadMergeOnce.Do(func() { close(loadMergeEntered) })
				select {
				case <-releaseLoadMerge:
				case <-ctx.Done():
					return core.WorkspaceStatusMergePlan{}, ctx.Err()
				}
			}
			return kernel.gitKernel.MergeWorkspaceStatuses(ctx, roots, prev, outcomes)
		})

		h.app.loadNestedRepos(p)
		awaitNestedChannelOrWake(t, h, p, "addition discovery blocked in merge", loadMergeEntered)

		if err := os.WriteFile(filepath.Join(beta, "beta-extra.txt"), []byte("dirty beta\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.refreshNestedRepoStatuses(p)
		awaitNestedDiscoveryStage(t, h, p, "overlapping refresh committed 2 beta changes", func() bool {
			return p.nested.discovering && len(p.changesOf("beta")) == 2
		})

		revBefore := p.nested.statusRevision
		unlockLoad()
		awaitNestedDiscoveryStage(t, h, p, "superseded addition discovery completed", func() bool {
			return !p.nested.discovering
		})
		// While follow-up refresh is still blocked, beta must keep its fresher 2-change snapshot,
		// gamma must already be adopted in Core order, statusRevision must advance, and the
		// auto-fetch snapshot must include gamma.
		if got := nestedRepoIDs(p); !slices.Equal(got, []string{"beta", "gamma"}) {
			t.Fatalf("nestedRepoIDs after superseded addition discovery = %v, want [beta gamma]", got)
		}
		if got := len(p.changesOf("beta")); got != 2 {
			t.Fatalf("beta change count after superseded addition discovery = %d, want 2", got)
		}
		if got := len(p.changesOf("gamma")); got != 2 {
			t.Fatalf("gamma change count after superseded addition discovery = %d, want 2", got)
		}
		if p.nested.statusRevision != revBefore+1 {
			t.Fatalf("statusRevision after superseded addition discovery = %d, want %d", p.nested.statusRevision, revBefore+1)
		}
		var sawGammaAutoFetch bool
		for _, repo := range h.app.autoFetchReposSnapshot() {
			if repo.Name == "gamma" {
				sawGammaAutoFetch = true
				break
			}
		}
		if !sawGammaAutoFetch {
			t.Fatalf("autoFetchReposSnapshot missing newly discovered gamma: %+v", h.app.autoFetchReposSnapshot())
		}
		revAfterLoad := p.nested.statusRevision
		awaitNestedChannelOrWake(t, h, p, "follow-up status refresh started after addition", followUpEntered)
		unlockFollowUp()
		awaitNestedDiscoveryStage(t, h, p, "superseded addition discovery settled", func() bool {
			return nestedDiscoverySettled(p) && p.nested.statusRevision > revAfterLoad &&
				slices.Equal(nestedRepoIDs(p), []string{"beta", "gamma"}) &&
				len(p.changesOf("beta")) == 2 && len(p.changesOf("gamma")) == 2
		})
		if got := discoverCalls.Load(); got != 1 {
			t.Fatalf("workspace.repositories calls = %d, want 1", got)
		}
	})
}
