package workbench

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
)

type historyWindowCall struct {
	limit int
}

type historyWindowTestKernel struct {
	gitKernel
	mu             sync.Mutex
	pageCalls      []historyWindowCall
	closedCursor   []string
	pageFn         func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error)
	refreshPlanFn  func(ctx context.Context, loadedCount, pageSize int, preserveLoaded bool) (int, error)
	extendPlanFn   func(ctx context.Context, previous, page []string, canContinue bool) (int, error)
	mergePageFn    func(ctx context.Context, window, page []string, pageHasMore bool) (core.GitHistoryWindowMergeResult, error)
	reconcileSelFn func(ctx context.Context, window, selected []string, focused, anchor string) (core.GitHistoryWindowSelection, error)
	extendCalls    int
	mergeCalls     int
}

func (k *historyWindowTestKernel) GitHistoryPage(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
	k.mu.Lock()
	fn := k.pageFn
	k.mu.Unlock()
	var (
		page core.GitHistoryPage
		err  error
	)
	if fn != nil {
		page, err = fn(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	} else {
		page, err = k.gitKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	}
	k.mu.Lock()
	k.pageCalls = append(k.pageCalls, historyWindowCall{limit: limit})
	k.mu.Unlock()
	return page, err
}

func (k *historyWindowTestKernel) CloseGitHistoryCursor(ctx context.Context, root, cursor string) (bool, error) {
	k.mu.Lock()
	k.closedCursor = append(k.closedCursor, cursor)
	k.mu.Unlock()
	return k.gitKernel.CloseGitHistoryCursor(ctx, root, cursor)
}

func (k *historyWindowTestKernel) GitHistoryWindowRefreshPlan(ctx context.Context, loadedCount, pageSize int, preserveLoaded bool) (int, error) {
	k.mu.Lock()
	fn := k.refreshPlanFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, loadedCount, pageSize, preserveLoaded)
	}
	return k.gitKernel.GitHistoryWindowRefreshPlan(ctx, loadedCount, pageSize, preserveLoaded)
}

func (k *historyWindowTestKernel) GitHistoryWindowExtendPlan(ctx context.Context, previous, page []string, canContinue bool) (int, error) {
	k.mu.Lock()
	k.extendCalls++
	fn := k.extendPlanFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, previous, page, canContinue)
	}
	return k.gitKernel.GitHistoryWindowExtendPlan(ctx, previous, page, canContinue)
}

func (k *historyWindowTestKernel) GitHistoryWindowMergePage(ctx context.Context, window, page []string, pageHasMore bool) (core.GitHistoryWindowMergeResult, error) {
	k.mu.Lock()
	k.mergeCalls++
	fn := k.mergePageFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, window, page, pageHasMore)
	}
	return k.gitKernel.GitHistoryWindowMergePage(ctx, window, page, pageHasMore)
}

func (k *historyWindowTestKernel) GitHistoryWindowReconcileSelection(ctx context.Context, window, selected []string, focused, anchor string) (core.GitHistoryWindowSelection, error) {
	k.mu.Lock()
	fn := k.reconcileSelFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, window, selected, focused, anchor)
	}
	return k.gitKernel.GitHistoryWindowReconcileSelection(ctx, window, selected, focused, anchor)
}

func (k *historyWindowTestKernel) calls() []historyWindowCall {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.pageCalls)
}

func (k *historyWindowTestKernel) closed() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.closedCursor)
}

type windowCaptureLog struct {
	logwindow.Source
	mu  sync.Mutex
	ops []string
}

func (l *windowCaptureLog) Emit(level core.LogLevel, event, _ string, fields map[string]any) {
	if level != backgroundFailedLevel || event != backgroundFailedEvent {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if op, ok := fields["operation"].(string); ok {
		l.ops = append(l.ops, op)
	}
}

func (l *windowCaptureLog) hasOperation(op string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.ops, op)
}

func makeSyntheticCommits(prefix string, count int) []core.GitCommit {
	out := make([]core.GitCommit, count)
	for i := range count {
		c := core.GitCommit{
			Hash:       fmt.Sprintf("%s%038d", prefix, i),
			ShortHash:  fmt.Sprintf("%s%05d", prefix, i),
			Subject:    fmt.Sprintf("%s commit %d", prefix, i),
			AuthorName: "Test Author",
			Date:       "2026-12-01T00:00:00Z",
		}
		if i+1 < count {
			c.ParentHashes = []string{fmt.Sprintf("%s%038d", prefix, i+1)}
		} else {
			c.ParentHashes = []string{}
		}
		out[i] = c
	}
	return out
}

func TestGitHistoryWindowRefreshPreservesDepthAndSelection(t *testing.T) {
	dir, _ := buildFastImportRepo(t, 125, "main")
	k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	p := h.openLog(t, dir)
	if len(p.log.commits) != logPageSize {
		t.Fatalf("initial loaded = %d, want %d", len(p.log.commits), logPageSize)
	}
	h.app.loadMoreLog(p)
	h.settleUntil("second page loaded", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && len(p.log.commits) > logPageSize
	})
	loadedBefore := len(p.log.commits)
	target := p.log.commits[logPageSize+5].Hash
	h.app.selectCommit(p, target)
	h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })

	h.app.refreshLog(p)
	h.settleUntil("refresh settled", func() bool {
		return !p.log.loading && p.log.projStop == nil && p.log.windowCancel == nil
	})

	if len(p.log.commits) < loadedBefore {
		t.Fatalf("refresh shrunk window from %d to %d", loadedBefore, len(p.log.commits))
	}
	if p.log.selected != target {
		t.Fatalf("refresh lost selected commit: got %q, want %q", p.log.selected, target)
	}
}

func TestGitHistoryWindowRefreshExtendsForNewHeadCommits(t *testing.T) {
	dir, _ := buildFastImportRepo(t, 120, "main")
	k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	p := h.openLog(t, dir)
	if len(p.log.commits) != logPageSize {
		t.Fatalf("initial loaded = %d, want %d", len(p.log.commits), logPageSize)
	}
	oldTail := p.log.commits[len(p.log.commits)-1].Hash
	target := p.log.commits[len(p.log.commits)-2].Hash
	h.app.selectCommit(p, target)
	h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })

	head := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	buildFastImportCommits(t, dir, 3, "main", head, "new")
	gitRun(t, dir, "checkout", "-q", "-f", "main")

	h.app.refreshLog(p)
	h.settleUntil("refresh after new heads settled", func() bool {
		return !p.log.loading && p.log.projStop == nil
	})

	if _, ok := p.log.byHash[oldTail]; !ok {
		t.Fatalf("refresh evicted previous tail commit %s (loaded=%d)", oldTail, len(p.log.commits))
	}
	if p.log.selected != target {
		t.Fatalf("refresh lost selected commit %s, got %q", target, p.log.selected)
	}
	k.mu.Lock()
	extendCalls := k.extendCalls
	k.mu.Unlock()
	if extendCalls == 0 {
		t.Fatal("expected extendPlan to be called on refresh with new HEAD commits")
	}
}

func TestGitHistoryWindowRefreshFallsBackWhenSelectedCommitDisappears(t *testing.T) {
	dir, _ := buildFastImportRepo(t, 10, "main")
	k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	p := h.openLog(t, dir)

	missing := p.log.commits[0].Hash
	h.app.selectCommit(p, missing)
	h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })

	// Rewrite HEAD by resetting back 3 commits so the previously selected commit disappears.
	gitRun(t, dir, "reset", "--hard", "HEAD~3")
	newHead := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))

	h.app.refreshLog(p)
	h.settleUntil("refresh after rewrite settled", func() bool {
		return !p.log.loading && p.log.projStop == nil
	})

	if p.log.selected != newHead {
		t.Fatalf("selected after rewrite = %q, want new HEAD %q", p.log.selected, newHead)
	}
}

func TestGitHistoryWindowLoadMoreDeduplicatesAndEndsEmptyContinuation(t *testing.T) {
	dir, _ := buildFastImportRepo(t, 4, "main")
	commits := makeSyntheticCommits("aa", 4)
	k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	k.pageFn = func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
		switch cursor {
		case "":
			return core.GitHistoryPage{
				Commits:    commits[:2],
				NextCursor: "c1",
				HasMore:    true,
			}, nil
		case "c1":
			return core.GitHistoryPage{
				Commits:    []core.GitCommit{commits[1], commits[2]},
				NextCursor: "c2",
				HasMore:    true,
			}, nil
		case "c2":
			return core.GitHistoryPage{
				Commits:    []core.GitCommit{commits[2]},
				NextCursor: "c3",
				HasMore:    true,
			}, nil
		default:
			return core.GitHistoryPage{}, nil
		}
	}
	h := newHarness(t, k)
	h.app.delays = logDelays{}
	h.app.logPageLimit = 2
	// Keep the Git tool window closed so viewport near-end auto-paging does not race step assertions.
	h.open(dir)
	p := h.app.project
	h.settleUntil("initial synthetic page loaded", func() bool {
		return p.log.started && !p.log.loading && p.log.projStop == nil && len(p.log.commits) == 2
	})
	if !p.log.hasMore || p.log.cursor != "c1" {
		t.Fatalf("initial paging state = hasMore:%v cursor:%q, want true/c1", p.log.hasMore, p.log.cursor)
	}

	h.app.loadMoreLog(p)
	h.settleUntil("deduplicated page merged", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && p.log.cursor == "c2"
	})
	if len(p.log.commits) != 3 {
		t.Fatalf("after overlapping continuation loaded = %d, want 3 (deduplicated)", len(p.log.commits))
	}
	if !p.log.hasMore {
		t.Fatal("expected hasMore=true after non-empty continuation")
	}

	h.app.loadMoreLog(p)
	h.settleUntil("empty continuation ended paging", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && !p.log.hasMore
	})
	if len(p.log.commits) != 3 {
		t.Fatalf("after empty continuation loaded = %d, want 3", len(p.log.commits))
	}
	if p.log.hasMore || p.log.cursor != "" {
		t.Fatalf("empty continuation left hasMore=%v cursor=%q, want false/empty", p.log.hasMore, p.log.cursor)
	}
	if !slices.Contains(k.closed(), "c3") {
		t.Fatalf("cursor c3 returned by empty continuation was not closed: closed=%v", k.closed())
	}
}

func TestGitHistoryWindowOverlappingRefreshPreservesDepthAndSelection(t *testing.T) {
	dir, _ := buildFastImportRepo(t, 125, "main")
	k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	p := h.openLog(t, dir)
	h.app.loadMoreLog(p)
	h.settleUntil("second page loaded", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && len(p.log.commits) > logPageSize
	})
	loadedBefore := len(p.log.commits)
	target := p.log.commits[logPageSize+4].Hash
	h.app.selectCommit(p, target)
	h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })

	entered := make(chan struct{})
	release := make(chan struct{})
	var firstRefreshOnce sync.Once
	k.mu.Lock()
	k.pageFn = func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
		isFirst := false
		firstRefreshOnce.Do(func() {
			isFirst = true
			close(entered)
		})
		if isFirst {
			select {
			case <-release:
			case <-ctx.Done():
				return core.GitHistoryPage{}, ctx.Err()
			}
		}
		return k.gitKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	}
	k.mu.Unlock()

	h.app.refreshLog(p)
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	select {
	case <-entered:
	case <-deadline.C:
		t.Fatal("first overlapping refresh did not enter GitHistoryPage")
	}

	h.app.refreshLog(p)
	close(release)
	h.settleUntil("overlapping refresh settled", func() bool {
		return !p.log.loading && p.log.projStop == nil && p.log.windowCancel == nil
	})

	if len(p.log.commits) < loadedBefore {
		t.Fatalf("overlapping refresh shrunk window from %d to %d", loadedBefore, len(p.log.commits))
	}
	if p.log.selected != target {
		t.Fatalf("overlapping refresh lost selection: got %q, want %q", p.log.selected, target)
	}
}

func TestGitHistoryWindowScopeChangesStartFresh(t *testing.T) {
	dir, mainHashes := buildFastImportRepo(t, 120, "main")
	buildFastImportCommits(t, dir, 5, "side", mainHashes[0], "side")

	t.Run("setLogReference starts fresh", func(t *testing.T) {
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		p := h.openLog(t, dir)
		h.app.loadMoreLog(p)
		h.settleUntil("deep window loaded", func() bool {
			return !p.log.loadingMore && p.log.projStop == nil && len(p.log.commits) > logPageSize
		})
		h.app.selectCommit(p, p.log.commits[logPageSize+1].Hash)
		h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })

		before := len(k.calls())
		h.app.setLogReference(p, "refs/heads/main", "main")
		h.settleUntil("reference switch settled", func() bool {
			return !p.log.loading && p.log.projStop == nil
		})
		calls := k.calls()[before:]
		if len(calls) == 0 || calls[0].limit != logPageSize {
			t.Fatalf("setLogReference calls = %+v, want initial fresh page size %d", calls, logPageSize)
		}
		if p.log.selected != "" {
			t.Fatalf("setLogReference retained selection %q, want empty", p.log.selected)
		}
	})

	t.Run("deleted reference fallback starts fresh", func(t *testing.T) {
		deletedDir, deletedMain := buildFastImportRepo(t, 10, "main")
		buildFastImportCommits(t, deletedDir, 120, "side", deletedMain[0], "side")
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		p := h.openLog(t, deletedDir)
		h.app.setLogReference(p, "refs/heads/side", "side")
		h.settleUntil("side branch loaded", func() bool {
			return !p.log.loading && p.log.reference == "refs/heads/side" && p.log.projStop == nil
		})
		h.app.loadMoreLog(p)
		h.settleUntil("side branch second page loaded", func() bool {
			return !p.log.loadingMore && p.log.projStop == nil && len(p.log.commits) > logPageSize
		})
		h.app.selectCommit(p, p.log.commits[logPageSize+1].Hash)
		h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })

		gitRun(t, deletedDir, "branch", "-D", "side")
		before := len(k.calls())
		h.app.refreshLog(p)
		h.settleUntil("fallback reload settled", func() bool {
			return !p.log.loading && p.log.projStop == nil
		})
		calls := k.calls()[before:]
		if len(calls) == 0 || calls[0].limit != logPageSize {
			t.Fatalf("deleted reference fallback calls = %+v, want fresh page size %d", calls, logPageSize)
		}
		if p.log.reference != "" || p.log.loadedReference != "" || p.log.selected != "" {
			t.Fatalf("fallback state = ref:%q loadedRef:%q selected:%q, want all empty", p.log.reference, p.log.loadedReference, p.log.selected)
		}
	})

	t.Run("setGitLogLimits starts fresh", func(t *testing.T) {
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		p := h.openLog(t, dir)
		h.app.loadMoreLog(p)
		h.settleUntil("deep window loaded", func() bool {
			return !p.log.loadingMore && p.log.projStop == nil && len(p.log.commits) > logPageSize
		})
		h.app.selectCommit(p, p.log.commits[logPageSize+1].Hash)
		h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })

		before := len(k.calls())
		h.app.setGitLogLimits(500, 0)
		h.settleUntil("limit reload settled", func() bool {
			return !p.log.loading && p.log.projStop == nil
		})
		calls := k.calls()[before:]
		if len(calls) == 0 || calls[0].limit != logPageSize {
			t.Fatalf("setGitLogLimits calls = %+v, want fresh page size %d", calls, logPageSize)
		}
		if p.log.selected != "" {
			t.Fatalf("setGitLogLimits retained selection %q, want empty", p.log.selected)
		}
	})

	t.Run("setLogRepo starts fresh", func(t *testing.T) {
		nestedParent, _ := buildFastImportRepo(t, 125, "main")
		initNestedRepo(t, filepath.Join(nestedParent, "nested"))
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		h := newHarness(t, k)
		p := h.openLog(t, nestedParent)
		h.app.loadMoreLog(p)
		h.settleUntil("parent second page loaded", func() bool {
			return !p.log.loadingMore && p.log.projStop == nil && len(p.log.commits) > logPageSize
		})
		nestedID := repositoryID(t, p, "nested")
		h.app.selectCommit(p, p.log.commits[logPageSize+1].Hash)
		h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })

		before := len(k.calls())
		h.app.setLogRepo(p, nestedID, "", "")
		h.settleUntil("repo switch settled", func() bool {
			return !p.log.loading && p.log.projStop == nil
		})
		calls := k.calls()[before:]
		if len(calls) == 0 || calls[0].limit != logPageSize {
			t.Fatalf("setLogRepo calls = %+v, want fresh page size %d", calls, logPageSize)
		}
		if p.log.selected != "" {
			t.Fatalf("setLogRepo retained selection %q, want empty", p.log.selected)
		}
	})
}

func TestGitHistoryWindowPlannerErrorLoggedAndNonBlocking(t *testing.T) {
	t.Run("refreshPlan error logged", func(t *testing.T) {
		dir, _ := buildFastImportRepo(t, 12, "main")
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.refreshPlanFn = func(context.Context, int, int, bool) (int, error) {
			return 0, errors.New("planner boom")
		}
		logger := &windowCaptureLog{}
		h := newHarness(t, k)
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })

		p := h.openLog(t, dir)
		if p.log.loading || p.log.err != nil || len(p.log.commits) == 0 {
			t.Fatalf("planner error broke log load: loading=%v err=%v commits=%d", p.log.loading, p.log.err, len(p.log.commits))
		}
		if !logger.hasOperation("git_history_window_refresh") {
			t.Fatalf("expected git_history_window_refresh WARN failure log, got ops=%v", logger.ops)
		}
	})

	t.Run("extend HistoryChanged logs failure and closes cursor", func(t *testing.T) {
		dir, _ := buildFastImportRepo(t, 10, "main")
		commits := makeSyntheticCommits("ee", 6)
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.extendPlanFn = func(context.Context, []string, []string, bool) (int, error) { return 2, nil }
		k.pageFn = func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
			if cursor == "ext-cur" {
				return core.GitHistoryPage{HistoryChanged: true}, nil
			}
			return core.GitHistoryPage{Commits: commits[:2], HasMore: true, NextCursor: "ext-cur"}, nil
		}
		logger := &windowCaptureLog{}
		h := newHarness(t, k)
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		p := h.openLog(t, dir)
		h.app.refreshLog(p)
		h.settleUntil("refresh after HistoryChanged settled", func() bool {
			return !p.log.loading && p.log.projStop == nil
		})
		if p.log.hasMore || p.log.cursor != "" {
			t.Fatalf("expected cursor cleared on HistoryChanged, got hasMore=%v cursor=%q", p.log.hasMore, p.log.cursor)
		}
		if !slices.Contains(k.closed(), "ext-cur") {
			t.Fatalf("expected ext-cur closed, got %v", k.closed())
		}
		if !logger.hasOperation("git_history_window_extend") {
			t.Fatalf("expected git_history_window_extend WARN log, got ops=%v", logger.ops)
		}
	})

	t.Run("mergePage failure closes advanced cursor and Retry reloads cleanly", func(t *testing.T) {
		dir, _ := buildFastImportRepo(t, 6, "main")
		commits := makeSyntheticCommits("ff", 4)
		var failMerge sync.Once
		shouldFail := true
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		var mu sync.Mutex
		k.pageFn = func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
			if cursor == "" {
				if limit > 2 {
					return core.GitHistoryPage{Commits: commits[:2], HasMore: true, NextCursor: "win-cur", ResumeToken: "tok-win"}, nil
				}
				return core.GitHistoryPage{Commits: commits[:2], HasMore: true, NextCursor: "same-cur", ResumeToken: "tok-100"}, nil
			}
			return core.GitHistoryPage{Commits: commits[2:4], HasMore: true, NextCursor: "same-cur", ResumeToken: "tok-200"}, nil
		}
		k.mergePageFn = func(ctx context.Context, window, page []string, pageHasMore bool) (core.GitHistoryWindowMergeResult, error) {
			mu.Lock()
			fail := shouldFail
			mu.Unlock()
			if fail {
				failMerge.Do(func() {
					mu.Lock()
					shouldFail = false
					mu.Unlock()
				})
				return core.GitHistoryWindowMergeResult{}, context.DeadlineExceeded
			}
			return k.gitKernel.GitHistoryWindowMergePage(ctx, window, page, pageHasMore)
		}
		logger := &windowCaptureLog{}
		h := newHarness(t, k)
		h.app.delays = logDelays{}
		h.app.logPageLimit = 2
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		h.open(dir)
		p := h.app.project
		h.settleUntil("initial page loaded", func() bool {
			return p.log.started && !p.log.loading && p.log.cursor == "same-cur"
		})
		h.app.loadMoreLog(p)
		h.settleUntil("failed merge settled", func() bool {
			return !p.log.loadingMore && p.log.moreFailed
		})
		if p.log.cursor != "" || p.log.resumeToken != "" || !slices.Contains(k.closed(), "same-cur") {
			t.Fatalf("advanced cursor not closed/cleared on merge error: cursor=%q resume=%q closed=%v", p.log.cursor, p.log.resumeToken, k.closed())
		}
		if !logger.hasOperation("git_log_load_more") {
			t.Fatalf("expected git_log_load_more WARN log, got ops=%v", logger.ops)
		}
		// Simulate Retry fallback (gitlog_view.go: l.walks == nil && l.cursor == "" -> loadLog).
		p.log.moreFailed = false
		h.app.loadLog(p)
		h.settleUntil("reload after merge error settled", func() bool {
			return !p.log.loading && p.log.projStop == nil && len(p.log.commits) == 2 && p.log.cursor == "same-cur"
		})
		h.app.loadMoreLog(p)
		h.settleUntil("recovered continuation merged", func() bool {
			return !p.log.loadingMore && p.log.projStop == nil && len(p.log.commits) == 4
		})
	})

	t.Run("mergePage failure closes distinct replaced cursor", func(t *testing.T) {
		dir, _ := buildFastImportRepo(t, 6, "main")
		commits := makeSyntheticCommits("dd", 4)
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.pageFn = func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
			if cursor == "" {
				return core.GitHistoryPage{Commits: commits[:2], HasMore: true, NextCursor: "old-cur"}, nil
			}
			return core.GitHistoryPage{Commits: commits[2:4], HasMore: true, NextCursor: "new-cur"}, nil
		}
		k.mergePageFn = func(context.Context, []string, []string, bool) (core.GitHistoryWindowMergeResult, error) {
			return core.GitHistoryWindowMergeResult{}, context.DeadlineExceeded
		}
		h := newHarness(t, k)
		h.app.delays = logDelays{}
		h.app.logPageLimit = 2
		h.open(dir)
		p := h.app.project
		h.settleUntil("initial page loaded", func() bool {
			return p.log.started && !p.log.loading && p.log.cursor == "old-cur"
		})
		h.app.loadMoreLog(p)
		h.settleUntil("failed merge settled", func() bool {
			return !p.log.loadingMore && p.log.moreFailed
		})
		if p.log.cursor != "" || !slices.Contains(k.closed(), "new-cur") {
			t.Fatalf("replaced cursor not closed/cleared: cursor=%q closed=%v", p.log.cursor, k.closed())
		}
	})

	t.Run("reconcileSelection error logged", func(t *testing.T) {
		dir, _ := buildFastImportRepo(t, 8, "main")
		k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.reconcileSelFn = func(context.Context, []string, []string, string, string) (core.GitHistoryWindowSelection, error) {
			return core.GitHistoryWindowSelection{}, errors.New("reconcile boom")
		}
		logger := &windowCaptureLog{}
		h := newHarness(t, k)
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		p := h.openLog(t, dir)
		h.app.selectCommit(p, p.log.commits[0].Hash)
		h.settleUntil("selection settled", func() bool { return p.log.filesState == logFilesReady })
		h.app.refreshLog(p)
		h.settleUntil("refresh settled", func() bool {
			return !p.log.loading && p.log.projStop == nil
		})
		if !logger.hasOperation("git_history_window_reconcile") {
			t.Fatalf("expected git_history_window_reconcile WARN log, got ops=%v", logger.ops)
		}
	})
}

func TestGitHistoryWindowMultiRepoRefreshReconcilesSelection(t *testing.T) {
	parent, _ := buildFastImportRepo(t, 6, "main")
	initNestedRepo(t, filepath.Join(parent, "nested"))

	k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	p := h.openLog(t, parent)
	nestedID := repositoryID(t, p, "nested")
	h.app.chooseLogRepos(p, []string{p.ownID(), nestedID})
	h.settleUntil("multi-repo log loaded", func() bool {
		return !p.log.loading && p.log.origins != nil && len(p.log.commits) >= 2 && p.log.projStop == nil
	})
	targetKey := p.log.origins[1].key
	h.app.selectCommit(p, targetKey)
	h.settleUntil("multi-repo selection settled", func() bool { return p.log.filesState == logFilesReady })

	h.app.refreshLog(p)
	h.settleUntil("multi-repo refresh settled", func() bool {
		return !p.log.loading && p.log.projStop == nil
	})
	if p.log.selected != targetKey {
		t.Fatalf("multi-repo refresh lost selected key %q, got %q", targetKey, p.log.selected)
	}
}

func TestGitHistoryWindowMergePageBeyondCoreCap(t *testing.T) {
	loaded := makeSyntheticCommits("aa", core.GitHistoryWindowMaxCommits-1)
	incoming := makeSyntheticCommits("bb", 2)
	k := &historyWindowTestKernel{gitKernel: gitKernel{Client: core.NewClient()}}

	// Exactly hitting 5000 delegates to Core and keeps hasMore=true when maxLimit > 5000.
	exact, exactHasMore, err := mergeHistoryPage(t.Context(), k, loaded, incoming[:1], true, 10000)
	if err != nil {
		t.Fatalf("mergeHistoryPage at 5000 failed: %v", err)
	}
	if len(exact) != core.GitHistoryWindowMaxCommits || !exactHasMore {
		t.Fatalf("at 5000 with maxLimit=10000 = len:%d hasMore:%v, want 5000/true", len(exact), exactHasMore)
	}
	k.mu.Lock()
	mergeCalls := k.mergeCalls
	k.mu.Unlock()
	if mergeCalls != 1 {
		t.Fatalf("expected Core mergePage to be called once at 5000, got %d", mergeCalls)
	}

	// Straddling 5000 with maxLimit > 5000 keeps every unique commit without dropping incoming[1].
	merged, hasMore, err := mergeHistoryPage(t.Context(), k, loaded, incoming, true, 10000)
	if err != nil {
		t.Fatalf("mergeHistoryPage straddling 5000 failed: %v", err)
	}
	if len(merged) != core.GitHistoryWindowMaxCommits+1 || !hasMore {
		t.Fatalf("straddling 5000 with maxLimit=10000 = len:%d hasMore:%v, want 5001/true", len(merged), hasMore)
	}

	// Straddling 5000 with maxLimit == 5000 caps cleanly at 5000 and ends paging.
	capped, cappedHasMore, err := mergeHistoryPage(t.Context(), k, loaded, incoming, true, core.GitHistoryWindowMaxCommits)
	if err != nil {
		t.Fatalf("mergeHistoryPage capped at 5000 failed: %v", err)
	}
	if len(capped) != core.GitHistoryWindowMaxCommits || cappedHasMore {
		t.Fatalf("straddling 5000 with maxLimit=5000 = len:%d hasMore:%v, want 5000/false", len(capped), cappedHasMore)
	}

	// Past 5000, local deduplication still appends unique commits and ends empty continuations.
	extra := makeSyntheticCommits("cc", 2)
	merged2, hasMore2, err := mergeHistoryPage(t.Context(), k, merged, []core.GitCommit{merged[0], extra[0]}, true, 10000)
	if err != nil || len(merged2) != core.GitHistoryWindowMaxCommits+2 || !hasMore2 {
		t.Fatalf("past 5000 unique = len:%d hasMore:%v err:%v, want 5002/true/nil", len(merged2), hasMore2, err)
	}
	merged3, hasMore3, err := mergeHistoryPage(t.Context(), k, merged2, []core.GitCommit{extra[0]}, true, 10000)
	if err != nil || len(merged3) != len(merged2) || hasMore3 {
		t.Fatalf("past 5000 empty continuation = len:%d hasMore:%v err:%v, want %d/false/nil", len(merged3), hasMore3, err, len(merged2))
	}
}
