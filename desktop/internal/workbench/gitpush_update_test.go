package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type failOnceOperationStateKernel struct {
	*gitKernel
	fail atomic.Bool
}

func (k *failOnceOperationStateKernel) GitOperationControl(context.Context, string, string) error {
	return nil
}

func (k *failOnceOperationStateKernel) GitOperationState(ctx context.Context, root string) (core.GitOperation, error) {
	if k.fail.CompareAndSwap(true, false) {
		return core.GitOperation{}, errors.New("operation state unavailable")
	}
	return k.Client.GitOperationState(ctx, root)
}

// publishFromClone commits name with contents in a fresh clone of remote and pushes it, so the
// remote has a commit the other clones lack.
func publishFromClone(t *testing.T, root, remote, name, contents string) {
	t.Helper()
	other := filepath.Join(root, "other-"+name)
	gitRun(t, root, "clone", "-q", "-b", "main", remote, other)
	if err := os.WriteFile(filepath.Join(other, name), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, other, "add", name)
	gitRun(t, other, "commit", "-q", "-m", "theirs")
	gitRun(t, other, "push", "-q", "origin", "HEAD")
}

// rejectedPushProject is a project whose clone commits name while its remote received a commit
// of shared.txt; it returns the harness, the project, the clone and the remote. Naming shared.txt
// makes the two commits conflict.
func rejectedPushProject(t *testing.T, name string) (*harness, *project, string, string) {
	t.Helper()
	requireTestGit(t)
	root := t.TempDir()
	local := filepath.Join(root, "local")
	remote := pushedRepository(t, local, root, "project")
	publishFromClone(t, root, remote, "shared.txt", "theirs\n")
	commitFile(t, local, name, "mine")
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	return h, h.openCommit(local), local, remote
}

// pushReviewed opens the Push dialog of the project, waits for its review and pushes it.
func (h *harness) pushReviewed(p *project) {
	h.t.Helper()
	h.app.openPush(p, surfaceButton)
	s := &p.review.push
	h.awaitWithin(reviewTimeout, "the push review", func() bool { return s.hasPrev && !s.loading })
	h.app.submitPush(p)
}

// pumpFrame paints the next frame without waiting for background work.
func (h *harness) pumpFrame() {
	h.t.Helper()
	if err := h.driver.Pump(); err != nil {
		h.t.Fatal(err)
	}
}

// awaitPushRejectedQuestion waits for the dialog that asks how to update a rejected push.
func (h *harness) awaitPushRejectedQuestion(p *project) *pushUpdateState {
	h.t.Helper()
	sync := &p.log.sync
	h.awaitWithin(reviewTimeout, "the rejected push question", func() bool { return sync.dialog == syncDialogPushRejected && !sync.active() })
	h.settleChain()
	return &sync.pushUpdate
}

func TestContinueOperationStateFailureRetainsPushReviewAction(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(root, "local")
	pushedRepository(t, local, root, "project")
	kernel := &failOnceOperationStateKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openCommit(local)
	kernel.fail.Store(true)
	reviewOpened := false
	waiting := &waitingPush{push: rejectedPush{root: local, review: func(a *App) { reviewOpened = true }}}
	p.log.sync.pushUpdate.waiting = waiting
	p.gitHistory.operation = core.GitOperation{Kind: gitOperationMerge}
	p.gitHistory.operationRoot = local

	h.app.controlGitOperation(p, core.GitOperationContinue)
	h.awaitWithin(reviewTimeout, "the failed operation-state read", func() bool {
		return !p.gitHistory.busy && p.waitingPushAt(local) == nil && !p.log.sync.active()
	})
	failed := slices.IndexFunc(h.app.notifications.list, func(n *notification) bool {
		return n.act != nil && n.actLabel == h.shared("desktop.gitReview.pushReviewAction")
	})
	if failed < 0 {
		t.Fatal("the failed state read has no notification that reopens push review")
	}
	h.app.notifications.list[failed].act(h.app)
	if !reviewOpened {
		t.Fatal("the push review action did not run")
	}
}

// A push the remote refuses for lacking its new commits asks, with merge preselected when Git
// configures nothing, and the chosen merge is pushed with the remote branch named in its title.
func TestRejectedPushAsksThenMergesAndPushesAgain(t *testing.T) {
	h, p, local, remote := rejectedPushProject(t, "mine.txt")

	h.pushReviewed(p)
	s := h.awaitPushRejectedQuestion(p)
	if s.push.branch != "main" || s.push.upstream != "origin/main" || !slices.Equal(s.plan.Strategies, []core.GitPullStrategy{core.GitPullMerge, core.GitPullRebase}) ||
		s.plan.DefaultStrategy != core.GitPullMerge || s.plan.AutoStash {
		t.Fatalf("question = %+v, want merge or rebase of main onto origin/main with merge preselected", s)
	}
	if !h.shows(h.shared("desktop.pushUpdate.title")) || !h.shows(h.shared("desktop.pushUpdate.rebase")) {
		t.Fatal("the rejected push question is not on screen with both strategies")
	}
	syncStarted, syncRelease := make(chan struct{}), make(chan struct{})
	releaseSync := sync.OnceFunc(func() { close(syncRelease) })
	defer releaseSync()
	update := p.log.sync.pushUpdate.push
	first := h.app.runSyncAt(p, local, "git_push_update", pushUpdateLabel(h.app.language(), update.branch), nil, func(ctx context.Context, _ Kernel, _ string) (func(*App), error) {
		close(syncStarted)
		select {
		case <-syncRelease:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return nil, nil
	})
	awaitTaskGroupSignal(t, syncStarted, "first update start")
	completed := false
	first.done = func(*App, error) { completed = true }
	h.app.confirmPushUpdate(p, core.GitPullMerge)
	if p.log.sync.dialog != syncDialogPushRejected || first.done == nil {
		t.Fatal("the same update already running discarded the rejected push dialog or its completion hook")
	}
	reviewed := false
	waiting := &waitingPush{push: rejectedPush{root: local, branch: update.branch, review: func(*App) { reviewed = true }}}
	p.log.sync.pushUpdate.waiting = waiting
	h.app.resumeWaitingPush(p, waiting)
	paused := slices.IndexFunc(h.app.notifications.list, func(n *notification) bool {
		return n.text == h.shared("desktop.pushUpdate.syncBusy") && n.act != nil
	})
	if paused < 0 || p.waitingPushAt(local) != nil {
		t.Fatal("the same update already running must leave a manual retry instead of a pending push")
	}
	releaseSync()
	h.awaitWithin(reviewTimeout, "the first update", func() bool { return !p.log.sync.active() })
	if !completed || reviewed {
		t.Fatal("the first update lost its completion or retried the push automatically")
	}
	h.app.notifications.list[paused].act(h.app)
	if !reviewed {
		t.Fatal("the notification did not reopen the waiting push")
	}
	h.clickNamed(h.shared("desktop.pushUpdate.merge"))
	h.awaitWithin(reviewTimeout, "the merged push", func() bool {
		return !p.log.sync.active() && remoteHead(t, remote) == gitRun(t, local, "rev-parse", "HEAD")
	})
	if subject := gitRun(t, remote, "log", "-1", "--format=%s", "main"); subject != "Merge remote-tracking branch 'origin/main'" {
		t.Fatalf("remote tip subject = %q, want the merge of origin/main", subject)
	}
	if p.log.sync.dialog != syncDialogNone {
		t.Fatalf("dialog %v stayed open after the push", p.log.sync.dialog)
	}
}

// With the preference on, the rejected push is rebased as Git configures it and pushed without
// a question.
func TestRejectedPushUpdatesWithoutAskingWhenPreferred(t *testing.T) {
	h, p, local, remote := rejectedPushProject(t, "mine.txt")
	gitRun(t, local, "config", "pull.rebase", "true")
	h.app.settings.AutoUpdateRejectedPush = true

	h.pushReviewed(p)
	h.awaitWithin(reviewTimeout, "the rebased push", func() bool {
		return !p.log.sync.active() && remoteHead(t, remote) == gitRun(t, local, "rev-parse", "HEAD")
	})
	if p.log.sync.dialog != syncDialogNone {
		t.Fatalf("dialog %v opened although the preference updates without asking", p.log.sync.dialog)
	}
	if merges := gitRun(t, local, "rev-list", "--merges", "--count", "HEAD"); merges != "0" {
		t.Fatalf("history has %s merge commits, want the configured rebase", merges)
	}
	// The remote's commit is under the pushed one, so the first push was refused and updated.
	gitRun(t, local, "cat-file", "-e", "HEAD:shared.txt")
}

// An update that stops on conflicts opens them, the banner says the push waits, the conflict
// dialog marks the saved resolution resolved, and continuing pushes.
func TestRejectedPushWaitsForConflictsAndPushesAfterContinue(t *testing.T) {
	h, p, local, remote := rejectedPushProject(t, "shared.txt")
	h.pushReviewed(p)
	h.awaitPushRejectedQuestion(p)
	remoteBefore := remoteHead(t, remote)
	h.clickNamed(h.shared("desktop.pushUpdate.merge"))
	conflicts := &p.gitHistory.conflicts
	h.awaitWithin(reviewTimeout, "the conflicted update", func() bool {
		return !p.log.sync.active() && p.waitingPushAt(local) != nil && conflicts.open && len(p.gitHistory.operation.ConflictedPaths) == 1
	})
	if remoteHead(t, remote) != remoteBefore {
		t.Fatal("the conflicted update pushed")
	}

	h.settleChain()
	h.clickNamed("shared.txt")
	path := filepath.Join(local, "shared.txt")
	h.await("the conflicted file opens and is scanned", func() bool {
		d := p.docs.byPath(path)
		return d != nil && d.gitConflicts.computed && !d.gitConflicts.pending
	})
	d := p.docs.byPath(path)
	d.gitConflicts.debounce = -1
	if h.app.gitConflictResolvable(p, d) {
		t.Fatal("a file with conflict markers may be marked resolved")
	}
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: d.view.TextSnapshot().Len()}, Text: "resolved\n"}}); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if h.app.gitConflictResolvable(p, d) {
		t.Fatal("an unsaved resolution may be marked resolved")
	}
	// From the save on, each step awaits what it shows rather than settling, which would also
	// wait for the unrelated work a real repository runs after a save.
	h.sendNamed(h.shared("ui.save"))
	h.await("the saved resolution is scanned", func() bool { return h.app.gitConflictResolvable(p, d) })
	h.pumpFrame()
	h.sendNamed(h.shared("desktop.gitConflicts.markResolved"))
	h.awaitWithin(reviewTimeout, "the file staged as resolved", func() bool {
		return !conflicts.resolving && len(p.gitHistory.operation.ConflictedPaths) == 0 && p.gitHistory.operation.Kind == gitOperationMerge
	})
	h.pumpFrame()
	h.sendNamed(h.shared("desktop.gitReview.close"))
	h.await("the conflict dialog closes", func() bool { return !conflicts.open })
	h.pumpFrame()
	if !h.shows(h.shared("desktop.pushUpdate.continueAndPush")) {
		t.Fatal("the operation banner does not offer to continue and push")
	}
	h.sendNamed(h.shared("desktop.pushUpdate.continueAndPush"))
	h.awaitWithin(reviewTimeout, "the push after continuing", func() bool {
		return !p.gitHistory.busy && !p.log.sync.active() && p.waitingPushAt(local) == nil && remoteHead(t, remote) == gitRun(t, local, "rev-parse", "HEAD")
	})
}

// Git can finish the update and then fail to restore the uncommitted changes it stashed. Nothing
// is pushed, no push waits since no operation is left to continue, and the notice names the
// stash entry Git kept and offers the review that pushes again.
func TestRejectedPushReportsChangesTheAutostashCouldNotRestore(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	local := filepath.Join(root, "local")
	remote := pushedRepository(t, local, root, "project")
	publishFromClone(t, root, remote, "project.txt", "theirs\n")
	commitFile(t, local, "mine.txt", "mine")
	if err := os.WriteFile(filepath.Join(local, "project.txt"), []byte("uncommitted\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	p := h.openCommit(local)
	remoteBefore := remoteHead(t, remote)

	h.pushReviewed(p)
	if s := h.awaitPushRejectedQuestion(p); !s.plan.AutoStash {
		t.Fatalf("question = %+v, want the local changes stashed around the update", s.plan)
	}
	h.clickNamed(h.shared("desktop.pushUpdate.merge"))
	want := i18n.SharedFormat(h.app.language(), "desktop.pushUpdate.unresolvedStash", map[string]string{"branch": "main", "stash": "stash@{0}"})
	h.awaitWithin(reviewTimeout, "the unresolved update", func() bool { return !p.log.sync.active() && h.notified(want) })
	if remoteHead(t, remote) != remoteBefore {
		t.Fatal("the update pushed while restored changes conflicted")
	}
	if p.waitingPushAt(local) != nil || p.gitHistory.conflicts.open {
		t.Fatalf("waiting %v, conflict dialog open %v; want no push waiting and no operation dialog", p.waitingPushAt(local), p.gitHistory.conflicts.open)
	}
}

// Aborting the stopped update drops the push that waited for it.
func TestAbortingAConflictedUpdateDropsTheWaitingPush(t *testing.T) {
	h, p, local, remote := rejectedPushProject(t, "shared.txt")
	h.pushReviewed(p)
	h.awaitPushRejectedQuestion(p)
	remoteBefore := remoteHead(t, remote)
	h.clickNamed(h.shared("desktop.pushUpdate.merge"))
	h.awaitWithin(reviewTimeout, "the conflicted update", func() bool { return !p.log.sync.active() && p.waitingPushAt(local) != nil })
	h.awaitWithin(reviewTimeout, "the operation state", func() bool { return p.gitHistory.operation.Kind == gitOperationMerge })

	h.app.controlGitOperation(p, core.GitOperationAbort)
	h.awaitWithin(reviewTimeout, "the aborted update", func() bool {
		return !p.gitHistory.busy && p.waitingPushAt(local) == nil && p.gitHistory.operation.Kind == ""
	})
	if remoteHead(t, remote) != remoteBefore || p.log.sync.active() {
		t.Fatal("aborting the update pushed")
	}
}

// A refusal no update gets past is reported in the user's language with the remote's words.
func TestPushFailureReasonWordsRefusals(t *testing.T) {
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	lang := h.app.language()
	refused := func(rejection core.GitPushRejection) error {
		return &core.GitPushRejectedError{Kernel: &core.Error{Code: core.CodeGitPushRejected, Message: "kernel words"}, Rejection: rejection}
	}
	cases := []struct {
		err  error
		want string
	}{
		{refused(core.GitPushRejection{Reason: core.GitPushRejectedFetchFirst, Updatable: true}), h.shared("desktop.pushRejected.behind")},
		{refused(core.GitPushRejection{Reason: core.GitPushRejectedStaleInfo}), h.shared("desktop.pushRejected.staleInfo")},
		{refused(core.GitPushRejection{Reason: core.GitPushRejectedRemoteRejected, Detail: "pre-receive hook declined"}), "The remote refused the push: pre-receive hook declined"},
		{refused(core.GitPushRejection{Reason: core.GitPushRejectedOther}), h.shared("desktop.pushRejected.refused")},
		{&core.Error{Code: core.CodeProcessFailed, Message: "fatal: unable to access"}, "fatal: unable to access"},
	}
	for _, c := range cases {
		if got := pushFailureReason(lang, c.err); got != c.want {
			t.Errorf("pushFailureReason(%v) = %q, want %q", c.err, got, c.want)
		}
	}
	if !updatableRejection(cases[0].err) || updatableRejection(cases[1].err) || updatableRejection(cases[4].err) {
		t.Fatal("updatableRejection does not follow Core's classification")
	}
}

// In Push Commits, a submodule the remote refused offers Update and Push. Its commits are
// recorded by the parent, so only merge is offered; once it is pushed the dialog reopens and the
// parent, skipped before, pushes.
func TestPushCommitsUpdatesARejectedSubmoduleThenPushesTheParent(t *testing.T) {
	requireTestGit(t)
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	parentRemote := pushedRepository(t, parent, root, "parent")
	child := filepath.Join(parent, "child")
	childRemote := pushedRepository(t, child, root, "child")
	publishFromClone(t, root, childRemote, "theirs.txt", "theirs\n")
	commitFile(t, child, "child.txt", "child work")
	gitRun(t, parent, "add", "child")
	gitRun(t, parent, "commit", "-q", "-m", "record child")
	recorded := gitRun(t, child, "rev-parse", "HEAD")

	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openCommit(parent)
	bindings := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: parent}, {ID: "child", Root: child}}
	h.app.openWorkspacePush(p, bindings, map[string]string{commitRepositoryID: "parent"}, nil, surfaceButton)
	s := h.awaitWorkspacePush(p)
	h.clickNamed(h.shared("desktop.git.pushAll.push"))
	h.awaitWithin(reviewTimeout, "the rejected push", func() bool { return len(s.outcomes) == 2 && !s.busy })
	if outcome := s.outcomes["child"]; !outcome.updatable || outcome.err != h.shared("desktop.pushRejected.behind") {
		t.Fatalf("child outcome = %+v, want an updatable rejection worded for the user", outcome)
	}
	if outcome := s.outcomes[commitRepositoryID]; outcome.skippedFor != "child" {
		t.Fatalf("parent outcome = %+v, want it skipped for the child", outcome)
	}
	failed := slices.IndexFunc(h.app.notifications.list, func(n *notification) bool { return n.act != nil })
	if failed < 0 {
		t.Fatal("the failed push has no notification that reopens the dialog")
	}
	h.app.notifications.list[failed].act(h.app)
	s = h.awaitWorkspacePush(p)
	h.settleChain()
	h.clickNamed(h.shared("desktop.pushUpdate.action"))

	question := h.awaitPushRejectedQuestion(p)
	if !question.push.keepLocalCommits || !question.push.checkSubmodules || !slices.Equal(question.plan.Strategies, []core.GitPullStrategy{core.GitPullMerge}) {
		t.Fatalf("question = %+v, want merge only for commits the parent records", question)
	}
	if !h.shows(h.shared("desktop.pushUpdate.mergeOnly")) {
		t.Fatal("the question does not say why rebasing is not offered")
	}
	h.clickNamed(h.shared("desktop.pushUpdate.merge"))
	s = h.awaitWorkspacePush(p)
	if remoteHead(t, childRemote) != gitRun(t, child, "rev-parse", "HEAD") || !s.outcomes["child"].pushed {
		t.Fatalf("child outcome = %+v, want the merged child pushed and the dialog reopened", s.outcomes["child"])
	}
	// The merge keeps the commit the parent records; gitRun fails the test if it is gone.
	gitRun(t, child, "merge-base", "--is-ancestor", recorded, "HEAD")
	parentBefore := remoteHead(t, parentRemote)
	h.clickNamed(h.shared("desktop.git.pushAll.push"))
	h.awaitWithin(reviewTimeout, "the parent push", func() bool { return !s.busy && !s.open })
	if remoteHead(t, parentRemote) == parentBefore {
		t.Fatal("the parent was not pushed after the child")
	}
}
