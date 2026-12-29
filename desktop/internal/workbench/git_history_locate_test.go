package workbench

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
)

type locateLogRecord struct {
	level  core.LogLevel
	event  string
	op     string
	fields map[string]any
}

type locateCaptureLog struct {
	logwindow.Source
	mu     sync.Mutex
	events []locateLogRecord
}

func (l *locateCaptureLog) Emit(level core.LogLevel, event, op string, fields map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	copied := make(map[string]any, len(fields))
	for k, v := range fields {
		copied[k] = v
	}
	l.events = append(l.events, locateLogRecord{level: level, event: event, op: op, fields: copied})
}

func (l *locateCaptureLog) find(event, operation, reason string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	count := 0
	for _, ev := range l.events {
		if ev.event != event {
			continue
		}
		if operation != "" && ev.fields["operation"] != operation {
			continue
		}
		if reason != "" && ev.fields["reason"] != reason {
			continue
		}
		count++
	}
	return count
}

type locateWrapperKernel struct {
	gitKernel
	mu          sync.Mutex
	locateFn    func(context.Context, core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error)
	pageFn      func(context.Context, string, string, string, int, int, ...string) (core.GitHistoryPage, error)
	closeCursor func(context.Context, string, string) (bool, error)
	locateCalls []core.GitHistoryLocateRequest
	closed      []string
}

func (k *locateWrapperKernel) GitHistoryLocate(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
	k.mu.Lock()
	k.locateCalls = append(k.locateCalls, req)
	fn := k.locateFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	return k.gitKernel.GitHistoryLocate(ctx, req)
}

func (k *locateWrapperKernel) GitHistoryPage(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
	k.mu.Lock()
	fn := k.pageFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	}
	return k.gitKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
}

func (k *locateWrapperKernel) CloseGitHistoryCursor(ctx context.Context, root, cursor string) (bool, error) {
	k.mu.Lock()
	k.closed = append(k.closed, cursor)
	fn := k.closeCursor
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, root, cursor)
	}
	return k.gitKernel.CloseGitHistoryCursor(ctx, root, cursor)
}

func (k *locateWrapperKernel) calls() []core.GitHistoryLocateRequest {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.locateCalls)
}

func (k *locateWrapperKernel) closedCursors() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.closed)
}

func buildFastImportCommits(t *testing.T, dir string, count int, branch, fromRef, filePrefix string) []string {
	t.Helper()
	var stream bytes.Buffer
	base := 1_700_000_000
	for i := 1; i <= count; i++ {
		body := fmt.Sprintf("line %d\n", i)
		msg := fmt.Sprintf("%s %03d\n", branch, i)
		fmt.Fprintf(&stream, "commit refs/heads/%s\n", branch)
		fmt.Fprintf(&stream, "mark :%d\n", i)
		fmt.Fprintf(&stream, "committer Lithe Test <test@example.invalid> %d +0000\n", base+i*60)
		fmt.Fprintf(&stream, "data %d\n%s", len(msg), msg)
		if i == 1 {
			fmt.Fprintf(&stream, "from %s\n", fromRef)
		} else {
			fmt.Fprintf(&stream, "from :%d\n", i-1)
		}
		fmt.Fprintf(&stream, "M 100644 inline %s.txt\n", filePrefix)
		fmt.Fprintf(&stream, "data %d\n%s\n", len(body), body)
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir = dir
	cmd.Stdin = &stream
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import failed: %v\n%s", err, out)
	}
	raw := gitRun(t, dir, "rev-list", "--reverse", branch)
	var hashes []string
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			hashes = append(hashes, line)
		}
	}
	return hashes
}

func buildFastImportRepo(t *testing.T, count int, branch string) (string, []string) {
	t.Helper()
	dir := newTestRepository(t)
	head := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
	hashes := buildFastImportCommits(t, dir, count, branch, head, "file")
	gitRun(t, dir, "checkout", "-q", "-f", branch)
	if len(hashes) < count {
		t.Fatalf("expected at least %d commits, got %d", count, len(hashes))
	}
	return dir, hashes
}

func TestShowCommitInGitLogLocatesCommitBeyondFirstPage(t *testing.T) {
	dir, hashes := buildFastImportRepo(t, 115, "main")
	target := hashes[4] // older than page 1's 100 commits

	h := newHarness(t, gitKernel{Client: core.NewClient()})
	p := h.openLog(t, dir)
	if len(p.log.commits) != logPageSize {
		t.Fatalf("initial page loaded %d commits, want %d", len(p.log.commits), logPageSize)
	}
	if _, loaded := p.log.byHash[target]; loaded {
		t.Fatalf("target %s unexpectedly loaded in first page", target)
	}

	h.app.showCommitInGitLog(p, target)
	h.settleUntil("located commit beyond first page", func() bool {
		return p.log.selected == target && !p.log.loadingMore && p.log.projStop == nil && p.log.filesState == logFilesReady
	})
	h.redraw()

	if len(p.log.commits) <= logPageSize {
		t.Fatalf("expected commits beyond page 1 (%d), got %d", logPageSize, len(p.log.commits))
	}
	if p.log.visibleRow(target) < 0 {
		t.Fatalf("located commit %s is not visible in graph projection", target)
	}
	seen := make(map[string]bool, len(p.log.commits))
	for _, c := range p.log.commits {
		if seen[c.Hash] {
			t.Fatalf("duplicate commit %s after locate", c.Hash)
		}
		seen[c.Hash] = true
	}
}

func TestShowCommitInGitLogClearsReferenceFilterWhenNotOnBranch(t *testing.T) {
	dir, mainHashes := buildFastImportRepo(t, 6, "main")
	target := mainHashes[len(mainHashes)-1]
	base := mainHashes[0]
	buildFastImportCommits(t, dir, 3, "other", base, "other")

	h := newHarness(t, gitKernel{Client: core.NewClient()})
	p := h.openLog(t, dir)
	h.app.setLogReference(p, "refs/heads/other", "other")
	h.settleUntil("other branch log loaded", func() bool {
		return !p.log.loading && p.log.reference == "refs/heads/other"
	})
	if _, loaded := p.log.byHash[target]; loaded {
		t.Fatalf("main-only target %s unexpectedly loaded on branch other", target)
	}

	h.app.showCommitInGitLog(p, target)
	h.settleUntil("branch fallback locates main commit", func() bool {
		return !p.log.loading && !p.log.loadingMore && p.log.projStop == nil && p.log.selected == target
	})
	if p.log.reference != "" {
		t.Fatalf("reference filter = %q, want empty (All)", p.log.reference)
	}
	if p.log.visibleRow(target) < 0 {
		t.Fatalf("target %s not visible after branch fallback", target)
	}
}

func TestShowCommitInGitLogRecoversFromHistoryChanged(t *testing.T) {
	dir, hashes := buildFastImportRepo(t, 110, "main")
	target := hashes[2]

	t.Run("recovers on single historyChanged", func(t *testing.T) {
		var attempts int
		k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.locateFn = func(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
			attempts++
			if attempts == 1 {
				return core.GitHistoryLocateResponse{HistoryChanged: true, Commits: []core.GitCommit{}}, nil
			}
			return k.gitKernel.GitHistoryLocate(ctx, req)
		}
		h := newHarness(t, k)
		p := h.openLog(t, dir)

		h.app.showCommitInGitLog(p, target)
		h.settleUntil("locate recovers after historyChanged", func() bool {
			return !p.log.loading && !p.log.loadingMore && p.log.projStop == nil && p.log.selected == target
		})
		if attempts != 2 {
			t.Fatalf("locate attempts = %d, want 2", attempts)
		}
	})

	t.Run("stops after max reloads on repeated historyChanged", func(t *testing.T) {
		logger := &locateCaptureLog{}
		k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.locateFn = func(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
			return core.GitHistoryLocateResponse{HistoryChanged: true, Commits: []core.GitCommit{}}, nil
		}
		h := newHarness(t, k)
		h.app.logSink = logger
		p := h.openLog(t, dir)

		h.app.showCommitInGitLog(p, target)
		h.settleUntil("repeated historyChanged stops", func() bool {
			return !p.log.loading && !p.log.loadingMore && logger.find(operationRejectedEvent, "git_history_locate", "commit_not_found") == 1
		})
		if got := len(k.calls()); got != logLocateMaxReloads+1 {
			t.Fatalf("locate calls = %d, want %d", got, logLocateMaxReloads+1)
		}
	})
}

func TestShowCommitInGitLogBudgetExhaustedPreservesCursorAndLogs(t *testing.T) {
	dir, hashes := buildFastImportRepo(t, 120, "main")
	target := hashes[2]

	logger := &locateCaptureLog{}
	k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	var once bool
	k.locateFn = func(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
		if !once {
			once = true
			page, err := k.gitKernel.GitHistoryPage(ctx, req.Root, req.Reference, req.Cursor, 5, 0, req.ResumeToken)
			if err != nil {
				return core.GitHistoryLocateResponse{}, err
			}
			return core.GitHistoryLocateResponse{
				Found:       false,
				Commits:     page.Commits,
				NextCursor:  page.NextCursor,
				ResumeToken: page.ResumeToken,
				HasMore:     page.HasMore,
				PagesLoaded: 1,
			}, nil
		}
		return k.gitKernel.GitHistoryLocate(ctx, req)
	}

	h := newHarness(t, k)
	h.app.logSink = logger
	h.app.locateMaxPages = 1
	p := h.openLog(t, dir)
	prevToken := p.log.resumeToken

	h.app.showCommitInGitLog(p, target)
	h.settleUntil("budget exhausted notification", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && logger.find(operationRejectedEvent, "git_history_locate", "budget_exhausted") == 1
	})
	if len(p.log.commits) != logPageSize+5 {
		t.Fatalf("loaded commits = %d, want %d (no gap)", len(p.log.commits), logPageSize+5)
	}
	if p.log.cursor == "" || !p.log.hasMore {
		t.Fatalf("cursor/hasMore not preserved: cursor=%q hasMore=%v", p.log.cursor, p.log.hasMore)
	}
	if p.log.resumeToken == "" || p.log.resumeToken == prevToken {
		t.Fatalf("resumeToken not updated: token=%q prev=%q", p.log.resumeToken, prevToken)
	}
	if p.log.selected == target {
		t.Fatalf("must not select unreached target %s", target)
	}
	wantNotice := i18n.SharedFormat(h.app.language(), "desktop.git.log.commitNotLoadedWithinBudget", map[string]string{"hash": shortHash(target)})
	if h.app.notice != wantNotice {
		t.Fatalf("notice = %q, want %q", h.app.notice, wantNotice)
	}

	h.app.locateMaxPages = 5
	h.app.showCommitInGitLog(p, target)
	h.settleUntil("follow-up locate finds target", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && p.log.selected == target
	})
	if p.log.visibleRow(target) < 0 {
		t.Fatalf("target %s not visible on follow-up locate", target)
	}
}

func TestShowCommitInGitLogNotFoundLogsAndNotifies(t *testing.T) {
	dir, _ := buildFastImportRepo(t, 5, "main")
	missing := strings.Repeat("a", 40)

	logger := &locateCaptureLog{}
	h := newHarness(t, gitKernel{Client: core.NewClient()})
	h.app.logSink = logger
	p := h.openLog(t, dir)
	origSelected := p.log.graph.Rows[0].CommitHash
	h.app.selectCommit(p, origSelected)
	h.settle()

	h.app.showCommitInGitLog(p, missing)
	h.settleUntil("not found notification", func() bool {
		return logger.find(operationRejectedEvent, "git_history_locate", "commit_not_found") == 1
	})
	if p.log.selected != origSelected {
		t.Fatalf("selected = %q, want preserved %q", p.log.selected, origSelected)
	}
	wantNotice := i18n.SharedFormat(h.app.language(), "desktop.git.log.commitNotFound", map[string]string{"hash": shortHash(missing)})
	if h.app.notice != wantNotice {
		t.Fatalf("notice = %q, want %q", h.app.notice, wantNotice)
	}
}

func TestShowCommitInGitLogErrorLogsAndCancelsCleanly(t *testing.T) {
	dir, hashes := buildFastImportRepo(t, 110, "main")
	target := hashes[2]

	t.Run("process failure logs and sets moreFailed", func(t *testing.T) {
		logger := &locateCaptureLog{}
		k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.locateFn = func(context.Context, core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
			return core.GitHistoryLocateResponse{}, &core.Error{Command: "git.historyLocate", Code: core.CodeProcessFailed, Message: "git failed"}
		}
		h := newHarness(t, k)
		h.app.logSink = logger
		p := h.openLog(t, dir)

		h.app.showCommitInGitLog(p, target)
		h.settleUntil("locate failure recorded", func() bool {
			return !p.log.loadingMore && logger.find(operationFailedEvent, "git_history_locate", "") == 1
		})
		if !p.log.moreFailed {
			t.Fatal("expected moreFailed=true on locate failure")
		}
	})

	t.Run("context canceled does not log error or notify", func(t *testing.T) {
		logger := &locateCaptureLog{}
		k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.locateFn = func(context.Context, core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
			return core.GitHistoryLocateResponse{}, context.Canceled
		}
		h := newHarness(t, k)
		h.app.logSink = logger
		p := h.openLog(t, dir)
		h.app.notice = ""

		h.app.showCommitInGitLog(p, target)
		h.settleUntil("canceled locate settles", func() bool {
			return len(k.calls()) == 1 && !p.log.loadingMore
		})
		if got := logger.find(operationFailedEvent, "git_history_locate", ""); got != 0 {
			t.Fatalf("canceled locate logged %d operationFailed events", got)
		}
		if h.app.notice != "" {
			t.Fatalf("canceled locate set notice %q", h.app.notice)
		}
	})

	t.Run("deadline exceeded logs error and notifies", func(t *testing.T) {
		logger := &locateCaptureLog{}
		k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.locateFn = func(context.Context, core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
			return core.GitHistoryLocateResponse{}, context.DeadlineExceeded
		}
		h := newHarness(t, k)
		h.app.logSink = logger
		p := h.openLog(t, dir)
		h.app.notice = ""

		h.app.showCommitInGitLog(p, target)
		h.settleUntil("deadline exceeded logged", func() bool {
			return !p.log.loadingMore && logger.find(operationFailedEvent, "git_history_locate", "") == 1
		})
		if !p.log.moreFailed {
			t.Fatal("expected moreFailed=true on deadline exceeded")
		}
		if h.app.notice == "" {
			t.Fatal("expected error notice on deadline exceeded")
		}
	})

	t.Run("superseded non-cancel error logs backgroundFailed", func(t *testing.T) {
		logger := &locateCaptureLog{}
		started := make(chan struct{})
		release := make(chan struct{})
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }
		defer unblock()
		var first sync.Once
		k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.locateFn = func(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
			isFirst := false
			first.Do(func() { isFirst = true })
			if isFirst {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return core.GitHistoryLocateResponse{}, ctx.Err()
				}
				return core.GitHistoryLocateResponse{}, &core.Error{Command: "git.historyLocate", Code: core.CodeProcessFailed, Message: "boom"}
			}
			return k.gitKernel.GitHistoryLocate(ctx, req)
		}
		h := newHarness(t, k)
		h.app.logSink = logger
		p := h.openLog(t, dir)

		h.app.showCommitInGitLog(p, hashes[1])
		wait, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		select {
		case <-started:
		case <-wait.Done():
			t.Fatal("first locate never started")
		}
		h.app.showCommitInGitLog(p, target)
		unblock()
		h.settleUntil("superseded failure logged and next target selected", func() bool {
			return !p.log.loadingMore && p.log.projStop == nil && logger.find(backgroundFailedEvent, "git_history_locate", "") == 1 && p.log.selected == target
		})
	})

	t.Run("stale locate closes returned cursor", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }
		defer unblock()
		stop, stopCancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer stopCancel()
		k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
		k.locateFn = func(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
			close(started)
			// Simulate Core finishing with a cursor just after loadLog cancelled ctx.
			select {
			case <-release:
			case <-stop.Done():
				return core.GitHistoryLocateResponse{}, stop.Err()
			}
			return core.GitHistoryLocateResponse{
				Found:      false,
				HasMore:    true,
				NextCursor: "stale-locate-cursor",
				Commits:    []core.GitCommit{},
			}, nil
		}
		h := newHarness(t, k)
		p := h.openLog(t, dir)

		h.app.showCommitInGitLog(p, target)
		select {
		case <-started:
		case <-stop.Done():
			t.Fatal("locate request never started")
		}
		h.app.loadLog(p)
		unblock()
		h.settleUntil("stale cursor closed", func() bool {
			return slices.Contains(k.closedCursors(), "stale-locate-cursor") && !p.log.loading
		})
	})
}

func TestShowCommitInGitLogQueuesBehindInFlightLoadMore(t *testing.T) {
	dir, hashes := buildFastImportRepo(t, 115, "main")
	target := hashes[2]

	pageStarted := make(chan struct{})
	releasePage := make(chan struct{})
	var releaseOnce sync.Once
	unblockPage := func() { releaseOnce.Do(func() { close(releasePage) }) }
	defer unblockPage()
	var pageOnce sync.Once
	k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	k.pageFn = func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
		if cursor != "" {
			pageOnce.Do(func() { close(pageStarted) })
			select {
			case <-releasePage:
			case <-ctx.Done():
				return core.GitHistoryPage{}, ctx.Err()
			}
		}
		return k.gitKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	}

	h := newHarness(t, k)
	p := h.openLog(t, dir)

	h.app.loadMoreLog(p)
	wait, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case <-pageStarted:
	case <-wait.Done():
		t.Fatal("loadMoreLog never reached pager")
	}

	h.app.showCommitInGitLog(p, target)
	if len(k.calls()) != 0 {
		t.Fatalf("locate started while loadMoreLog was in flight: %v", k.calls())
	}
	unblockPage()
	h.settleUntil("queued locate completes after loadMoreLog", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && p.log.selected == target
	})
}

func TestShowCommitInGitLogDeduplicatesLocatedCommits(t *testing.T) {
	dir, hashes := buildFastImportRepo(t, 110, "main")
	target := hashes[2]

	k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	k.locateFn = func(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
		resp, err := k.gitKernel.GitHistoryLocate(ctx, req)
		if err != nil {
			return resp, err
		}
		if len(resp.Commits) > 0 {
			// Inject duplicate copy of target plus an already-loaded commit.
			dup := resp.Commits[0]
			resp.Commits = append([]core.GitCommit{dup, dup}, resp.Commits...)
		}
		return resp, nil
	}

	h := newHarness(t, k)
	p := h.openLog(t, dir)
	alreadyLoaded := p.log.commits[0]
	k.mu.Lock()
	prevFn := k.locateFn
	k.locateFn = func(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
		resp, err := prevFn(ctx, req)
		if err == nil {
			resp.Commits = append([]core.GitCommit{alreadyLoaded}, resp.Commits...)
		}
		return resp, err
	}
	k.mu.Unlock()

	h.app.showCommitInGitLog(p, target)
	h.settleUntil("deduplicated locate completes", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && p.log.selected == target
	})
	seen := make(map[string]bool, len(p.log.commits))
	for _, c := range p.log.commits {
		if seen[c.Hash] {
			t.Fatalf("duplicate commit hash %s in p.log.commits", c.Hash)
		}
		seen[c.Hash] = true
	}
	if len(p.log.byHash) != len(p.log.commits) {
		t.Fatalf("byHash len %d != commits len %d", len(p.log.byHash), len(p.log.commits))
	}
}

func TestJumpToBlameCommitSwitchesFromNestedRepoToOwnRepo(t *testing.T) {
	parent, hashes := buildFastImportRepo(t, 5, "main")
	target := hashes[len(hashes)-1]
	nestedDir := filepath.Join(parent, "nested")
	initNestedRepo(t, nestedDir)

	h := newHarness(t, gitKernel{Client: core.NewClient()})
	p := h.openLog(t, parent)
	nestedID := repositoryID(t, p, "nested")
	h.app.setLogRepo(p, nestedID, "", "")
	h.settleUntil("nested repo selected in log", func() bool {
		return !p.log.loading && p.logRepoID() == nestedID
	})

	filePath := filepath.Join(parent, "file.txt")
	d := &document{path: filePath}
	h.app.jumpToBlameCommit(p, d, blameAnnotateBlock{hash: target}, 0, surfaceButton)
	h.settleUntil("blame jump switches back to own repo", func() bool {
		return !p.log.loading && p.logRepo() == nil && p.log.selected == target
	})
	if p.log.visibleRow(target) < 0 {
		t.Fatalf("target %s not visible after switching from nested repo", target)
	}
}

func initNestedRepo(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "init", "-q", "-b", "main", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init nested failed: %v\n%s", err, out)
	}
	gitRun(t, dir, "config", "user.name", "Lithe Test")
	gitRun(t, dir, "config", "user.email", "test@example.invalid")
	gitRun(t, dir, "commit", "--allow-empty", "-qm", "nested initial")
}

func TestShowCommitInGitLogInMultiRepoWalk(t *testing.T) {
	parent, ownHashes := buildFastImportRepo(t, 112, "main")
	target := ownHashes[4] // beyond the first 100 commits of the own repo walk
	nestedDir := filepath.Join(parent, "nested")
	initNestedRepo(t, nestedDir)

	h := newHarness(t, gitKernel{Client: core.NewClient()})
	p := h.openLog(t, parent)
	nestedID := repositoryID(t, p, "nested")
	ownID := p.ownID()
	h.app.chooseLogRepos(p, []string{ownID, nestedID})
	h.settleUntil("multi-repo log loaded", func() bool {
		return !p.log.loading && p.walksSeveral() && p.log.projStop == nil
	})
	if _, loaded := p.log.loadedCommitKey(target); loaded {
		t.Fatalf("target %s unexpectedly loaded in initial multi-repo page", target)
	}

	h.app.showCommitInGitLog(p, target)
	h.settleUntil("multi-repo locate selects and reveals target", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && p.log.selected == target
	})
	if p.log.visibleRow(target) < 0 {
		t.Fatalf("located multi-repo commit %s not visible", target)
	}
}

func TestShowCommitInGitLogMultiRepoPrefersOwnWalkOnSharedHash(t *testing.T) {
	sharedHash := strings.Repeat("b", 40)
	nestedKey := sharedHash + "@nested"
	ownKey := sharedHash + "@own"
	walks := []logWalk{
		{id: "own", own: true},
		{id: "nested", own: false},
	}
	// Only nested has sharedHash loaded so far; lookup must miss so own walk is searched.
	nestedOnly := gitLogState{
		walks:   walks,
		commits: []core.GitCommit{{Hash: sharedHash}},
		origins: []logOrigin{{walk: 1, key: sharedHash}},
		byHash:  map[string]int{sharedHash: 0},
	}
	if key, ok := nestedOnly.loadedCommitKey(sharedHash); ok {
		t.Fatalf("loadedCommitKey matched nested walk key %q, want miss", key)
	}
	// Both walks have sharedHash; lookup must pick ownKey regardless of ordering.
	both := gitLogState{
		walks:   walks,
		commits: []core.GitCommit{{Hash: sharedHash}, {Hash: sharedHash}},
		origins: []logOrigin{{walk: 1, key: nestedKey}, {walk: 0, key: ownKey}},
		byHash:  map[string]int{nestedKey: 0, ownKey: 1},
	}
	if key, ok := both.loadedCommitKey(sharedHash); !ok || key != ownKey {
		t.Fatalf("loadedCommitKey = (%q, %v), want (%q, true)", key, ok, ownKey)
	}
}

func TestShowCommitInGitLogMultiRepoQueuedHitInStagedMerge(t *testing.T) {
	parent, ownHashes := buildFastImportRepo(t, 112, "main")
	target := ownHashes[4]
	nestedDir := filepath.Join(parent, "nested")
	initNestedRepo(t, nestedDir)

	pageStarted := make(chan struct{})
	releasePage := make(chan struct{})
	var releaseOnce sync.Once
	unblockPage := func() { releaseOnce.Do(func() { close(releasePage) }) }
	defer unblockPage()
	var gateOnce sync.Once

	k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	k.pageFn = func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
		if cursor != "" && root == parent {
			gateOnce.Do(func() { close(pageStarted) })
			select {
			case <-releasePage:
			case <-ctx.Done():
				return core.GitHistoryPage{}, ctx.Err()
			}
		}
		return k.gitKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	}

	h := newHarness(t, k)
	p := h.openLog(t, parent)
	nestedID := repositoryID(t, p, "nested")
	ownID := p.ownID()
	h.app.chooseLogRepos(p, []string{ownID, nestedID})
	h.settleUntil("multi-repo log loaded", func() bool {
		return !p.log.loading && p.walksSeveral() && p.log.projStop == nil
	})

	h.app.loadMoreLog(p)
	wait, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	select {
	case <-pageStarted:
	case <-wait.Done():
		t.Fatal("multi-repo loadMoreLog never reached pager")
	}
	h.app.showCommitInGitLog(p, target)
	unblockPage()
	h.settleUntil("queued multi-repo target found from stagedMerge", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && p.log.selected == target
	})
	if len(k.calls()) != 0 {
		t.Fatalf("expected stagedMerge hit without extra git.historyLocate call, got %d calls", len(k.calls()))
	}
	if p.log.visibleRow(target) < 0 {
		t.Fatalf("target %s not visible after stagedMerge publish", target)
	}
}

func TestShowCommitInGitLogMultiRepoLimitReachedClosesCursor(t *testing.T) {
	parent, ownHashes := buildFastImportRepo(t, 112, "main")
	target := ownHashes[4]
	nestedDir := filepath.Join(parent, "nested")
	initNestedRepo(t, nestedDir)

	logger := &locateCaptureLog{}
	k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	k.locateFn = func(ctx context.Context, req core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error) {
		commits := make([]core.GitCommit, 200)
		for i := range commits {
			commits[i] = core.GitCommit{Hash: fmt.Sprintf("%040x", i+1), ParentHashes: []string{}}
		}
		return core.GitHistoryLocateResponse{
			Found:      false,
			HasMore:    true,
			NextCursor: "limit-reached-cursor",
			Commits:    commits,
		}, nil
	}
	h := newHarness(t, k)
	h.app.logSink = logger
	h.app.settings.GitLogMergedLimit = 150
	p := h.openLog(t, parent)
	nestedID := repositoryID(t, p, "nested")
	ownID := p.ownID()
	h.app.chooseLogRepos(p, []string{ownID, nestedID})
	h.settleUntil("multi-repo log loaded", func() bool {
		return !p.log.loading && p.walksSeveral() && p.log.projStop == nil
	})
	h.app.showCommitInGitLog(p, target)
	h.settleUntil("multi-repo limit reached closes cursor", func() bool {
		return !p.log.loadingMore && p.log.projStop == nil && logger.find(operationRejectedEvent, "git_history_locate", "limit_reached") == 1
	})
	if !slices.Contains(k.closedCursors(), "limit-reached-cursor") {
		t.Fatalf("expected limit-reached-cursor closed, got %v", k.closedCursors())
	}
	if !p.log.limitReached {
		t.Fatal("expected limitReached=true when merged limit is exhausted")
	}
}

func TestLoadMoreLogLogsNonCancelFailures(t *testing.T) {
	dir, _ := buildFastImportRepo(t, 110, "main")
	for _, tc := range []struct {
		name     string
		err      error
		wantLogs int
	}{
		{name: "process failure", err: &core.Error{Command: "git.historyPage", Code: core.CodeProcessFailed, Message: "boom"}, wantLogs: 1},
		{name: "deadline exceeded", err: context.DeadlineExceeded, wantLogs: 1},
		{name: "context canceled", err: context.Canceled, wantLogs: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logger := &locateCaptureLog{}
			k := &locateWrapperKernel{gitKernel: gitKernel{Client: core.NewClient()}}
			k.pageFn = func(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
				if cursor != "" {
					return core.GitHistoryPage{}, tc.err
				}
				return k.gitKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
			}
			h := newHarness(t, k)
			h.app.logSink = logger
			p := h.openLog(t, dir)

			h.app.loadMoreLog(p)
			h.settleUntil("loadMoreLog failure settles", func() bool {
				return !p.log.loadingMore && p.log.moreFailed
			})
			if got := logger.find(backgroundFailedEvent, "git_log_load_more", ""); got != tc.wantLogs {
				t.Fatalf("git_log_load_more backgroundFailed events = %d, want %d", got, tc.wantLogs)
			}
		})
	}
}
