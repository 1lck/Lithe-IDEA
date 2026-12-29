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
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type warmSearchKernel struct {
	*cleanupSearchKernel
	mu           sync.Mutex
	warmCalls    []core.WorkspaceSearchIndexWarmRequest
	warmCtxErrs  []error
	searchCalls  atomic.Int32
	onWarm       func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error)
	onInvalidate func(context.Context, string) error
	onSearch     func(context.Context, core.WorkspaceSearchRequest) (core.WorkspaceSearchPage, error)
	onEverywhere func(context.Context, core.EverywhereSearchRequest) (core.EverywhereSearchPage, error)
}

func newWarmSearchKernel(base *core.Client) *warmSearchKernel {
	return &warmSearchKernel{cleanupSearchKernel: &cleanupSearchKernel{testKernel: &testKernel{Client: base}}}
}

func (k *warmSearchKernel) InvalidateWorkspaceSearch(ctx context.Context, root string) error {
	k.invalidations.Add(1)
	if k.onInvalidate != nil {
		return k.onInvalidate(ctx, root)
	}
	return k.Client.InvalidateWorkspaceSearch(ctx, root)
}

func (k *warmSearchKernel) WarmWorkspaceSearch(ctx context.Context, request core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
	k.mu.Lock()
	k.warmCalls = append(k.warmCalls, request)
	k.mu.Unlock()
	if k.onWarm != nil {
		status, err := k.onWarm(ctx, request)
		k.mu.Lock()
		k.warmCtxErrs = append(k.warmCtxErrs, ctx.Err())
		k.mu.Unlock()
		return status, err
	}
	status, err := k.Client.WarmWorkspaceSearch(ctx, request)
	k.mu.Lock()
	k.warmCtxErrs = append(k.warmCtxErrs, ctx.Err())
	k.mu.Unlock()
	return status, err
}

func (k *warmSearchKernel) SearchWorkspacePage(ctx context.Context, request core.WorkspaceSearchRequest) (core.WorkspaceSearchPage, error) {
	k.searchCalls.Add(1)
	if k.onSearch != nil {
		return k.onSearch(ctx, request)
	}
	return k.Client.SearchWorkspacePage(ctx, request)
}

func (k *warmSearchKernel) SearchEverywherePage(ctx context.Context, request core.EverywhereSearchRequest) (core.EverywhereSearchPage, error) {
	if k.onEverywhere != nil {
		return k.onEverywhere(ctx, request)
	}
	return k.Client.SearchEverywherePage(ctx, request)
}

type paginatedBatchSearchKernel struct {
	*warmSearchKernel
	filtered atomic.Int32
	updated  atomic.Int32
}

func (k *paginatedBatchSearchKernel) FilterWorkspaceChanges(_ context.Context, paths []string) ([]string, error) {
	k.filtered.Add(int32(len(paths)))
	return slices.Clone(paths), nil
}

func (k *paginatedBatchSearchKernel) UpdateWorkspaceSearch(_ context.Context, _ string, paths []string) error {
	k.updated.Add(int32(len(paths)))
	return nil
}

func (k *warmSearchKernel) snapshotWarm() ([]core.WorkspaceSearchIndexWarmRequest, []error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.warmCalls), slices.Clone(k.warmCtxErrs)
}

func attachReadySearchWatchForTest(p *project) *documentWatch {
	slot := &documentWatch{}
	slot.finish(&batchSearchWatch{}, nil)
	slot.state()
	replaceSearchWatchForTest(p, slot)
	p.search.watchReady, p.search.watchAvailable = true, true
	return slot
}

func TestSearchIndexWarmStartsOnFindInFilesOpenAndReusesForQuery(t *testing.T) {
	k := newWarmSearchKernel(core.NewClient())
	h := newHarness(t, k)
	h.app.searchView.delay = 0
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("first line\nneedle token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	if calls, _ := k.snapshotWarm(); len(calls) != 0 {
		t.Fatalf("opening project warmed search index %d times, want 0", len(calls))
	}

	h.app.openFindInFiles(p, false)
	awaitStateWithin(t, h, 5*time.Second, "find-in-files watch and index warm", func() bool {
		calls, _ := k.snapshotWarm()
		return p.search.watchReady && !p.search.warmRunning && (p.search.warmReady || !p.search.watchAvailable || len(calls) > 0)
	})
	if !p.search.watchAvailable {
		t.Skip("recursive filesystem notifications are unavailable")
	}
	calls, _ := k.snapshotWarm()
	if len(calls) != 1 {
		t.Fatalf("warm calls after opening Find in Files = %d, want 1", len(calls))
	}
	if calls[0].Root != p.root || calls[0].MaxFileBytes != h.app.searchPreferences.MaxFileBytes || calls[0].IncludeIgnored {
		t.Fatalf("unexpected warm request: %+v (want root=%q maxFileBytes=%d includeIgnored=false)", calls[0], p.root, h.app.searchPreferences.MaxFileBytes)
	}
	if !p.search.indexUsed || !p.search.warmReady {
		t.Fatalf("search warm state = indexUsed:%v warmReady:%v, want true/true", p.search.indexUsed, p.search.warmReady)
	}

	h.app.searchView.query.SetText("needle")
	h.app.updateProjectSearch(p, searchQuery{text: "needle"})
	awaitStateWithinDiag(t, h, 5*time.Second, "first query after warm", func() bool {
		return !p.search.loading && (p.search.failed || len(p.search.matches) == 1)
	}, func() string {
		return fmt.Sprintf("loading=%v running=%v failed=%v watchReady=%v watchAvail=%v warmRunning=%v warmReady=%v matches=%+v",
			p.search.loading, p.search.running, p.search.failed, p.search.watchReady, p.search.watchAvailable, p.search.warmRunning, p.search.warmReady, p.search.matches)
	})
	if p.search.failed || len(p.search.matches) != 1 {
		t.Fatalf("first query after warm failed=%v matches=%+v", p.search.failed, p.search.matches)
	}
	h.app.searchView.query.SetText("first")
	h.app.updateProjectSearch(p, searchQuery{text: "first"})
	awaitStateWithinDiag(t, h, 5*time.Second, "second query after warm", func() bool {
		return !p.search.loading && (p.search.failed || len(p.search.matches) == 1)
	}, func() string {
		return fmt.Sprintf("loading=%v running=%v failed=%v matches=%+v", p.search.loading, p.search.running, p.search.failed, p.search.matches)
	})
	if p.search.failed || len(p.search.matches) != 1 {
		t.Fatalf("second query after warm failed=%v matches=%+v", p.search.failed, p.search.matches)
	}
	if got := k.invalidations.Load(); got != 1 {
		t.Fatalf("invalidations across warm + 2 queries = %d, want 1", got)
	}
	if p.search.matches[0].Path != "note.txt" {
		t.Fatalf("second query match = %+v, want note.txt", p.search.matches[0])
	}
}

func TestSearchIndexWarmCancelsWhenEverywhereClosesBeforeCompletion(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var closeOnce sync.Once
	unblock := func() { closeOnce.Do(func() { close(release) }) }
	defer unblock()

	k := newWarmSearchKernel(core.NewClient())
	k.onWarm = func(ctx context.Context, _ core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
		close(started)
		select {
		case <-ctx.Done():
			return core.WorkspaceSearchIndexStatus{}, ctx.Err()
		case <-release:
			return core.WorkspaceSearchIndexStatus{}, nil
		}
	}
	h := newHarness(t, k)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	h.open(t.TempDir())
	p := h.app.project
	attachReadySearchWatchForTest(p)

	h.app.openEverywhere(p)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("warm did not start when Search Everywhere opened")
	}

	h.app.closeEverywhere(p)
	awaitStateWithin(t, h, 5*time.Second, "canceled warm finishes", func() bool {
		_, errs := k.snapshotWarm()
		return len(errs) == 1
	})
	h.settle()
	_, errs := k.snapshotWarm()
	if !errors.Is(errs[0], context.Canceled) {
		t.Fatalf("warm context error on close = %v, want context.Canceled", errs[0])
	}
	if p.everywhere.watchAttached || (p.search.watch != nil && !p.tree.recursiveWatch) {
		t.Fatalf("closing Search Everywhere retained watch: attached=%v watch=%v recursiveTree=%v", p.everywhere.watchAttached, p.search.watch, p.tree.recursiveWatch)
	}
	if events := loggedEvents(logger, "app.background.operation_failed"); len(events) != 0 {
		t.Fatalf("canceled warm logged unexpected background failures: %+v", events)
	}
}

func TestSearchIndexWarmDoesNotRunOnStandaloneFile(t *testing.T) {
	k := newWarmSearchKernel(core.NewClient())
	file := filepath.Join(t.TempDir(), "alone.txt")
	if err := os.WriteFile(file, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	options := DesktopOptions(core.NewClient(), prefs, "test")
	options.Languages = []string{"en-US"}
	options.OpenFile = file
	h := newHarnessWithOptions(t, options)
	h.app.kernel = k
	h.app.openStandaloneFile(file)
	awaitStateWithin(t, h, 5*time.Second, "standalone project opened", func() bool { return h.app.project != nil })
	p := h.app.project
	h.app.openEverywhere(p)
	h.settle()
	if calls, _ := k.snapshotWarm(); len(calls) != 0 {
		t.Fatalf("standalone Search Everywhere warmed search index %d times, want 0", len(calls))
	}
	if p.search.watch != nil {
		t.Fatal("standalone Search Everywhere attached a filesystem watch")
	}
}

func TestSearchIndexWarmCloseProjectWaitsForInflightWarmBeforeCleanup(t *testing.T) {
	warmStarted := make(chan struct{})
	releaseWarm := make(chan struct{})
	var closeOnce sync.Once
	unblock := func() { closeOnce.Do(func() { close(releaseWarm) }) }
	defer unblock()

	k := newWarmSearchKernel(core.NewClient())
	k.onWarm = func(ctx context.Context, _ core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
		close(warmStarted)
		<-releaseWarm
		return core.WorkspaceSearchIndexStatus{}, ctx.Err()
	}
	h := newHarness(t, k)
	h.open(t.TempDir())
	p := h.app.project
	attachReadySearchWatchForTest(p)

	h.app.openFindInFiles(p, false)
	select {
	case <-warmStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("warm did not start")
	}
	beforeClose := k.invalidations.Load()
	h.app.closeProject()
	// Wait briefly only through deterministic state: while warm is blocked, cleanup must not
	// have run its trailing InvalidateWorkspaceSearch.
	if got := k.invalidations.Load(); got != beforeClose {
		t.Fatalf("cleanup invalidated index while warm was still running: before=%d after=%d", beforeClose, got)
	}
	unblock()
	awaitStateWithin(t, h, 5*time.Second, "cleanup invalidation after warm exits", func() bool {
		return k.invalidations.Load() == beforeClose+1
	})
	h.app.wait()
}

func TestSearchIndexWarmRespectsOptionsAndLogsFailure(t *testing.T) {
	var nextErr error
	var mu sync.Mutex
	setErr := func(err error) {
		mu.Lock()
		nextErr = err
		mu.Unlock()
	}
	k := newWarmSearchKernel(core.NewClient())
	k.onWarm = func(_ context.Context, _ core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
		mu.Lock()
		err := nextErr
		mu.Unlock()
		return core.WorkspaceSearchIndexStatus{FileCount: 1, PostingCount: 3}, err
	}
	h := newHarness(t, k)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	h.open(t.TempDir())
	p := h.app.project
	attachReadySearchWatchForTest(p)

	// includeGenerated and followSymlinks must skip warming because Core warms the default variant only.
	h.app.searchView.includeGenerated = true
	h.app.openFindInFiles(p, false)
	h.settle()
	if calls, _ := k.snapshotWarm(); len(calls) != 0 {
		t.Fatalf("warm ran with includeGenerated=true: %d calls", len(calls))
	}
	h.app.searchView.includeGenerated = false
	h.app.searchView.followSymlinks = true
	h.app.updateProjectSearch(p, searchQuery{followSymlinks: true})
	h.settle()
	if calls, _ := k.snapshotWarm(); len(calls) != 0 {
		t.Fatalf("warm ran with followSymlinks=true: %d calls", len(calls))
	}

	// Clearing unsupported options warms the default variant.
	h.app.searchView.followSymlinks = false
	h.app.updateProjectSearch(p, searchQuery{})
	awaitStateWithin(t, h, 5*time.Second, "default warm finishes", func() bool {
		calls, _ := k.snapshotWarm()
		return len(calls) == 1 && !p.search.warmRunning && p.search.warmReady
	})

	// Toggling includeIgnored re-warms with IncludeIgnored=true.
	h.app.searchView.includeIgnored = true
	h.app.updateProjectSearch(p, searchQuery{includeIgnored: true})
	awaitStateWithin(t, h, 5*time.Second, "includeIgnored warm finishes", func() bool {
		calls, _ := k.snapshotWarm()
		return len(calls) == 2 && !p.search.warmRunning && p.search.warmReady
	})
	calls, _ := k.snapshotWarm()
	if !calls[1].IncludeIgnored {
		t.Fatalf("second warm did not carry IncludeIgnored=true: %+v", calls[1])
	}

	// Both non-cancel failures and context.DeadlineExceeded log app.background.operation_failed,
	// show no user notice, and restore fullResync=true.
	for i, failure := range []error{errors.New("disk failure"), context.DeadlineExceeded} {
		setErr(failure)
		p.search.fullResync = true
		p.search.warmReady = false
		beforeLogs := len(loggedEvents(logger, "app.background.operation_failed"))
		beforeNotice := h.app.notice
		h.app.maybeWarmSearchIndex(p)
		awaitStateWithin(t, h, 5*time.Second, "failing warm finishes", func() bool {
			calls, _ := k.snapshotWarm()
			return len(calls) == 3+i && !p.search.warmRunning
		})
		events := loggedEvents(logger, "app.background.operation_failed")
		if len(events) != beforeLogs+1 {
			t.Fatalf("failure %v logged %d events, want %d", failure, len(events), beforeLogs+1)
		}
		if got := events[len(events)-1].Fields["operation"]; got != "workspace_search_index_warm" {
			t.Fatalf("logged operation = %v, want workspace_search_index_warm", got)
		}
		if h.app.notice != beforeNotice {
			t.Fatalf("background warm failure showed user notice %q", h.app.notice)
		}
		if !p.search.fullResync {
			t.Fatalf("failure %v did not restore fullResync=true", failure)
		}
	}
}

func TestSearchIndexWarmWaitsForWarmInvalidationBeforeConcurrentSearch(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		invStarted := make(chan struct{})
		releaseInv := make(chan struct{})
		var closeOnce sync.Once
		unblock := func() { closeOnce.Do(func() { close(releaseInv) }) }
		defer unblock()

		var searchInvCalls atomic.Int32
		var firstInvDone atomic.Bool
		k := newWarmSearchKernel(core.NewClient())
		k.onInvalidate = func(context.Context, string) error {
			if firstInvDone.CompareAndSwap(false, true) {
				close(invStarted)
				<-releaseInv
				return nil
			}
			searchInvCalls.Add(1)
			return nil
		}
		k.onWarm = func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
			return core.WorkspaceSearchIndexStatus{}, nil
		}
		k.onSearch = func(context.Context, core.WorkspaceSearchRequest) (core.WorkspaceSearchPage, error) {
			return core.WorkspaceSearchPage{Matches: []core.WorkspaceSearchMatch{{Kind: "content", Path: "a.go"}}}, nil
		}

		h := newHarness(t, k)
		h.app.searchView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		attachReadySearchWatchForTest(p)
		p.search.fullResync = true

		h.app.openFindInFiles(p, false)
		select {
		case <-invStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("warm invalidation did not start")
		}
		h.app.searchView.query.SetText("needle")
		h.app.updateProjectSearch(p, searchQuery{text: "needle"})
		awaitStateWithin(t, h, 5*time.Second, "search starts waiting on warm invalidation", func() bool {
			return p.search.running
		})
		if got := k.searchCalls.Load(); got != 0 {
			t.Fatalf("SearchWorkspacePage ran before warm invalidation finished: %d", got)
		}
		unblock()
		awaitStateWithin(t, h, 5*time.Second, "search finishes after warm invalidation", func() bool {
			return !p.search.loading && len(p.search.matches) == 1
		})
		if got := searchInvCalls.Load(); got != 0 {
			t.Fatalf("search ran redundant invalidation after successful warm invalidation: %d", got)
		}
	})

	t.Run("failure_falls_back_to_full", func(t *testing.T) {
		var invCount atomic.Int32
		k := newWarmSearchKernel(core.NewClient())
		k.onInvalidate = func(context.Context, string) error {
			if invCount.Add(1) == 1 {
				return errors.New("invalidate failed")
			}
			return nil
		}
		k.onWarm = func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
			return core.WorkspaceSearchIndexStatus{}, nil
		}
		k.onSearch = func(context.Context, core.WorkspaceSearchRequest) (core.WorkspaceSearchPage, error) {
			return core.WorkspaceSearchPage{Matches: []core.WorkspaceSearchMatch{{Kind: "content", Path: "b.go"}}}, nil
		}
		h := newHarness(t, k)
		h.app.searchView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		attachReadySearchWatchForTest(p)
		p.search.fullResync = true

		h.app.openFindInFiles(p, false)
		h.app.searchView.query.SetText("needle")
		h.app.updateProjectSearch(p, searchQuery{text: "needle"})
		awaitStateWithin(t, h, 5*time.Second, "search falls back to full invalidation", func() bool {
			return !p.search.loading && len(p.search.matches) == 1
		})
		if got := invCount.Load(); got != 2 {
			t.Fatalf("invalidate calls = %d, want 2 (failed warm + fallback search)", got)
		}
	})
}

func TestSearchIndexWarmRemoteWorkspaceRoutesOverSession(t *testing.T) {
	h, k, _, logger := remoteWorkspaceHarness(t)
	h.app.searchView.delay = 0
	k.put(remoteTestReadme, "# Project\nneedle\n")
	p := h.openRemoteTestProject(t)
	h.awaitWatching(p)

	h.app.openFindInFiles(p, false)
	awaitStateWithin(t, h, 5*time.Second, "remote warm completes", func() bool {
		return p.search.watchReady && !p.search.warmRunning && p.search.warmReady
	})
	if s := k.searched(); s.builds != 1 || !overSession(s.sessions) {
		t.Fatalf("remote warm builds=%d sessions=%q, want builds=1 over session-1", s.builds, s.sessions)
	}
	if event := loggedAny(t, logger, remoteTestHost, remoteTestHome); event != "" {
		t.Fatalf("logged the host or its paths: %s", event)
	}

	// After the remote watch reports LimitReached, warming must be skipped.
	k.lastWatch(t).deliver(t, func(events core.RemoteWatchEvents) { events.LimitReached() })
	h.await("the host out of watches", func() bool { return p.remote.watch.partial })
	built := k.searched().builds
	p.search.warmReady = false
	h.app.maybeWarmSearchIndex(p)
	h.settle()
	if got := k.searched().builds; got != built {
		t.Fatalf("warm ran while remote watch was partial: builds %d -> %d", built, got)
	}
}

func TestSearchIndexWarmStaleAndNextPagePreserveFullResync(t *testing.T) {
	t.Run("find_stale_callback_preserves_full_resync", func(t *testing.T) {
		invStarted := make(chan struct{})
		releaseInv := make(chan struct{})
		firstSearchStarted := make(chan struct{})
		releaseFirstSearch := make(chan struct{})
		var invOnce, searchOnce sync.Once
		unblockInv := func() { invOnce.Do(func() { close(releaseInv) }) }
		unblockSearch := func() { searchOnce.Do(func() { close(releaseFirstSearch) }) }
		defer unblockInv()
		defer unblockSearch()

		var invCount, searchCount atomic.Int32
		k := newWarmSearchKernel(core.NewClient())
		k.onInvalidate = func(context.Context, string) error {
			if invCount.Add(1) == 1 {
				close(invStarted)
				<-releaseInv
			}
			return nil
		}
		k.onWarm = func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
			return core.WorkspaceSearchIndexStatus{}, errors.New("warm failed")
		}
		k.onSearch = func(context.Context, core.WorkspaceSearchRequest) (core.WorkspaceSearchPage, error) {
			if searchCount.Add(1) == 1 {
				close(firstSearchStarted)
				<-releaseFirstSearch
			}
			return core.WorkspaceSearchPage{Matches: []core.WorkspaceSearchMatch{{Kind: "content", Path: "a.go"}}}, nil
		}

		h := newHarness(t, k)
		h.app.searchView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		watch := &batchSearchWatch{}
		slot := &documentWatch{}
		slot.finish(watch, nil)
		slot.state()
		replaceSearchWatchForTest(p, slot)
		p.search.watchReady, p.search.watchAvailable = true, true
		p.search.fullResync = true

		h.app.openFindInFiles(p, false)
		select {
		case <-invStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("warm invalidation did not start")
		}
		h.app.searchView.query.SetText("needle")
		h.app.updateProjectSearch(p, searchQuery{text: "needle"})
		awaitStateWithin(t, h, 5*time.Second, "search starts waiting on warm invalidation", func() bool {
			return p.search.running
		})
		unblockInv()
		select {
		case <-firstSearchStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("first search did not start")
		}
		awaitStateWithin(t, h, 5*time.Second, "failed warm marks fullResync and warmFailedInv", func() bool {
			return !p.search.warmRunning && p.search.fullResync && p.search.warmFailedInv != nil
		})

		// Deliver a file change while fullResync is true so queueSearchChanges drops the path and
		// bumps generation, then let the stale first search finish with err == nil.
		watch.names = []string{"edited.txt"}
		h.app.drainProjectSearchWatch(p, slot)
		unblockSearch()
		awaitStateWithin(t, h, 5*time.Second, "replacement search completes", func() bool {
			return searchCount.Load() == 2 && !p.search.running && !p.search.loading
		})
		if got := invCount.Load(); got != 2 {
			t.Fatalf("invalidate calls = %d, want 2 (warm invalidation + replacement full resync)", got)
		}
	})

	t.Run("everywhere_next_page_preserves_full_resync", func(t *testing.T) {
		invStarted := make(chan struct{})
		releaseInv := make(chan struct{})
		page2Started := make(chan struct{})
		releasePage2 := make(chan struct{})
		var invOnce, page2Once sync.Once
		unblockInv := func() { invOnce.Do(func() { close(releaseInv) }) }
		unblockPage2 := func() { page2Once.Do(func() { close(releasePage2) }) }
		defer unblockInv()
		defer unblockPage2()

		var pageCount atomic.Int32
		var blockNextInv, failNextWarm atomic.Bool
		nextCursor := "page-2"
		k := newWarmSearchKernel(core.NewClient())
		k.onInvalidate = func(context.Context, string) error {
			if blockNextInv.CompareAndSwap(true, false) {
				close(invStarted)
				<-releaseInv
			}
			return nil
		}
		k.onWarm = func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
			if failNextWarm.Load() {
				return core.WorkspaceSearchIndexStatus{}, errors.New("warm failed")
			}
			return core.WorkspaceSearchIndexStatus{}, nil
		}
		k.onEverywhere = func(context.Context, core.EverywhereSearchRequest) (core.EverywhereSearchPage, error) {
			if pageCount.Add(1) == 1 {
				return core.EverywhereSearchPage{
					Matches:    []core.WorkspaceSearchMatch{{Kind: "content", Path: "a.go"}},
					NextCursor: &nextCursor,
				}, nil
			}
			close(page2Started)
			<-releasePage2
			return core.EverywhereSearchPage{
				Matches: []core.WorkspaceSearchMatch{{Kind: "content", Path: "b.go"}},
			}, nil
		}

		h := newHarness(t, k)
		h.app.everywhereView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		attachReadySearchWatchForTest(p)

		h.app.openEverywhere(p)
		awaitStateWithinDiag(t, h, 5*time.Second, "initial warm completes", func() bool {
			return !p.search.warmRunning && p.search.warmReady && k.invalidations.Load() == 1
		}, func() string {
			return fmt.Sprintf("warmRunning=%v warmReady=%v inv=%d fullResync=%v watchReady=%v watchAvail=%v open=%v",
				p.search.warmRunning, p.search.warmReady, k.invalidations.Load(), p.everywhere.fullResync, p.everywhere.watchReady, p.everywhere.watchAvailable, h.app.everywhereView.open)
		})
		h.app.everywhereView.query.SetText("needle")
		h.app.updateEverywhere(p, "needle", 0)
		awaitStateWithin(t, h, 5*time.Second, "everywhere page 1 completes", func() bool {
			return !p.everywhere.running && p.everywhere.cursor != nil
		})

		// Start a second warm that consumes everywhere.fullResync and blocks in InvalidateWorkspaceSearch,
		// then start page 2 (which skips invalidation) before the warm fails.
		p.everywhere.fullResync = true
		p.search.warmReady = false
		blockNextInv.Store(true)
		failNextWarm.Store(true)
		h.app.maybeWarmSearchIndex(p)
		select {
		case <-invStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("second warm invalidation did not start")
		}
		h.app.runEverywhere(p, true)
		select {
		case <-page2Started:
		case <-time.After(5 * time.Second):
			t.Fatal("everywhere page 2 did not start")
		}
		unblockInv()
		awaitStateWithin(t, h, 5*time.Second, "second failed warm marks everywhere fullResync", func() bool {
			return !p.search.warmRunning && p.everywhere.fullResync && p.search.warmFailedEverywhereInv != nil
		})
		invBeforePage2 := k.invalidations.Load()
		failNextWarm.Store(false)
		unblockPage2()
		awaitStateWithin(t, h, 5*time.Second, "everywhere page 2 and follow-up warm complete", func() bool {
			return !p.everywhere.running && !p.search.warmRunning
		})
		if got := k.invalidations.Load(); got != invBeforePage2+1 {
			t.Fatalf("invalidate calls after page 2 = %d, want %d (page 2 must preserve fullResync for follow-up warm)", got, invBeforePage2+1)
		}
	})

	t.Run("find_next_page_preserves_full_resync", func(t *testing.T) {
		var pageCount atomic.Int32
		nextCursor := "page-2"
		k := newWarmSearchKernel(core.NewClient())
		k.onWarm = func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
			return core.WorkspaceSearchIndexStatus{}, nil
		}
		k.onSearch = func(context.Context, core.WorkspaceSearchRequest) (core.WorkspaceSearchPage, error) {
			if pageCount.Add(1) == 1 {
				return core.WorkspaceSearchPage{
					Matches:    []core.WorkspaceSearchMatch{{Kind: "content", Path: "a.go"}},
					NextCursor: &nextCursor,
				}, nil
			}
			return core.WorkspaceSearchPage{
				Matches: []core.WorkspaceSearchMatch{{Kind: "content", Path: "b.go"}},
			}, nil
		}

		h := newHarness(t, k)
		h.app.searchView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		attachReadySearchWatchForTest(p)

		h.app.openFindInFiles(p, false)
		awaitStateWithin(t, h, 5*time.Second, "initial warm completes", func() bool {
			return !p.search.warmRunning && p.search.warmReady
		})
		h.app.searchView.query.SetText("needle")
		h.app.updateProjectSearch(p, searchQuery{text: "needle"})
		awaitStateWithin(t, h, 5*time.Second, "find page 1 completes", func() bool {
			return !p.search.running && p.search.cursor != nil && len(p.search.matches) == 1
		})

		p.search.fullResync = true
		invBeforePage2 := k.invalidations.Load()
		h.app.loadMoreProjectSearch(p)
		awaitStateWithin(t, h, 5*time.Second, "find page 2 completes", func() bool {
			return !p.search.running && !p.search.warmRunning && len(p.search.matches) == 2
		})
		if got := k.invalidations.Load(); got != invBeforePage2+1 {
			t.Fatalf("invalidate calls after page 2 = %d, want %d (page 2 must preserve fullResync for follow-up warm)", got, invBeforePage2+1)
		}
	})

	t.Run("find_next_page_preserves_pending_changes", func(t *testing.T) {
		var pageCount atomic.Int32
		nextCursor := "page-2"
		base := newWarmSearchKernel(core.NewClient())
		base.onWarm = func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
			return core.WorkspaceSearchIndexStatus{}, nil
		}
		base.onSearch = func(context.Context, core.WorkspaceSearchRequest) (core.WorkspaceSearchPage, error) {
			if pageCount.Add(1) == 1 {
				return core.WorkspaceSearchPage{
					Matches:    []core.WorkspaceSearchMatch{{Kind: "content", Path: "a.go"}},
					NextCursor: &nextCursor,
				}, nil
			}
			return core.WorkspaceSearchPage{
				Matches: []core.WorkspaceSearchMatch{{Kind: "content", Path: "b.go"}},
			}, nil
		}
		k := &paginatedBatchSearchKernel{warmSearchKernel: base}

		h := newHarness(t, k)
		h.app.searchView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		attachReadySearchWatchForTest(p)

		h.app.openFindInFiles(p, false)
		awaitStateWithin(t, h, 5*time.Second, "initial warm completes", func() bool {
			return !p.search.warmRunning && p.search.warmReady
		})
		h.app.searchView.query.SetText("needle")
		h.app.updateProjectSearch(p, searchQuery{text: "needle"})
		awaitStateWithin(t, h, 5*time.Second, "find page 1 completes", func() bool {
			return !p.search.running && p.search.cursor != nil && len(p.search.matches) == 1
		})

		p.search.pending = []string{"edited.txt"}
		h.app.loadMoreProjectSearch(p)
		awaitStateWithin(t, h, 5*time.Second, "find page 2 completes", func() bool {
			return !p.search.running && !p.search.loading && len(p.search.matches) == 2
		})
		if k.filtered.Load() != 0 || k.updated.Load() != 0 {
			t.Fatalf("pagination unexpectedly synced index: filtered=%d updated=%d", k.filtered.Load(), k.updated.Load())
		}
		h.app.updateProjectSearch(p, searchQuery{text: "other"})
		awaitStateWithin(t, h, 5*time.Second, "next query applies pending changes", func() bool {
			return !p.search.running && !p.search.loading
		})
		if k.filtered.Load() != 1 || k.updated.Load() != 1 {
			t.Fatalf("next query after pagination filtered=%d updated=%d, want 1/1", k.filtered.Load(), k.updated.Load())
		}
	})
}

func TestSearchPreferencesSaveRewarmsAndResyncs(t *testing.T) {
	t.Run("find_in_files_empty_query_rewarms_after_save_and_refresh", func(t *testing.T) {
		k := newWarmSearchKernel(core.NewClient())
		k.onWarm = func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
			return core.WorkspaceSearchIndexStatus{}, nil
		}
		h := newHarness(t, k)
		h.app.searchView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		attachReadySearchWatchForTest(p)

		h.app.openFindInFiles(p, false)
		awaitStateWithin(t, h, 5*time.Second, "initial find warm completes", func() bool {
			calls, _ := k.snapshotWarm()
			return len(calls) == 1 && !p.search.warmRunning && p.search.warmReady
		})
		initialInv := k.invalidations.Load()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		prefs := appSearchPreferences{app: h.app}
		baseline, err := prefs.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		newLimit := uint64(32 << 20)
		if _, err := prefs.Save(ctx, baseline, core.StoredSearchPreferences{MaxFileBytes: &newLimit}); err != nil {
			t.Fatal(err)
		}
		awaitStateWithinDiag(t, h, 5*time.Second, "find re-warms after preferences save", func() bool {
			calls, _ := k.snapshotWarm()
			return len(calls) == 2 && k.invalidations.Load() == initialInv+1 && !p.search.warmRunning && p.search.warmReady
		}, func() string {
			calls, _ := k.snapshotWarm()
			return fmt.Sprintf("warmCalls=%d inv=%d (want %d) warmRunning=%v warmReady=%v fullResync=%v maxFileBytes=%d",
				len(calls), k.invalidations.Load(), initialInv+1, p.search.warmRunning, p.search.warmReady, p.search.fullResync, h.app.searchPreferences.MaxFileBytes)
		})
		calls, _ := k.snapshotWarm()
		if calls[1].MaxFileBytes != newLimit {
			t.Fatalf("warm after save used MaxFileBytes=%d, want %d", calls[1].MaxFileBytes, newLimit)
		}

		h.app.refreshProjectSearch(p)
		awaitStateWithinDiag(t, h, 5*time.Second, "find re-warms after refresh with empty query", func() bool {
			calls, _ := k.snapshotWarm()
			return len(calls) == 3 && k.invalidations.Load() == initialInv+2 && !p.search.warmRunning && p.search.warmReady
		}, func() string {
			calls, _ := k.snapshotWarm()
			return fmt.Sprintf("warmCalls=%d inv=%d (want %d) warmRunning=%v warmReady=%v fullResync=%v",
				len(calls), k.invalidations.Load(), initialInv+2, p.search.warmRunning, p.search.warmReady, p.search.fullResync)
		})
	})

	t.Run("everywhere_open_resyncs_and_rewarms_on_save", func(t *testing.T) {
		k := newWarmSearchKernel(core.NewClient())
		k.onWarm = func(context.Context, core.WorkspaceSearchIndexWarmRequest) (core.WorkspaceSearchIndexStatus, error) {
			return core.WorkspaceSearchIndexStatus{}, nil
		}
		h := newHarness(t, k)
		h.app.everywhereView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		attachReadySearchWatchForTest(p)

		h.app.openEverywhere(p)
		awaitStateWithin(t, h, 5*time.Second, "initial everywhere warm completes", func() bool {
			calls, _ := k.snapshotWarm()
			return len(calls) == 1 && k.invalidations.Load() == 1 && !p.search.warmRunning && p.search.warmReady
		})
		p.everywhere.query = "needle"

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		prefs := appSearchPreferences{app: h.app}
		baseline, err := prefs.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		newLimit := uint64(32 << 20)
		if _, err := prefs.Save(ctx, baseline, core.StoredSearchPreferences{MaxFileBytes: &newLimit}); err != nil {
			t.Fatal(err)
		}
		awaitStateWithinDiag(t, h, 5*time.Second, "everywhere re-warms and invalidates after preferences save", func() bool {
			calls, _ := k.snapshotWarm()
			return p.everywhere.query == "" && len(calls) == 2 && k.invalidations.Load() == 2 && !p.search.warmRunning && p.search.warmReady
		}, func() string {
			calls, _ := k.snapshotWarm()
			return fmt.Sprintf("query=%q warmCalls=%d inv=%d warmRunning=%v warmReady=%v fullResync=%v maxFileBytes=%d",
				p.everywhere.query, len(calls), k.invalidations.Load(), p.search.warmRunning, p.search.warmReady, p.everywhere.fullResync, h.app.searchPreferences.MaxFileBytes)
		})
		calls, _ := k.snapshotWarm()
		if calls[1].MaxFileBytes != newLimit {
			t.Fatalf("everywhere warm after save used MaxFileBytes=%d, want %d", calls[1].MaxFileBytes, newLimit)
		}
	})

	t.Run("everywhere_open_without_warm_marks_full_resync_on_save", func(t *testing.T) {
		k := newWarmSearchKernel(core.NewClient())
		k.onEverywhere = func(context.Context, core.EverywhereSearchRequest) (core.EverywhereSearchPage, error) {
			return core.EverywhereSearchPage{Matches: []core.WorkspaceSearchMatch{{Kind: "content", Path: "a.go"}}}, nil
		}
		h := newHarness(t, k)
		h.app.everywhereView.delay = 0
		h.open(t.TempDir())
		p := h.app.project
		attachReadySearchWatchForTest(p)
		h.app.everywhereView.followSymlinks = true
		h.app.openEverywhere(p)
		p.everywhere.fullResync = false
		p.everywhere.query = "needle"

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		prefs := appSearchPreferences{app: h.app}
		baseline, err := prefs.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		newLimit := uint64(32 << 20)
		if _, err := prefs.Save(ctx, baseline, core.StoredSearchPreferences{MaxFileBytes: &newLimit}); err != nil {
			t.Fatal(err)
		}
		awaitStateWithin(t, h, 5*time.Second, "preferences save applied", func() bool {
			return h.app.searchPreferences.MaxFileBytes == newLimit && p.everywhere.query == ""
		})
		invBefore := k.invalidations.Load()
		h.app.everywhereView.query.SetText("needle")
		h.app.updateEverywhere(p, "needle", 0)
		awaitStateWithin(t, h, 5*time.Second, "everywhere search after save completes", func() bool {
			return !p.everywhere.running && !p.everywhere.loading && len(p.everywhere.matches) == 1
		})
		if got := k.invalidations.Load(); got != invBefore+1 {
			t.Fatalf("invalidate calls after save and everywhere query = %d, want %d", got, invBefore+1)
		}
	})
}
