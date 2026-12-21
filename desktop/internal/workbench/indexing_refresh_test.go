package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func searchContainsPath(matches []core.WorkspaceSearchMatch, want string) bool {
	for _, m := range matches {
		if m.Path == want {
			return true
		}
	}
	return false
}

type spyIndexingKernel struct {
	*testKernel
	mu             sync.Mutex
	configureCalls int
	refreshCalls   int
	releaseCalls   int
	discoverCalls  atomic.Int32
	lastOwner      string
	lastRevision   uint64

	onConfigure func(ctx context.Context, root, owner string, policy core.IndexingPolicy, refresh bool) (core.IndexingStatus, error)
	onRefresh   func(ctx context.Context, root, owner string, revision uint64) (core.IndexingStatus, error)
}

func (k *spyIndexingKernel) ConfigureIndexing(ctx context.Context, root, owner string, policy core.IndexingPolicy, refresh bool) (core.IndexingStatus, error) {
	k.mu.Lock()
	k.configureCalls++
	k.lastOwner = owner
	fn := k.onConfigure
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root, owner, policy, refresh)
	}
	status, err := k.testKernel.ConfigureIndexing(ctx, root, owner, policy, refresh)
	if err == nil {
		k.mu.Lock()
		k.lastRevision = status.Revision
		k.mu.Unlock()
	}
	return status, err
}

func (k *spyIndexingKernel) RefreshIndexing(ctx context.Context, root, owner string, revision uint64) (core.IndexingStatus, error) {
	k.mu.Lock()
	k.refreshCalls++
	k.lastOwner = owner
	k.lastRevision = revision
	fn := k.onRefresh
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root, owner, revision)
	}
	return k.testKernel.RefreshIndexing(ctx, root, owner, revision)
}

func (k *spyIndexingKernel) ReleaseIndexing(ctx context.Context, root, owner string, revision uint64) (bool, error) {
	k.mu.Lock()
	k.releaseCalls++
	k.mu.Unlock()
	return k.testKernel.ReleaseIndexing(ctx, root, owner, revision)
}

func (k *spyIndexingKernel) DiscoverWorkspaceRepositories(ctx context.Context, root string) (core.WorkspaceRepositoriesResult, error) {
	k.discoverCalls.Add(1)
	return k.testKernel.DiscoverWorkspaceRepositories(ctx, root)
}

func (k *spyIndexingKernel) counts() (configure, refresh, release int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.configureCalls, k.refreshCalls, k.releaseCalls
}

func (k *spyIndexingKernel) resetCounts() {
	k.mu.Lock()
	k.configureCalls = 0
	k.refreshCalls = 0
	k.releaseCalls = 0
	k.mu.Unlock()
	k.discoverCalls.Store(0)
}

func stopNativeWatches(p *project) {
	p.tree.recursiveWatch = false
	if p.search.watch != nil {
		p.search.watch.close()
		p.search.watch = nil
	}
	for path, slot := range p.tree.watches {
		slot.close()
		delete(p.tree.watches, path)
	}
}

// Updating a .gitignore file via refreshIndexingForChangedFiles must call RefreshIndexing
// with the live owner/revision lease instead of reinstalling via ConfigureIndexing.
func TestGitIgnoreChangeRefreshesIndexingWithoutReplacingLease(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	gitRun(t, root, "init", "--quiet")
	target := filepath.Join(root, "ignored", "deep", "Excluded.txt")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("needle_refresh_gitignore\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	k := &spyIndexingKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	h.open(root)
	p := h.app.project
	h.await("initial indexing policy installed", func() bool {
		return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing && !p.indexing.refreshing
	})
	initialRev := p.indexing.status.Revision
	initialOwner := p.indexing.owner

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	matches, err := k.SearchWorkspace(ctx, core.WorkspaceSearchRequest{
		Root: root, Query: "needle_refresh_gitignore", MaxResults: 10,
	})
	if err != nil || !searchContainsPath(matches, "ignored/deep/Excluded.txt") {
		t.Fatalf("expected file indexed before .gitignore change, got matches=%+v err=%v", matches, err)
	}

	// Stop native watches so the direct refreshIndexingForChangedFiles call is counted deterministically.
	h.app.closeGitObservation(p)
	stopNativeWatches(p)
	h.settle()

	k.resetCounts()
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("ignored/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.app.refreshIndexingForChangedFiles(p, []string{".gitignore"})
	h.await("search reflects new .gitignore", func() bool {
		if p.indexing.refreshing {
			return false
		}
		c, done := context.WithTimeout(t.Context(), 5*time.Second)
		defer done()
		res, searchErr := k.SearchWorkspace(c, core.WorkspaceSearchRequest{
			Root: root, Query: "needle_refresh_gitignore", MaxResults: 10,
		})
		return searchErr == nil && !searchContainsPath(res, "ignored/deep/Excluded.txt")
	})

	conf, ref, _ := k.counts()
	if conf != 0 || ref != 1 {
		t.Fatalf(".gitignore refresh counts: configure=%d refresh=%d, want 0 and 1", conf, ref)
	}
	if p.indexing.status.Revision != initialRev {
		t.Fatalf(".gitignore refresh replaced release token: got revision=%d, want %d", p.indexing.status.Revision, initialRev)
	}
	if k.lastOwner != initialOwner || k.lastRevision != initialRev {
		t.Fatalf("RefreshIndexing called with owner=%q rev=%d, want %q rev=%d", k.lastOwner, k.lastRevision, initialOwner, initialRev)
	}
}

// Adding a pattern to .git/info/exclude and receiving the metadata watch event via
// finishGitObservation must call RefreshIndexing (without double-calling repo discovery)
// and invalidate Core's cached Git ignore decisions; plain index writes must not refresh.
func TestGitObservationIgnoreRuleAndExcludeRefreshIndexing(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	gitRun(t, root, "init", "--quiet")
	target := filepath.Join(root, "localignored", "secret.txt")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("needle_refresh_info_exclude\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	k := &spyIndexingKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	h.open(root)
	p := h.app.project
	h.await("initial indexing policy and git metadata installed", func() bool {
		return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing && !p.indexing.refreshing && p.observe.metadata != nil && !p.nested.discovering
	})
	initialRev := p.indexing.status.Revision

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	matches, err := k.SearchWorkspace(ctx, core.WorkspaceSearchRequest{
		Root: root, Query: "needle_refresh_info_exclude", MaxResults: 10,
	})
	if err != nil || !searchContainsPath(matches, "localignored/secret.txt") {
		t.Fatalf("expected file indexed before info/exclude change, got matches=%+v err=%v", matches, err)
	}

	// Plain index writes must not trigger RefreshIndexing.
	k.resetCounts()
	indexPath := filepath.Join(p.observe.metadata.GitDirectory, "index")
	indexEvents := []core.GitMetadataEvent{{Kind: "metadata", IndexOnly: true}}
	h.app.finishGitObservation(p, gitChangeScope{
		status:           true,
		nestedStructural: gitMetadataPathsAffectRepos(*p.observe.metadata, []string{indexPath}, indexEvents, nil),
		ignoreRule:       gitMetadataPathsAffectIndexing(*p.observe.metadata, []string{indexPath}, indexEvents, nil),
	})
	h.settle()
	if conf, ref, _ := k.counts(); conf != 0 || ref != 0 {
		t.Fatalf("index-only write triggered indexing calls: configure=%d refresh=%d, want 0/0", conf, ref)
	}

	// Close native watches so writing info/exclude doesn't race with the direct finishGitObservation call.
	meta := *p.observe.metadata
	h.app.closeGitObservation(p)
	stopNativeWatches(p)
	h.settle()
	excludePath := filepath.Join(meta.GitCommonDirectory, "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, []byte("localignored/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k.resetCounts()
	events := []core.GitMetadataEvent{{Kind: "metadata"}}
	h.app.finishGitObservation(p, gitChangeScope{
		status:           true,
		history:          true,
		nestedStructural: gitMetadataPathsAffectRepos(meta, []string{excludePath}, events, nil),
		ignoreRule:       gitMetadataPathsAffectIndexing(meta, []string{excludePath}, events, nil),
	})

	h.await("search reflects info/exclude update and repo discovery runs", func() bool {
		if p.indexing.refreshing || p.nested.discovering {
			return false
		}
		if k.discoverCalls.Load() == 0 {
			return false
		}
		c, done := context.WithTimeout(t.Context(), 5*time.Second)
		defer done()
		res, searchErr := k.SearchWorkspace(c, core.WorkspaceSearchRequest{
			Root: root, Query: "needle_refresh_info_exclude", MaxResults: 10,
		})
		return searchErr == nil && !searchContainsPath(res, "localignored/secret.txt")
	})

	conf, ref, _ := k.counts()
	if conf != 0 || ref != 1 {
		t.Fatalf("info/exclude counts: configure=%d refresh=%d, want 0/1", conf, ref)
	}
	if got := k.discoverCalls.Load(); got != 1 {
		t.Fatalf("info/exclude discovery calls = %d, want 1 (no double call)", got)
	}
	if p.indexing.status.Revision != initialRev {
		t.Fatalf("info/exclude refresh replaced release token: got revision=%d, want %d", p.indexing.status.Revision, initialRev)
	}
}

// excludeLocally and addToGitignore must refresh Core's indexing decisions so newly excluded
// directories are dropped from SearchWorkspace even without a metadata watcher event.
func TestExcludeLocallyAndAddToGitignoreRefreshIndexing(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	gitRun(t, root, "init", "--quiet")
	outFile := filepath.Join(root, "out", "artifact.txt")
	genFile := filepath.Join(root, "gen", "generated.txt")
	for _, f := range []struct{ path, body string }{
		{outFile, "needle_refresh_exclude_locally\n"},
		{genFile, "needle_refresh_add_gitignore\n"},
	} {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.path, []byte(f.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	k := &spyIndexingKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	h.open(root)
	p := h.app.project
	h.await("initial indexing policy installed", func() bool {
		return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing
	})
	initialRev := p.indexing.status.Revision

	// Stop native watches so git_exclude.go's direct refreshGitIndexing call is counted deterministically.
	h.app.closeGitObservation(p)
	stopNativeWatches(p)
	h.settle()

	k.resetCounts()
	h.app.excludeLocally(p, core.GitChange{Path: "out/", Untracked: true})
	h.await("search reflects excludeLocally", func() bool {
		if p.indexing.refreshing {
			return false
		}
		c, done := context.WithTimeout(t.Context(), 5*time.Second)
		defer done()
		res, searchErr := k.SearchWorkspace(c, core.WorkspaceSearchRequest{
			Root: root, Query: "needle_refresh_exclude_locally", MaxResults: 10,
		})
		return searchErr == nil && !searchContainsPath(res, "out/artifact.txt")
	})
	if conf, ref, _ := k.counts(); conf != 0 || ref != 1 || p.indexing.status.Revision != initialRev {
		t.Fatalf("excludeLocally: configure=%d refresh=%d rev=%d (want 0/1/%d)", conf, ref, p.indexing.status.Revision, initialRev)
	}

	k.resetCounts()
	h.app.addToGitignore(p, core.GitChange{Path: "gen/", Untracked: true})
	h.await("search reflects addToGitignore", func() bool {
		if p.indexing.refreshing {
			return false
		}
		c, done := context.WithTimeout(t.Context(), 5*time.Second)
		defer done()
		res, searchErr := k.SearchWorkspace(c, core.WorkspaceSearchRequest{
			Root: root, Query: "needle_refresh_add_gitignore", MaxResults: 10,
		})
		return searchErr == nil && !searchContainsPath(res, "gen/generated.txt")
	})
	if conf, ref, _ := k.counts(); conf != 0 || ref != 1 || p.indexing.status.Revision != initialRev {
		t.Fatalf("addToGitignore: configure=%d refresh=%d rev=%d (want 0/1/%d)", conf, ref, p.indexing.status.Revision, initialRev)
	}
}

func TestGitIndexingRefreshCoalescesDuringInstallAndRefresh(t *testing.T) {
	installEntered := make(chan struct{}, 1)
	releaseInstall := make(chan struct{})
	refreshEntered := make(chan int, 4)
	releaseFirstRefresh := make(chan struct{})
	var refreshSeq atomic.Int32

	k := &spyIndexingKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		onConfigure: func(ctx context.Context, root, owner string, policy core.IndexingPolicy, refresh bool) (core.IndexingStatus, error) {
			select {
			case installEntered <- struct{}{}:
			default:
			}
			select {
			case <-releaseInstall:
			case <-ctx.Done():
				return core.IndexingStatus{}, ctx.Err()
			}
			return core.IndexingStatus{Revision: 42}, nil
		},
		onRefresh: func(ctx context.Context, root, owner string, revision uint64) (core.IndexingStatus, error) {
			n := int(refreshSeq.Add(1))
			refreshEntered <- n
			if n == 1 {
				select {
				case <-releaseFirstRefresh:
				case <-ctx.Done():
					return core.IndexingStatus{}, ctx.Err()
				}
			}
			return core.IndexingStatus{Revision: revision}, nil
		},
	}

	h := newHarness(t, k)
	root := t.TempDir()
	h.app.openProject(root)
	p := h.app.project

	h.await("ConfigureIndexing to start", func() bool {
		select {
		case <-installEntered:
			return true
		default:
			return false
		}
	})

	// Queue multiple refreshes while ConfigureIndexing is in flight; they must coalesce into one trailing RefreshIndexing.
	if !h.app.refreshGitIndexing(p) || !h.app.refreshGitIndexing(p) {
		t.Fatal("expected refreshes during installIndexing to be queued")
	}
	close(releaseInstall)

	h.await("trailing RefreshIndexing starts after install", func() bool {
		select {
		case n := <-refreshEntered:
			if n != 1 {
				t.Errorf("first refresh sequence = %d, want 1", n)
			}
			return true
		default:
			return false
		}
	})

	// Queue multiple refreshes while the first RefreshIndexing is in flight; they must coalesce into exactly one second call.
	if !h.app.refreshGitIndexing(p) || !h.app.refreshGitIndexing(p) || !h.app.refreshGitIndexing(p) {
		t.Fatal("expected refreshes during in-flight refresh to be queued")
	}
	close(releaseFirstRefresh)

	h.await("coalesced follow-up RefreshIndexing starts", func() bool {
		select {
		case n := <-refreshEntered:
			if n != 2 {
				t.Errorf("second refresh sequence = %d, want 2", n)
			}
			return true
		default:
			return false
		}
	})
	h.await("indexing refresh settles", func() bool {
		return !p.indexing.installing && !p.indexing.refreshing && !p.indexing.refreshPending
	})
	if conf, ref, _ := k.counts(); conf != 1 || ref != 2 {
		t.Fatalf("coalesced counts: configure=%d refresh=%d, want 1/2", conf, ref)
	}
}

func TestGitIndexingRefreshCloseAndFailureLogging(t *testing.T) {
	t.Run("close drops stale response without logging", func(t *testing.T) {
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		var releaseOnce sync.Once
		unlock := func() { releaseOnce.Do(func() { close(release) }) }
		defer unlock()
		k := &spyIndexingKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onRefresh: func(ctx context.Context, root, owner string, revision uint64) (core.IndexingStatus, error) {
				entered <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
				}
				return core.IndexingStatus{}, context.Canceled
			},
		}
		logger := &treeRecordingLog{}
		h := newHarness(t, k)
		h.app.logSink = logger
		h.open(t.TempDir())
		p := h.app.project
		h.await("initial indexing installed", func() bool {
			return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing
		})

		if !h.app.refreshGitIndexing(p) {
			t.Fatal("expected RefreshIndexing to start")
		}
		h.await("RefreshIndexing entered", func() bool {
			select {
			case <-entered:
				return true
			default:
				return false
			}
		})
		h.app.releaseIndexing(p)
		unlock()
		h.settle()
		logger.mu.Lock()
		for _, rec := range logger.events {
			if rec.Event == backgroundFailedEvent && rec.Fields["operation"] == "workspace_indexing_refresh" {
				logger.mu.Unlock()
				t.Fatalf("unexpected backgroundFailed log on close: %+v", rec)
			}
		}
		logger.mu.Unlock()
	})

	t.Run("canceled project context drops error without logging", func(t *testing.T) {
		entered := make(chan struct{}, 1)
		k := &spyIndexingKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onRefresh: func(ctx context.Context, root, owner string, revision uint64) (core.IndexingStatus, error) {
				entered <- struct{}{}
				<-ctx.Done()
				return core.IndexingStatus{}, ctx.Err()
			},
		}
		logger := &treeRecordingLog{}
		h := newHarness(t, k)
		h.app.logSink = logger
		h.open(t.TempDir())
		p := h.app.project
		h.await("initial indexing installed", func() bool {
			return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing
		})

		origCtx := p.ctx
		ctx, cancel := context.WithCancel(origCtx)
		p.ctx = ctx
		defer func() {
			cancel()
			p.ctx = origCtx
		}()
		if !h.app.refreshGitIndexing(p) {
			t.Fatal("expected RefreshIndexing to start")
		}
		h.await("RefreshIndexing entered", func() bool {
			select {
			case <-entered:
				return true
			default:
				return false
			}
		})
		cancel()
		h.await("canceled refresh settled", func() bool {
			return !p.indexing.refreshing
		})
		logger.mu.Lock()
		for _, rec := range logger.events {
			if rec.Event == backgroundFailedEvent && rec.Fields["operation"] == "workspace_indexing_refresh" {
				logger.mu.Unlock()
				t.Fatalf("unexpected backgroundFailed log on canceled project context: %+v", rec)
			}
		}
		logger.mu.Unlock()
	})

	t.Run("install failure with policyErr drains pending refresh and discovery", func(t *testing.T) {
		k := &spyIndexingKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		h.open(t.TempDir())
		p := h.app.project
		h.await("initial indexing installed", func() bool {
			return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing && !p.nested.discovering
		})

		k.resetCounts()
		p.indexing.sharedConfigEnabled = true
		p.indexing.sharedRules = json.RawMessage(`{"marks":[]}`)
		h.app.installIndexing(p, true)
		if !h.app.refreshGitIndexing(p) {
			t.Fatal("expected pending refresh to queue behind installIndexing")
		}
		h.await("policyErr install drains trailing refresh and discovery", func() bool {
			return !p.indexing.installing && !p.indexing.refreshing && !p.indexing.refreshPending && !p.nested.discovering && k.discoverCalls.Load() == 1
		})
		if conf, ref, _ := k.counts(); conf != 0 || ref != 1 {
			t.Fatalf("policyErr install counts: configure=%d refresh=%d, want 0/1", conf, ref)
		}
	})

	t.Run("deadline error logs backgroundFailed and still discovers nested repos", func(t *testing.T) {
		k := &spyIndexingKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onRefresh: func(ctx context.Context, root, owner string, revision uint64) (core.IndexingStatus, error) {
				return core.IndexingStatus{}, context.DeadlineExceeded
			},
		}
		logger := &treeRecordingLog{}
		h := newHarness(t, k)
		h.app.logSink = logger
		h.open(t.TempDir())
		p := h.app.project
		h.await("initial indexing installed", func() bool {
			return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing
		})
		k.resetCounts()
		if !h.app.refreshGitIndexing(p) {
			t.Fatal("expected RefreshIndexing to start")
		}
		h.await("refresh failure handled and nested discovery ran", func() bool {
			return !p.indexing.refreshing && k.discoverCalls.Load() == 1
		})
		found := false
		logger.mu.Lock()
		for _, rec := range logger.events {
			if rec.Event == backgroundFailedEvent && rec.Fields["operation"] == "workspace_indexing_refresh" {
				found = true
			}
		}
		events := append([]core.LogEvent(nil), logger.events...)
		logger.mu.Unlock()
		if !found {
			t.Fatalf("expected backgroundFailed log for workspace_indexing_refresh, got %+v", events)
		}
	})

	t.Run("unexpected cancelled error while live logs backgroundFailed", func(t *testing.T) {
		k := &spyIndexingKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			onRefresh: func(ctx context.Context, root, owner string, revision uint64) (core.IndexingStatus, error) {
				return core.IndexingStatus{}, &core.Error{Command: "workspace.refreshIndexing", Code: core.CodeCancelled, Message: "Indexing lease changed"}
			},
		}
		logger := &treeRecordingLog{}
		h := newHarness(t, k)
		h.app.logSink = logger
		h.open(t.TempDir())
		p := h.app.project
		h.await("initial indexing installed", func() bool {
			return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing
		})
		if !h.app.refreshGitIndexing(p) {
			t.Fatal("expected RefreshIndexing to start")
		}
		h.await("core cancelled failure handled", func() bool {
			return !p.indexing.refreshing
		})
		found := false
		logger.mu.Lock()
		for _, rec := range logger.events {
			if rec.Event == backgroundFailedEvent && rec.Fields["operation"] == "workspace_indexing_refresh" {
				found = true
			}
		}
		events := append([]core.LogEvent(nil), logger.events...)
		logger.mu.Unlock()
		if !found {
			t.Fatalf("expected backgroundFailed log for core CodeCancelled while live, got %+v", events)
		}
	})

	t.Run("disabled gitIgnore safe mode and remote skip refresh", func(t *testing.T) {
		k := &spyIndexingKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		h.open(t.TempDir())
		p := h.app.project
		h.await("initial indexing installed", func() bool {
			return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing
		})
		k.resetCounts()

		p.indexing.gitIgnore = false
		if h.app.refreshGitIndexing(p) {
			t.Fatal("expected gitIgnore=false to skip RefreshIndexing")
		}
		p.indexing.gitIgnore = true

		p.trust.codeAllowed.Store(false)
		if h.app.refreshGitIndexing(p) {
			t.Fatal("expected safe mode to skip RefreshIndexing")
		}
		p.trust.codeAllowed.Store(true)

		p.remote = &remoteProject{}
		if h.app.refreshGitIndexing(p) {
			t.Fatal("expected remote workspace to skip RefreshIndexing")
		}
		p.remote = nil

		if conf, ref, _ := k.counts(); conf != 0 || ref != 0 {
			t.Fatalf("skipped modes called indexing: configure=%d refresh=%d, want 0/0", conf, ref)
		}
	})

	t.Run("watch resync triggers refreshIndexing", func(t *testing.T) {
		k := &spyIndexingKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		h.open(t.TempDir())
		p := h.app.project
		h.await("initial indexing installed", func() bool {
			return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing
		})

		k.resetCounts()
		searchSlot := &documentWatch{}
		searchSlot.finish(&lostSearchWatch{}, nil)
		replaceSearchWatchForTest(p, searchSlot)
		h.app.drainProjectSearchWatch(p, searchSlot)
		h.await("search watch resync refreshes indexing", func() bool {
			_, ref, _ := k.counts()
			return ref == 1 && !p.indexing.refreshing
		})

		k.resetCounts()
		treeSlot := &documentWatch{}
		treeSlot.finish(&lostSearchWatch{}, nil)
		p.tree.watches = map[string]*documentWatch{"": treeSlot}
		h.app.drainTreeWatch(p, "", treeSlot)
		h.await("tree watch resync refreshes indexing", func() bool {
			_, ref, _ := k.counts()
			return ref == 1 && !p.indexing.refreshing
		})
	})

	t.Run("refresh preserves local directory rules", func(t *testing.T) {
		k := &spyIndexingKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		h.open(t.TempDir())
		p := h.app.project
		h.await("initial indexing installed", func() bool {
			return p.indexing.loaded && p.indexing.status.Revision != 0 && !p.indexing.installing
		})
		// Confirm direct RefreshIndexing leaves already-loaded local directory rules untouched.
		p.indexing.rules = json.RawMessage(`{"marks":{"docs":"sources"}}`)
		k.resetCounts()
		if !h.app.refreshGitIndexing(p) {
			t.Fatal("expected refresh to start")
		}
		h.await("refresh finished", func() bool {
			_, ref, _ := k.counts()
			return ref == 1 && !p.indexing.refreshing
		})
		if string(p.indexing.rules) != `{"marks":{"docs":"sources"}}` {
			t.Fatalf("refresh modified local rules: %s", string(p.indexing.rules))
		}
	})
}
