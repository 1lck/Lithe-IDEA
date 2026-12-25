package workbench

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

type pagingProjectionGate struct {
	gitKernel
	release context.Context
}

func (k *pagingProjectionGate) GitHistoryPage(_ context.Context, _, _, cursor string, _, _ int, _ ...string) (core.GitHistoryPage, error) {
	if cursor == "second" {
		return core.GitHistoryPage{Commits: []core.GitCommit{{Hash: "second"}}, HasMore: true, NextCursor: "third"}, nil
	}
	return core.GitHistoryPage{Commits: []core.GitCommit{{Hash: "third"}}}, nil
}

func (k *pagingProjectionGate) GitGraph(ctx context.Context, req core.GraphRequest) (core.Graph, error) {
	if len(req.Commits) == 2 {
		select {
		case <-k.release.Done():
		case <-ctx.Done():
			return core.Graph{}, ctx.Err()
		}
	}
	rows := make([]core.GraphRow, len(req.Commits))
	for i, commit := range req.Commits {
		rows[i].CommitHash = commit.Hash
	}
	return core.Graph{Rows: rows}, nil
}

func TestLogPagingWaitsForTheCurrentProjection(t *testing.T) {
	release, unblock := context.WithCancel(context.Background())
	defer unblock()
	k := &pagingProjectionGate{gitKernel: gitKernel{core.NewClient()}, release: release}
	projectCtx, cancelProject := context.WithCancel(context.Background())
	p := &project{ctx: projectCtx}
	a := &App{kernel: k, project: p}
	a.chat = a.newAgentChat()
	wait := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.tasks.running.WaitContext(ctx); err != nil {
			t.Fatalf("waiting for the Git Log worker: %v", err)
		}
	}
	t.Cleanup(func() {
		cancelProject()
		wait()
	})
	l := &p.log
	l.started, l.hasMore, l.cursor = true, true, "second"
	l.commits = []core.GitCommit{{Hash: "first"}}
	l.byHash = indexCommits(l.commits)
	l.setGraph(core.Graph{Rows: []core.GraphRow{{CommitHash: "first"}}})

	a.loadMoreLog(p)
	wait()
	a.drain()
	if len(l.commits) != 2 || len(l.graph.Rows) != 1 {
		t.Fatal("the second page should be waiting for its projection")
	}
	a.loadMoreLog(p)
	if l.loadingMore {
		t.Fatal("started reading the third page before publishing the second")
	}
	unblock()
	wait()
	a.drain()
	if len(l.graph.Rows) != 2 {
		t.Fatal("the second page did not become visible")
	}
	a.loadMoreLog(p)
	wait()
	a.drain()
	wait()
	a.drain()
	if l.hasMore || l.visibleRow("third") != 2 {
		t.Fatalf("third page has more history or did not publish its row: %+v", l.graph.Rows)
	}
}

type logFooterPagingKernel struct {
	gitKernel
	reads chan core.Origin
}

func (k logFooterPagingKernel) GitHistoryPage(ctx context.Context, _, _, _ string, _, _ int, _ ...string) (core.GitHistoryPage, error) {
	select {
	case k.reads <- core.OriginOf(ctx):
		return core.GitHistoryPage{}, nil
	case <-ctx.Done():
		return core.GitHistoryPage{}, ctx.Err()
	}
}

func TestLogViewportScrollsBeforePaging(t *testing.T) {
	kernel := logFooterPagingKernel{reads: make(chan core.Origin, 2)}
	p := &project{ctx: t.Context(), git: gitState{loaded: true, status: core.GitStatus{RepositoryRoot: "repo"}}}
	l := &p.log
	l.started, l.hasMore, l.cursor = true, true, "next"
	// Include another row that would reuse the first row's painter if the whole list were laid out.
	const firstPage = logRowSlots + 1
	rows := make([]core.GraphRow, firstPage+logPageSize)
	for i := range rows {
		key := fmt.Sprintf("commit-%03d", i)
		l.commits = append(l.commits, core.GitCommit{Hash: key, Subject: key})
		rows[i].CommitHash = key
	}
	l.byHash = indexCommits(l.commits)
	l.setGraph(core.Graph{Rows: rows[:firstPage]})
	theme, colors := lightLook()
	a := &App{kernel: kernel, project: p, text: i18n.For(i18n.English), theme: theme, colors: colors}
	t.Cleanup(func() { waitForLogCursorLifecycle(t, a) })
	page := ui.NewPage(ui.PageConfig{Theme: &a.theme, View: func() {
		ui.Column().Fill().Children(func() { a.drawLogList(p) })
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 640, Height: 200}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	h := &harness{t: t, app: a, driver: driver}
	checkTop := func(want int) {
		t.Helper()
		painted := a.logView.graphHover.rows
		at := slices.IndexFunc(painted, func(row logGraphRowBounds) bool { return row.rect.Y == 0 })
		if at < 0 {
			t.Fatalf("no commit painted at the top of the viewport (%d painted)", len(painted))
		}
		if got := painted[at].index; got != want {
			t.Errorf("painted row %d at the top, want %d", got, want)
		}
		waitForLogCursorLifecycle(t, a)
		if got := len(kernel.reads); got != 0 {
			t.Errorf("requested %d continuation pages with row %d at the top", got, want)
		}
	}
	// Repaint without input so the list sees its measured content height and scroll state.
	repaint := func() {
		t.Helper()
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	repaint()
	repaint()
	checkTop(0)
	scroll := func(delta float32) {
		t.Helper()
		if err := driver.Scroll(gfx.ScrollEvent{X: 100, Y: 100, DeltaY: delta}); err != nil {
			t.Fatal(err)
		}
		h.frames()
		repaint()
	}
	scroll(2 * logRowHeight)
	checkTop(2)
	// Publish a page while the viewport is at the old end. The new end is now far away.
	l.loadingMore = true
	scroll(float32(firstPage) * logRowHeight)
	l.setGraph(core.Graph{Rows: rows})
	l.loadingMore = false
	repaint()
	waitForLogCursorLifecycle(t, a)
	if got := len(kernel.reads); got != 0 {
		t.Fatalf("requested %d extra pages immediately after appending a page", got)
	}
	scroll(float32(len(rows)) * logRowHeight)
	waitForLogCursorLifecycle(t, a)
	if got := len(kernel.reads); got != 1 {
		t.Fatalf("requested %d continuation pages at the bottom, want one", got)
	}
}

func TestLogFooterClickWinsOverAutomaticPaging(t *testing.T) {
	for _, test := range []struct {
		name  string
		click bool
	}{
		{name: "automatic repaint"},
		{name: "footer click", click: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			testLogFooterPaging(t, test.click)
		})
	}
}

func testLogFooterPaging(t *testing.T, click bool) {
	t.Helper()
	kernel := logFooterPagingKernel{reads: make(chan core.Origin, 2)}
	logger := &opRecordingLog{}
	p := &project{ctx: t.Context(), git: gitState{loaded: true, status: core.GitStatus{RepositoryRoot: "repo"}}}
	p.log.started, p.log.hasMore = true, true
	p.log.commits = []core.GitCommit{{Hash: "first", Subject: "First commit"}}
	p.log.byHash = indexCommits(p.log.commits)
	p.log.setGraph(core.Graph{Rows: []core.GraphRow{{CommitHash: "first"}}})
	a := &App{kernel: kernel, project: p, logSink: logger, text: i18n.For(i18n.English), theme: ui.LightTheme()}
	waitForRead := func() {
		t.Helper()
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.tasks.running.WaitContext(deadline); err != nil {
			t.Fatalf("waiting for the continuation request: %v", err)
		}
	}
	t.Cleanup(waitForRead)
	page := ui.NewPage(ui.PageConfig{Theme: &a.theme, View: func() {
		ui.Column().Fill().Children(func() { a.drawLogList(p) })
	}})
	var footerID gfx.ID
	var repaintOperation operation
	driver, err := app.NewDriver(a.operating(app.Config{Width: 500, Height: 200, Paint: func(canvas *gfx.Canvas, size gfx.Size) {
		// Both rows fit. Arm the read in the footer's event pass so earlier
		// paints can expose the button without already starting the same page.
		if target, clicked := canvas.ClickTarget(); clicked && target == footerID {
			p.log.cursor = "next"
		}
		if repaintOperation.id != "" {
			a.within(repaintOperation, func(a *App) {
				page.Paint(canvas, size)
				if a.op != repaintOperation {
					t.Fatalf("repaint left operation %+v, want %+v", a.op, repaintOperation)
				}
			})
			return
		}
		page.Paint(canvas, size)
	}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	h := &harness{t: t, app: a, driver: driver}
	if len(a.logView.graphHover.rows) != 1 {
		t.Fatal("the viewport did not paint the commit row")
	}
	footer := h.pageHit(a.text.Git.LoadMore)
	if click {
		footerID = footer.ID
		point := center(footer.Bounds)
		if err := driver.Click(point.X, point.Y); err != nil {
			t.Fatal(err)
		}
	} else {
		p.log.cursor = "next"
		repaintOperation = operation{id: "unrelated-operation", trigger: "test.unrelated"}
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	waitForRead()
	if got := len(kernel.reads); got != 1 {
		t.Fatalf("read %d continuation pages, want one", got)
	}
	origin := <-kernel.reads
	ops := logger.ops("app.action.performed")
	if !click {
		if origin != (core.Origin{}) || len(ops) != 0 {
			t.Fatalf("automatic continuation origin = %+v, button operations = %q", origin, ops)
		}
		return
	}
	if len(ops) != 1 || ops[0] == "" ||
		origin != (core.Origin{Operation: ops[0], Trigger: "git.log.loadMore"}) {
		t.Fatalf("continuation origin = %+v, button operations = %q", origin, ops)
	}
}

type filteredLogPagingKernel struct {
	gitKernel
	legacy        bool
	continuations atomic.Int32
	expireNext    atomic.Bool
	failGraph     atomic.Bool
}

func (k *filteredLogPagingKernel) GitHistoryPage(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
	if k.legacy {
		resumeToken = nil
	}
	if cursor != "" {
		k.continuations.Add(1)
		if k.expireNext.Swap(false) {
			if _, err := k.CloseGitHistoryCursor(ctx, root, cursor); err != nil {
				return core.GitHistoryPage{}, err
			}
		}
	} else if limit == logPageSize {
		// Keep the first page short while letting the wider layout window see both commits.
		limit = 1
	}
	return k.gitKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
}

func (k *filteredLogPagingKernel) GitGraph(ctx context.Context, request core.GraphRequest) (core.Graph, error) {
	if k.failGraph.Swap(false) {
		return core.Graph{}, errors.New("test graph projection failure")
	}
	return k.gitKernel.GitGraph(ctx, request)
}

func newFilteredLogPagingFixture(t *testing.T) (string, *filteredLogPagingKernel) {
	t.Helper()
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "newer commit")
	return dir, &filteredLogPagingKernel{gitKernel: gitKernel{core.NewClient()}}
}

func openLogWithUnmatchedPage(t *testing.T, h *harness, dir string) {
	t.Helper()
	h.app.delays = logDelays{}
	h.open(dir)
	h.app.logView.search.SetText("initial")
	h.app.layout.gitTab = gitTabLog
	h.settle()
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.settleChain()
	if !h.showsWrapped(h.app.text.Git.NoMatches) {
		t.Fatal("the first page did not show the empty filter result")
	}
}

func TestLogLoadsTheNextPageWhenTheFilterHasNoMatches(t *testing.T) {
	dir, k := newFilteredLogPagingFixture(t)
	h := newHarness(t, k)
	openLogWithUnmatchedPage(t, h, dir)
	if got := k.continuations.Load(); got != 0 {
		t.Fatalf("the empty result requested %d continuation pages without a click", got)
	}

	g := h.app.text.Git
	h.clickNamed(g.LoadMore)
	h.settleChain()
	if got := k.continuations.Load(); got != 1 {
		t.Fatalf("one click requested %d continuation pages, want 1", got)
	}
	if _, ok := h.findPageHit("initial"); !ok || h.showsWrapped(g.NoMatches) {
		t.Fatal("the matching commit on the next page is not visible")
	}
}

func TestLogResumesAnExpiredHistoryCursor(t *testing.T) {
	dir, k := newFilteredLogPagingFixture(t)
	h := newHarness(t, k)
	openLogWithUnmatchedPage(t, h, dir)
	wantRequests := int32(1)
	if h.app.project.log.resumeToken == "" {
		// The old Core needs a standalone replay of the consumed first page.
		wantRequests = 2
	}
	k.expireNext.Store(true)

	h.clickNamed(h.app.text.Git.LoadMore)
	h.settleChain()
	if _, ok := h.findPageHit("initial"); !ok || h.app.logView.search.Text() != "initial" {
		t.Fatal("reopening the history cursor did not publish the matching older commit")
	}
	if got := k.continuations.Load(); got != wantRequests {
		t.Fatalf("got %d continuation requests, want %d", got, wantRequests)
	}
	if got := len(h.app.project.log.commits); got != 2 {
		t.Fatalf("replayed history was appended to the existing page: got %d commits, want 2", got)
	}
}

func TestLogReloadsWhenTheExpiredLegacyBranchWasDeleted(t *testing.T) {
	dir, kernel := newFilteredLogPagingFixture(t)
	kernel.legacy = true
	gitRun(t, dir, "branch", "removed")
	h := newHarness(t, kernel)
	openLogWithUnmatchedPage(t, h, dir)
	project := h.app.project
	h.app.setLogReference(project, "refs/heads/removed", "removed")
	h.settleChain()
	if project.log.reference != "refs/heads/removed" || project.log.cursor == "" {
		t.Fatalf("branch filter %q loaded %d commits without a continuation cursor", project.log.reference, len(project.log.commits))
	}

	gitRun(t, dir, "branch", "-D", "removed")
	kernel.expireNext.Store(true)
	logger := &faultLog{}
	h.app.logSink = logger
	h.clickNamed(h.app.text.Git.LoadMore)
	h.settleChain()
	if project.log.reference != "" || project.log.moreFailed {
		t.Fatalf("deleted branch did not reload the history: reference %q, pagination failed %t", project.log.reference, project.log.moreFailed)
	}
	if len(project.log.commits) == 0 || project.log.commits[0].Subject != "newer commit" {
		t.Fatal("the surviving history was not loaded")
	}
	logger.mu.Lock()
	defer logger.mu.Unlock()
	var actions, recoveries []recordedEvent
	for _, entry := range logger.events {
		if entry.event == "app.action.performed" && entry.fields["action"] == "git.log.loadMore" {
			actions = append(actions, entry)
		}
		if entry.event == backgroundFailedEvent && entry.fields["operation"] == "git_history_filtered_read" {
			recoveries = append(recoveries, entry)
		}
	}
	if len(actions) != 1 || actions[0].op == "" || actions[0].fields["surface"] != string(surfaceButton) {
		t.Fatalf("load-more action records = %+v, want one button operation", actions)
	}
	if len(recoveries) != 1 || recoveries[0].op != actions[0].op ||
		recoveries[0].fields["error_code"] != string(core.CodeProcessFailed) ||
		recoveries[0].fields["error"] != "lithe core: git.historyPage: The selected Git reference no longer exists. Reloaded all references. (process_failed)" {
		t.Fatalf("filter reset records = %+v, want one recovery with operation %q", recoveries, actions[0].op)
	}
}

type replacedHistoryPager struct {
	wantToken string
	expired   bool
	requests  int
	closed    []string
}

func (p *replacedHistoryPager) GitHistoryPage(_ context.Context, _, _, cursor string, _, _ int, resumeToken ...string) (core.GitHistoryPage, error) {
	p.requests++
	if p.expired && cursor == "" && len(resumeToken) == 0 {
		return core.GitHistoryPage{
			Commits: []core.GitCommit{{Hash: "old", Decorations: "tag: moved"}},
			HasMore: true, NextCursor: "replacement",
		}, nil
	}
	if cursor != "expired" || !slices.Equal(resumeToken, []string{p.wantToken}) {
		return core.GitHistoryPage{}, errors.New("unexpected history continuation request")
	}
	if p.expired {
		return core.GitHistoryPage{}, &core.Error{
			Command: "git.historyPage", Code: core.CodeInvalidRequest, Details: cursor,
		}
	}
	return core.GitHistoryPage{HistoryChanged: true}, nil
}

func (p *replacedHistoryPager) CloseGitHistoryCursor(_ context.Context, _, cursor string) (bool, error) {
	p.closed = append(p.closed, cursor)
	return true, nil
}

func TestLogDoesNotAppendAfterTheExpiredHistoryChanged(t *testing.T) {
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"Core rejected the changed history", "proof"},
		{"older Core rejected the expired cursor", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pager := &replacedHistoryPager{wantToken: tc.token, expired: tc.token == ""}
			loaded := []core.GitCommit{{Hash: "old", Decorations: "tag: release"}}
			page, err := readGitLogPage(t.Context(), pager, "repo", "refs/heads/main", "expired", logPageSize, logWindowSize, tc.token, loaded, func(root, cursor string) {
				if _, err := pager.CloseGitHistoryCursor(t.Context(), root, cursor); err != nil {
					t.Fatal(err)
				}
			})
			if !errors.Is(err, errLogHistoryChanged) || len(page.Commits) != 0 {
				t.Fatalf("got page %+v and error %v, want a history reload without an appended page", page, err)
			}
			wantRequests := 1
			var wantClosed []string
			if tc.token == "" {
				wantRequests = 2
				wantClosed = []string{"replacement"}
			}
			if pager.requests != wantRequests || !slices.Equal(pager.closed, wantClosed) {
				t.Fatalf("got %d reads and closed %v, want %d and %v", pager.requests, pager.closed, wantRequests, wantClosed)
			}
		})
	}
}

type logCursorCloseCall struct {
	root, cursor string
	binding      *core.RemoteWorkspace
	bounded      bool
	err          error
}

type logCursorLifecycleKernel struct {
	gitKernel
	replayStarted chan struct{}
	windowStarted chan struct{}
	failGraph     bool
	mu            sync.Mutex
	closes        []logCursorCloseCall
}

func (k *logCursorLifecycleKernel) GitReferences(context.Context, string) (core.GitReferences, error) {
	return core.GitReferences{}, nil
}

func (k *logCursorLifecycleKernel) GitGraph(_ context.Context, request core.GraphRequest) (core.Graph, error) {
	if k.failGraph {
		return core.Graph{}, errors.New("initial graph projection failed")
	}
	rows := make([]core.GraphRow, len(request.Commits))
	for i, commit := range request.Commits {
		rows[i].CommitHash = commit.Hash
	}
	return core.Graph{Rows: rows}, nil
}

func (k *logCursorLifecycleKernel) GitHistoryPage(ctx context.Context, _, reference, cursor string, limit, _ int, _ ...string) (core.GitHistoryPage, error) {
	switch cursor {
	case "expired":
		if k.replayStarted != nil {
			close(k.replayStarted)
			<-ctx.Done()
		}
		// The request may finish just before Core observes cancellation.
		return core.GitHistoryPage{HasMore: true, NextCursor: "fresh"}, nil
	case "":
		if reference == "HEAD" {
			return core.GitHistoryPage{Commits: []core.GitCommit{{Hash: "replacement"}}}, nil
		}
		if limit == logWindowSize && k.windowStarted != nil {
			close(k.windowStarted)
			<-ctx.Done()
			return core.GitHistoryPage{NextCursor: "window"}, nil
		}
		// A read can return a cursor after cancellation if Core already prepared the result.
		return core.GitHistoryPage{Commits: []core.GitCommit{{Hash: "loaded"}}, HasMore: true, NextCursor: "fresh"}, nil
	default:
		if err := ctx.Err(); err != nil {
			return core.GitHistoryPage{}, err
		}
		return core.GitHistoryPage{}, errors.New("unexpected continuation")
	}
}

func (k *logCursorLifecycleKernel) CloseGitHistoryCursor(ctx context.Context, root, cursor string) (bool, error) {
	_, bounded := ctx.Deadline()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.closes = append(k.closes, logCursorCloseCall{
		root: root, cursor: cursor, binding: core.RemoteWorkspaceOf(ctx), bounded: bounded, err: ctx.Err(),
	})
	return true, nil
}

func (k *logCursorLifecycleKernel) closed(name string) (logCursorCloseCall, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, call := range k.closes {
		if call.cursor == name {
			return call, true
		}
	}
	return logCursorCloseCall{}, false
}

func waitForLogCursorLifecycle(t *testing.T, a *App) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.tasks.running.WaitContext(ctx); err != nil {
		t.Fatalf("waiting for Git Log lifecycle tasks: %v", err)
	}
}

func TestLogCursorCleanupKeepsRemoteBinding(t *testing.T) {
	binding := core.NewRemoteWorkspace("/placeholder", "/remote", nil)
	binding.Attach("test-session")
	owner, cancel := context.WithCancel(core.WithRemoteWorkspace(t.Context(), binding))
	cancel()
	k := &logCursorLifecycleKernel{}
	p := &project{ctx: owner, root: "/current"}
	p.log.cursorRoot, p.log.cursor = "/original", "remote-cursor"
	a := &App{kernel: k, project: p}
	a.releaseLogCursor(p)
	waitForLogCursorLifecycle(t, a)
	got, ok := k.closed("remote-cursor")
	if !ok || got.root != "/original" || got.binding == nil || got.binding.SessionID() != binding.SessionID() || !got.bounded || got.err != nil {
		t.Fatalf("remote cursor cleanup used %+v, want the owning workspace and a fresh deadline", got)
	}
}

func TestLogClosesCursorAfterInitialProjectionFailure(t *testing.T) {
	k := &logCursorLifecycleKernel{failGraph: true}
	p := &project{ctx: t.Context(), root: "/repo"}
	p.git.loaded, p.git.status.RepositoryRoot = true, p.root
	a := &App{kernel: k, project: p}
	a.chat = a.newAgentChat()
	a.loadLog(p)
	waitForLogCursorLifecycle(t, a)
	a.drain()
	waitForLogCursorLifecycle(t, a)
	if p.log.err == nil || p.log.cursor != "" {
		t.Fatal("a failed first graph should report an error and publish no cursor")
	}
	got, ok := k.closed("fresh")
	if !ok || got.root != p.root || !got.bounded || got.err != nil {
		t.Fatalf("closed %+v after the first graph failed, want the fresh cursor", got)
	}
}

func TestLogReloadCancelsCursorReplay(t *testing.T) {
	for _, merged := range []bool{false, true} {
		name := "single repository"
		if merged {
			name = "merged repositories"
		}
		t.Run(name, func(t *testing.T) {
			k := &logCursorLifecycleKernel{replayStarted: make(chan struct{})}
			owner, cancel := context.WithCancel(t.Context())
			p := &project{ctx: owner, root: "/repo"}
			p.git.loaded, p.git.status.RepositoryRoot = true, p.root
			a := &App{kernel: k, project: p}
			a.chat = a.newAgentChat()
			t.Cleanup(func() {
				cancel()
				waitForLogCursorLifecycle(t, a)
			})
			l := &p.log
			l.started = true
			loaded := []core.GitCommit{{Hash: "loaded"}}
			if merged {
				l.walks = []logWalk{{id: "repo", root: p.root, cursor: "expired", commits: loaded}}
				l.setMerged(loaded, []logOrigin{{key: "loaded"}}, []int{0})
			} else {
				l.commits = loaded
				l.cursorRoot, l.cursor, l.hasMore = p.root, "expired", true
				k.windowStarted = make(chan struct{})
				a.loadLogWindow(p, l.gen)
			}
			a.loadMoreLog(p)
			wait, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			select {
			case <-k.replayStarted:
			case <-wait.Done():
				t.Fatal("the expired cursor did not start a replacement read")
			}
			if k.windowStarted != nil {
				select {
				case <-k.windowStarted:
				case <-wait.Done():
					t.Fatal("the wider graph window did not start")
				}
			}

			a.setLogReference(p, "HEAD", "HEAD")
			waitForLogCursorLifecycle(t, a)
			a.drain()
			waitForLogCursorLifecycle(t, a)
			if l.reference != "HEAD" || l.loadingMore || l.moreFailed || l.visibleRow("replacement") != 0 || l.cursor != "" {
				t.Fatal("a canceled continuation changed the new log")
			}
			cursorNames := []string{"fresh"}
			if k.windowStarted != nil {
				cursorNames = append(cursorNames, "window")
			}
			for _, cursor := range cursorNames {
				got, ok := k.closed(cursor)
				if !ok || got.root != p.root || !got.bounded || got.err != nil {
					t.Fatalf("switching the log left the %s cursor without valid cleanup", cursor)
				}
			}
		})
	}
}

func TestLogRetriesTheProjectionOfAnAlreadyReadPage(t *testing.T) {
	dir, k := newFilteredLogPagingFixture(t)
	h := newHarness(t, k)
	openLogWithUnmatchedPage(t, h, dir)
	k.failGraph.Store(true)

	h.clickNamed(h.app.text.Git.LoadMore)
	h.settleChain()
	if _, ok := h.findPageHit("initial"); ok {
		t.Fatal("the failed projection published the new row")
	}
	logger := &opRecordingLog{}
	h.app.logSink = logger
	h.clickNamed(h.app.text.Git.Retry)
	h.settleChain()
	if _, ok := h.findPageHit("initial"); !ok {
		t.Fatal("reprojection did not publish the matching commit from the already loaded page")
	}
	if got := k.continuations.Load(); got != 1 {
		t.Fatalf("retry requested another history page: got %d continuation requests, want 1", got)
	}
	if ops := logger.ops("app.action.performed"); len(ops) != 1 || ops[0] == "" {
		t.Fatalf("retry operation IDs = %q, want one operation", ops)
	}
}

// cappedHistoryKernel reads the history as gitKernel does but says every walk stopped at its
// limit while the history goes on, and records the most commits each page asked Core to read.
type cappedHistoryKernel struct {
	gitKernel
	mu  sync.Mutex
	max []int
}

func (k *cappedHistoryKernel) GitHistoryPage(ctx context.Context, root, reference, cursor string, limit, maxCommits int, resumeToken ...string) (core.GitHistoryPage, error) {
	k.mu.Lock()
	k.max = append(k.max, maxCommits)
	k.mu.Unlock()
	page, err := k.gitKernel.GitHistoryPage(ctx, root, reference, cursor, limit, maxCommits, resumeToken...)
	page.HasMore, page.NextCursor, page.LimitReached = false, "", true
	return page, err
}

// asked is the most commits each page so far asked Core to read.
func (k *cappedHistoryKernel) asked() []int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.max)
}

// The log of one repository asks Core to read as many commits as the Git Log settings let it.
// When the history goes on past them, the list ends in a note that older commits are beyond the
// read limit and a button that opens those settings, never a failure and a retry. A changed limit
// is stored, the default as zero, and reads the log again with the new one.
func TestLogEndsAtItsLimitWithANoteThatOpensTheSettings(t *testing.T) {
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	k := &cappedHistoryKernel{gitKernel: gitKernel{core.NewClient()}}
	h := newHarness(t, k)
	h.app.settings.GitLogLimit = 2000
	p := h.openLog(t, dir)
	if got := k.asked(); len(got) == 0 || got[0] != 2000 {
		t.Fatalf("the first page asked Core for at most %v commits, want 2000", got)
	}
	if !p.log.limitReached || p.log.hasMore {
		t.Fatalf("the log says limit reached %v, more %v; want the limit note and no more", p.log.limitReached, p.log.hasMore)
	}
	g := h.app.text.Git
	if !h.shows(g.LimitReached(2)) || h.shows(g.LoadMoreFailed) || h.shows(g.Retry) {
		t.Fatalf("the end of the log does not say %q alone", g.LimitReached(2))
	}

	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	h.clickNamed(g.AdjustLimit)
	h.settle()
	if n := countPerformed(log, "settings.open"); n != 1 {
		t.Fatalf("%q opened the settings %d times, want once", g.AdjustLimit, n)
	}

	defaults := h.app.workbenchPreferences()
	h.app.setGitLogLimits(10000, defaults.GitLogMergedLimit.Default)
	h.settleUntil("the log read again", func() bool {
		got := k.asked()
		return !p.log.loading && got[len(got)-1] == 10000
	})
	if h.app.settings.GitLogLimit != 10000 || h.app.settings.GitLogMergedLimit != 0 {
		t.Fatalf("stored limits %d and %d, want 10000 and the default as zero", h.app.settings.GitLogLimit, h.app.settings.GitLogMergedLimit)
	}
	h.app.setGitLogLimits(defaults.GitLogLimit.Default, 30000)
	h.settle()
	if h.app.settings.GitLogLimit != 0 || h.app.settings.GitLogMergedLimit != 30000 {
		t.Fatalf("stored limits %d and %d, want the default as zero and 30000", h.app.settings.GitLogLimit, h.app.settings.GitLogMergedLimit)
	}
	if got := k.asked(); got[len(got)-1] != defaults.GitLogLimit.Default {
		t.Fatalf("the log of one repository read again with %d, want the default %d", got[len(got)-1], defaults.GitLogLimit.Default)
	}
}
