package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

type asyncGitNotificationKernel struct {
	gitKernel
	pushErr     error
	rollbackErr error
	diffCalls   atomic.Int32
	blameCalls  atomic.Int32
}

func newAsyncGitNotificationKernel() *asyncGitNotificationKernel {
	return &asyncGitNotificationKernel{gitKernel: gitKernel{core.NewClient()}}
}

func (k *asyncGitNotificationKernel) GitDiff(context.Context, core.GitDiffRequest) ([]core.GitDiffFile, error) {
	k.diffCalls.Add(1)
	return nil, nil
}

func (k *asyncGitNotificationKernel) GitBlame(context.Context, string, string) ([]core.GitBlameLine, error) {
	k.blameCalls.Add(1)
	return nil, nil
}

func (k *asyncGitNotificationKernel) GitRollbackPrepare(context.Context, string, []core.GitChange, bool) ([]core.GitRollbackStep, error) {
	return []core.GitRollbackStep{{Operation: "discard", Paths: []string{"a.txt"}}}, nil
}

func (k *asyncGitNotificationKernel) GitRunRollbackStep(context.Context, string, core.GitRollbackStep) error {
	return k.rollbackErr
}

func (k *asyncGitNotificationKernel) GitPushPreviewOf(context.Context, string, core.GitReference, core.GitPushTags, core.PushTargetChoice) (core.GitPushPreview, error) {
	return core.GitPushPreview{
		Commits: []core.GitCommit{{Hash: "abc1234", Subject: "commit"}},
	}, nil
}

func (k *asyncGitNotificationKernel) GitPush(context.Context, string, core.GitPushPreview, core.GitPushTags, core.PushTargetChoice, bool, bool) error {
	return k.pushErr
}

func TestSubmitPushClosesDialogAndNotifiesWithReviewActionOnFailure(t *testing.T) {
	kernel := newAsyncGitNotificationKernel()
	kernel.pushErr = errors.New("rejected non-fast-forward")
	h := newHarness(t, kernel)
	h.app.openProject(t.TempDir())
	h.settle()
	p := h.app.project
	p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: p.root, Branch: "main"}}

	p.review.push = pushState{
		open:    true,
		root:    p.root,
		branch:  core.GitReference{FullName: "refs/heads/main", ShortName: "main", Kind: "local"},
		hasPrev: true,
		preview: core.GitPushPreview{
			Commits: []core.GitCommit{{Hash: "abc1234", Subject: "feat"}},
		},
	}

	h.app.submitPush(p)
	if p.review.push.open {
		t.Fatal("submitPush kept modal dialog open while pushing in background")
	}
	h.settle()
	h.settle()

	if len(h.app.notifications.list) == 0 {
		t.Fatal("expected failed push notification in notification history")
	}
	n := h.app.notifications.list[0]
	wantAction := i18n.Shared(h.app.language(), "desktop.gitReview.pushReviewAction")
	if n.actLabel != wantAction || n.act == nil {
		t.Fatalf("notification action = (%q, %v), want (%q, non-nil)", n.actLabel, n.act != nil, wantAction)
	}
	n.act(h.app)
	if !p.review.push.open {
		t.Fatal("notification action did not reopen push dialog")
	}
}

func TestRunRollbackClosesDialogAndNotifiesOnSuccess(t *testing.T) {
	kernel := newAsyncGitNotificationKernel()
	h := newHarness(t, kernel)
	h.app.openProject(t.TempDir())
	h.settle()
	p := h.app.project
	p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: p.root, Branch: "main"}}
	p.review.rollback = rollbackState{
		open:    true,
		root:    p.root,
		changes: []core.GitChange{{Path: "a.txt", Status: " M"}},
	}

	h.app.runRollback(p)
	if p.review.rollback.open {
		t.Fatal("runRollback kept confirmation modal open while running in background")
	}
	h.settle()
	h.settle()

	want := i18n.Shared(h.app.language(), "desktop.gitReview.rollbackDone")
	if len(h.app.notifications.list) == 0 || h.app.notifications.list[0].text != want {
		t.Fatalf("notifications = %+v, want leading %q", h.app.notifications.list, want)
	}
}

func TestRefreshGitGuttersSkipsInactiveAndCleanDocumentsAndBlameSkipsStatus(t *testing.T) {
	kernel := newAsyncGitNotificationKernel()
	h := newHarness(t, kernel)
	dir := t.TempDir()
	fileA := filepath.Join(dir, "a.go")
	fileB := filepath.Join(dir, "b.go")
	if err := os.WriteFile(fileA, []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("package b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openProject(dir)
	h.settle()
	p := h.app.project
	h.app.settings.InlineGitBlame = true
	p.git = gitState{
		loaded: true,
		status: core.GitStatus{
			RepositoryRoot: p.root,
			Branch:         "main",
			Changes:        []core.GitChange{{Path: "b.go", Status: " M"}},
		},
	}

	h.app.openFile(p, fileA)
	h.app.openFile(p, fileB)
	h.settle()
	docA := p.docs.byPath(fileA)
	docB := p.docs.byPath(fileB)
	if docA == nil || docB == nil {
		t.Fatal("expected both documents to open")
	}

	// Select clean fileA; dirty fileB is now an inactive background tab.
	h.app.selectDocument(p, docA.id)
	h.settle()
	kernel.diffCalls.Store(0)
	kernel.blameCalls.Store(0)

	// Publishing status must not spawn GitDiff for clean visible fileA or inactive fileB,
	// and must not spawn GitBlame on a plain status refresh.
	h.app.gitStatusPublished(p)
	h.settle()
	if got := kernel.diffCalls.Load(); got != 0 {
		t.Fatalf("gitStatusPublished spawned %d GitDiff calls for clean visible + inactive tab, want 0", got)
	}
	if got := kernel.blameCalls.Load(); got != 0 {
		t.Fatalf("gitStatusPublished spawned %d GitBlame calls, want 0", got)
	}
	if !docB.gutter.stale {
		t.Fatal("inactive tab docB was not marked gutter.stale")
	}

	// Switching back to dirty docB lazily refreshes its gutter once.
	h.app.selectDocument(p, docB.id)
	h.settle()
	if got := kernel.diffCalls.Load(); got != 1 {
		t.Fatalf("selecting stale dirty tab spawned %d GitDiff calls, want 1", got)
	}
	if docB.gutter.stale {
		t.Fatal("docB.gutter.stale remained true after lazy refresh")
	}
}

func TestActiveBackgroundTasksCollectsConcurrentTasksAndCancel(t *testing.T) {
	kernel := newAsyncGitNotificationKernel()
	h := newHarness(t, kernel)
	h.app.openProject(t.TempDir())
	h.settle()
	p := h.app.project

	syncCancelled := false
	pluginCancelled := false
	syncPct := 40
	pluginPct := 75.0
	p.log.sync.runs = []*syncRun{
		{
			id: 1, operation: "git_push", label: "Pushing", cancel: func() { syncCancelled = true },
			hasProgress: true, progress: core.GitProgress{Stage: "Writing objects", Percent: &syncPct},
		},
		{id: 2, operation: "git_fetch", label: "Fetching", cancel: func() { t.Error("cancelling the push cancelled the fetch") }},
	}
	p.review.rollback.busy = true
	p.workflow.progress = []pluginservice.ProgressUpdate{{
		ID:         "idx-1",
		Title:      "Indexing workspace",
		Message:    "Scanning files…",
		Percentage: &pluginPct,
		Cancel:     func() { pluginCancelled = true },
	}}

	tasks := h.app.activeBackgroundTasks(p)
	if len(tasks) != 4 {
		t.Fatalf("got %d active tasks, want 4: %+v", len(tasks), tasks)
	}
	if tasks[0].id != "git:sync:1" || tasks[1].id != "git:sync:2" || tasks[0].percent == nil || *tasks[0].percent < 0.39 || *tasks[0].percent > 0.41 {
		t.Fatalf("unexpected sync task: %+v", tasks[0])
	}
	if tasks[2].id != "git:rollback" || tasks[2].percent != nil || tasks[2].cancel != nil {
		t.Fatalf("unexpected rollback task: %+v", tasks[2])
	}
	if tasks[3].id != "plugin:idx-1" || tasks[3].percent == nil || *tasks[3].percent < 0.74 || *tasks[3].percent > 0.76 {
		t.Fatalf("unexpected plugin task: %+v", tasks[3])
	}

	tasks[0].cancel()
	tasks[3].cancel()
	if !syncCancelled || !pluginCancelled {
		t.Fatalf("cancel callbacks not invoked: sync=%v plugin=%v", syncCancelled, pluginCancelled)
	}
}

func TestReviewFixRegressions(t *testing.T) {
	t.Run("save refresh bypasses stale cached clean status", func(t *testing.T) {
		kernel := newAsyncGitNotificationKernel()
		h := newHarness(t, kernel)
		dir := t.TempDir()
		fileA := filepath.Join(dir, "a.go")
		if err := os.WriteFile(fileA, []byte("package a\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.openProject(dir)
		h.settle()
		p := h.app.project
		p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: p.root, Branch: "main"}}
		h.app.openFile(p, fileA)
		// Opening the document schedules its own diff. Let it finish before counting the save.
		h.await("initial gutter diff for a.go", func() bool {
			d := p.docs.byPath(fileA)
			return d != nil && d.gutter.cancel == nil && kernel.diffCalls.Load() > 0
		})
		docA := p.docs.byPath(fileA)
		kernel.diffCalls.Store(0)

		// Direct refreshGitGutter (as called after save) must run GitDiff even when cached
		// GitStatus still reports a clean repository.
		h.app.refreshGitGutter(p, docA)
		h.settle()
		if got := kernel.diffCalls.Load(); got != 1 {
			t.Fatalf("refreshGitGutter after save spawned %d GitDiff calls, want 1", got)
		}
	})

	t.Run("closing loading rebase preview clears previewBusy without sticking background task", func(t *testing.T) {
		kernel := newAsyncGitNotificationKernel()
		h := newHarness(t, kernel)
		h.app.openProject(t.TempDir())
		h.settle()
		p := h.app.project
		p.rebase = rebaseState{open: true, previewBusy: true}
		if got := len(h.app.activeBackgroundTasks(p)); got != 0 {
			t.Fatalf("preview load should not appear as a running rebase task, got %d", got)
		}
		h.app.closeRebase(p)
		if p.rebase.previewBusy || p.rebase.busy || p.historyBusy() {
			t.Fatalf("closeRebase left rebase stuck: previewBusy=%v busy=%v", p.rebase.previewBusy, p.rebase.busy)
		}
	})

	t.Run("closing foreground tab refreshes revealed stale document via focusSelected", func(t *testing.T) {
		kernel := newAsyncGitNotificationKernel()
		h := newHarness(t, kernel)
		dir := t.TempDir()
		fileA := filepath.Join(dir, "a.go")
		fileB := filepath.Join(dir, "b.go")
		if err := os.WriteFile(fileA, []byte("package a\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fileB, []byte("package b\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.openProject(dir)
		h.settle()
		p := h.app.project
		p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: p.root, Branch: "main"}}
		h.app.openFile(p, fileA)
		h.app.openFile(p, fileB)
		h.settle()
		docA := p.docs.byPath(fileA)
		docB := p.docs.byPath(fileB)
		h.app.selectDocument(p, docA.id)
		h.settle()
		docB.gutter.stale = true
		kernel.diffCalls.Store(0)

		h.app.closeDocument(p, docA.id)
		h.settleChain()
		if docB.gutter.stale || kernel.diffCalls.Load() != 1 {
			t.Fatalf("revealed tab after close: stale=%v diffCalls=%d, want false and 1", docB.gutter.stale, kernel.diffCalls.Load())
		}
	})

	t.Run("failed push notification reopens its own failed branch after another review", func(t *testing.T) {
		kernel := newAsyncGitNotificationKernel()
		kernel.pushErr = errors.New("rejected")
		h := newHarness(t, kernel)
		h.app.openProject(t.TempDir())
		h.settle()
		p := h.app.project
		p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: p.root, Branch: "release"}}

		releaseRef := core.GitReference{FullName: "refs/heads/release", ShortName: "release", Kind: "local"}
		mainRef := core.GitReference{FullName: "refs/heads/main", ShortName: "main", Kind: "local"}
		p.review.push = pushState{
			open:    true,
			root:    p.root,
			branch:  releaseRef,
			hasPrev: true,
			preview: core.GitPushPreview{Commits: []core.GitCommit{{Hash: "abc1234", Subject: "rel"}}},
		}
		h.app.submitPush(p)
		h.settle()
		h.settle()

		// User reviews a different branch afterwards.
		p.review.push = pushState{open: false, root: p.root, branch: mainRef}

		if len(h.app.notifications.list) == 0 || h.app.notifications.list[0].act == nil {
			t.Fatal("missing failed push notification action")
		}
		h.app.notifications.list[0].act(h.app)
		if !p.review.push.open || p.review.push.branch.FullName != releaseRef.FullName {
			t.Fatalf("reopened push branch = %q, want %q", p.review.push.branch.FullName, releaseRef.FullName)
		}
	})
}
