package workbench

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// This file keeps the state of the Commit tool window and the actions it starts: staging a
// change, and a commit that the kernel plans (git.workspaceCommitPrepare), the user reviews
// when the plan asks for it, and the window runs one step at a time
// (git.workspaceCommitStep). What the tool window shows is declared in commit_view.go, and
// commit_page.go hosts that page in the window.

const (
	// commitRunTimeout bounds a whole run: every commit and push of the plan.
	commitRunTimeout = 5 * time.Minute
	// commitListMin and commitAreaMin are the least the change list and the commit area get
	// from the splitter between them; commitAreaHeight is the commit area's first height.
	commitListMin    = 80
	commitAreaMin    = 140
	commitAreaHeight = 200
)

// commitState is what a project's Commit tool window holds: the message being typed, the
// review that is open, and the results of the last run.
type commitState struct {
	files commitFiles
	// editor holds the commit message; message is the text area's handle on it, bound once
	// so the page edits the editor the project reads.
	editor       *text.Editor
	messageField ui.Field
	amend        bool
	// author is the "Name <email>" the next commit records as its author, empty for the
	// configured identity; it clears when a commit succeeds, as amend does.
	author ui.Field
	// signOff adds a Signed-off-by trailer to the commits; it stays on until turned off.
	signOff bool
	// noVerify skips Git hooks (--no-verify) for the next commit only; it clears when a
	// commit succeeds, as amend and author do.
	noVerify bool
	// parents also records, in a parent repository, the new commits of the submodules
	// committed with it; it starts on, as on macOS.
	parents bool
	// busy is set while the kernel prepares or runs a commit; commit and staging actions wait for it.
	busy bool
	// stagingRunning, stagingCurrent and stagingQueue serialize Git stage/unstage writes so
	// rapid checkbox clicks never contend on .git/index.lock while the UI updates optimistically.
	stagingRunning  bool
	stagingCurrent  *stagingOp
	stagingQueue    []stagingOp
	stagingRevision uint64
	// review is the plan the user is asked to confirm, nil when no review is open.
	review *commitReview
	// attempt is the session of the last run, kept while its results are shown; nil when
	// there are none.
	attempt *core.WorkspaceCommitSession
	// pushAfter is set by Commit and Push while its commit runs or waits for a retry: once the
	// commit succeeds, the Push Commits dialog opens on the repositories it committed.
	pushAfter bool
	// action is the plugins' commit actions of the commit area (plugin_commit_actions.go).
	action commitActionState
	// preCommitCheckState tracks the commit options popover, async checking and findings dialog.
	preCommitCheckState
	// history is the commit message history of the commit area (commit_checks.go).
	history commitHistory
}

// commitReview is an open review: the kernel's plan, and the destination the user picked for
// each push whose branch tracks a differently named one.
type commitReview struct {
	prep    core.WorkspaceCommitPreparation
	choices map[string]core.PushTargetChoice
}

func newCommitState() commitState {
	c := commitState{parents: true}
	c.resetMessage()
	return c
}

// resetMessage empties the commit message with an editor of its own, so the history of the
// message that was committed cannot be undone into the next one.
func (c *commitState) resetMessage() {
	c.editor = text.NewEditor("")
	c.messageField = ui.Field{}
	c.messageField.Bind(c.editor)
}

// message is the typed commit message without the text an input method is still composing
// and without the blank space around it.
func (c *commitState) message() string {
	return strings.TrimSpace(c.editor.CommittedString())
}

// answered reports that every push of the review has a destination.
func (r *commitReview) answered() bool {
	for _, q := range r.prep.PushTargetQuestions {
		if _, ok := r.choices[q.RepositoryID]; !ok {
			return false
		}
	}
	return true
}

// repositoryRoot is the top level of the project's repository: the paths of the status are
// relative to it, and Git commits there.
func (g gitState) repositoryRoot(projectRoot string) string {
	root := g.status.RepositoryRoot
	if filepath.IsAbs(root) {
		return root
	}
	return filepath.Join(projectRoot, root)
}

// commitRepositoryID is the ID the project's repository has in a workspace commit: the
// project is the workspace, and its repository the only one.
const commitRepositoryID = "."

// commitTarget is a checkout the commit flow commits in, with its own message, review and
// results: the project's repository, which the Commit tool window commits, or a linked
// worktree, which the Changes tab of the Worktrees tab commits.
type commitTarget struct {
	state *commitState
	// root is the top level of the repository the commit runs in.
	root string
	// scope is the ChangeList scope the commit is held to; a linked worktree has none.
	scope *core.ChangeListScope
	// written reads again what a run changed.
	written func(*App)
	// console says a run shows the Console tab of the Git tool window: the commit is the
	// Commit tool window's, outside the Git tool window.
	console bool
}

// projectCommit is the commit of the project's repository, held to the active ChangeList.
func (p *project) projectCommit() commitTarget {
	return commitTarget{
		state:   &p.commit,
		root:    p.git.repositoryRoot(p.root),
		scope:   p.commitScope(),
		console: true,
		written: func(a *App) {
			a.checkoutWritten(p, p.git.repositoryRoot(p.root))
			if p.log.started {
				a.loadLog(p)
			}
		},
	}
}

// repositoryName is how the review and the results name a repository of the plan.
func (t commitTarget) repositoryName(id string) string {
	if id == commitRepositoryID {
		return filepath.Base(t.root)
	}
	return id
}

// request is the request that plans a commit of the staged changes of the target with the
// message typed, pushed afterwards when push is set. A retry leaves the scope out: Core keeps
// the scope of the run it continues.
func (t commitTarget) request(push bool) core.WorkspaceCommitRequest {
	c := t.state
	return core.WorkspaceCommitRequest{
		Repositories:            []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: t.root}},
		Message:                 c.message(),
		Amend:                   c.amend,
		Author:                  c.authorText(),
		SignOff:                 c.signOff,
		NoVerify:                c.noVerify,
		Push:                    push,
		IncludeParentReferences: c.parents,
		PathScope:               t.scope,
	}
}

// commitRequest is t.request with the Version Control setting applied: while the setting hides
// the parent references option, every commit updates the parent repositories' references, as
// the option would when it is on.
func (a *App) commitRequest(t commitTarget, push bool) core.WorkspaceCommitRequest {
	request := t.request(push)
	if a.settings.HideParentReferences {
		request.IncludeParentReferences = true
	}
	return request
}

// authorText is the author typed in the commit options, without the spaces around it.
func (c *commitState) authorText() string { return strings.TrimSpace(c.author.Text()) }

// stagedCount is the number of changes that have something in the index.
func (g gitState) stagedCount() int { return countStaged(g.status.Changes) }

// countStaged is the number of changes that have something in the index.
func countStaged(changes []core.GitChange) int {
	n := 0
	for _, change := range changes {
		if change.Staged {
			n++
		}
	}
	return n
}

// canCommit reports that the commit buttons may start a commit: the active ChangeList has
// something staged and no other list does, there is a message, and no other commit work is
// under way or waiting for the user.
func (p *project) canCommit() bool {
	c := &p.commit
	return p.hasRepository() && p.listsReady() && c.idle() &&
		(p.activeStagedCount() > 0 || p.nestedStagedCount() > 0) && !p.otherStaged() && c.message() != ""
}

// stagingOp is one queued Git stage/unstage write for a repository root.
type stagingOp struct {
	root  string
	stage bool
	all   bool
	paths []string
	// ownStatusRoot is the project's alternate spelling of root, confirmed by the file menu.
	ownStatusRoot string
}

func (c *commitState) stagingActive() bool {
	return c.stagingRunning || len(c.stagingQueue) > 0
}

// idle reports that no commit or staging work is under way or waiting for the user: nothing
// runs, no review or dialog of the checks is open and the last run does not wait for a retry.
func (c *commitState) idle() bool {
	return !c.busy && !c.stagingActive() && c.review == nil && c.checks == nil && !c.retryable()
}

// retryable reports that the last run stopped part of the way and can be continued.
func (c *commitState) retryable() bool {
	return c.attempt != nil && !c.attempt.Succeeded && c.attempt.CanRetry
}

// openCommit opens the Commit tool window on its Changes tab and focuses the commit
// message field so the user can review changes and write a message.
func (a *App) openCommit() {
	a.showChanges()
	a.commitView.focus = true
	a.invalidator.Invalidate()
}

// commitPushOrOpen starts Commit and Push when the Commit tool window is already open on
// its Changes tab with a message; otherwise it opens the Commit tool window and focuses the
// message field instead of rejecting an unopened commit panel.
func (a *App) commitPushOrOpen(p *project, surface actionSurface) {
	if !a.chrome.isOpen(catalogIndex[itemCommit]) || a.layout.commitTab != commitTabChanges {
		a.performed("git.showChanges", surface)
		a.openCommit()
		return
	}
	if p.commit.message() == "" {
		a.performed("git.commitAndPush", surface)
		a.commitView.focus = true
		a.invalidator.Invalidate()
		a.notify(a.text.Commit.EnterMessage)
		return
	}
	a.startCommit(p, true, surface)
}

// startCommit plans a commit of the project's staged changes and runs it, through the review
// when the plan or a push asks for one. surface is where the user asked.
func (a *App) startCommit(p *project, push bool, surface actionSurface) {
	a.startCommitIn(p, p.projectCommit(), push, surface)
}

// startCommitIn is startCommit in the checkout of t.
func (a *App) startCommitIn(p *project, t commitTarget, push bool, surface actionSurface) {
	c := t.state
	if c.busy || c.stagingActive() || c.review != nil || c.checks != nil {
		return
	}
	action := "git.commit"
	if push {
		action = "git.commitAndPush"
	}
	a.performed(action, surface)
	// As in IDEA, Commit and Push commits first and then asks which repositories to push in
	// the Push Commits dialog. A kernel without that dialog pushes through the commit session,
	// whose plan the macOS client always shows before anything runs.
	_, dialog := a.workspacePusher()
	c.pushAfter = push && dialog
	request := a.commitRequest(t, push && !dialog)
	if request.Message == "" {
		c.pushAfter = false
		a.notify(a.text.Commit.EnterMessage)
		return
	}
	// The message is settled: an action still writing one would put it into the next commit.
	c.action.stop()
	if a.checkCommit(p, t, request, push && !dialog) {
		return
	}
	a.prepareCommit(p, t, request, push && !dialog)
}

// retryCommit plans the rest of the last run in the checkout of t and shows it for review.
func (a *App) retryCommit(p *project, t commitTarget) {
	c := t.state
	if c.busy || c.stagingActive() || !c.retryable() {
		return
	}
	a.performed("git.commitRetry", surfaceButton)
	previous := *c.attempt
	request := a.commitRequest(t, previous.Push)
	request.Message, request.Amend = previous.Message, previous.Amend
	request.Author, request.SignOff, request.NoVerify = previous.Author, previous.SignOff, previous.NoVerify
	request.Previous, request.PathScope = &previous, nil
	a.prepareCommit(p, t, request, true)
}

// prepareCommit asks the kernel for the plan of request. A plan that needs a confirmation,
// or a destination for a push, opens the review, and so does review; any other plan runs.
func (a *App) prepareCommit(p *project, t commitTarget, request core.WorkspaceCommitRequest, review bool) {
	c := t.state
	c.busy = true
	kernel := a.kernel
	request = p.withWorkspaceRepositories(t, request)
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		prep, err := kernel.WorkspaceCommitPrepare(ctx, request)
		return func(a *App) {
			c.busy = false
			if err != nil {
				c.pushAfter = false
				a.commitFailed(err)
				return
			}
			if review || prep.RequiresConfirmation || len(prep.PushTargetQuestions) > 0 {
				c.review = &commitReview{prep: prep, choices: map[string]core.PushTargetChoice{}}
				return
			}
			a.runCommit(p, t, prep.Session)
		}
	})
}

// confirmReview runs the plan the user confirmed. The plan is prepared again against the
// reviewed one, with the destinations picked: when the repositories moved in between, the
// new plan is shown instead of run.
func (a *App) confirmReview(p *project, t commitTarget) {
	c := t.state
	r := c.review
	if r == nil || c.busy || c.stagingActive() {
		return
	}
	if !r.answered() {
		a.notify(a.text.Commit.ChooseTarget)
		return
	}
	session := r.prep.Session
	request := a.commitRequest(t, session.Push)
	request.Message, request.Amend = session.Message, session.Amend
	request.Author, request.SignOff, request.NoVerify = session.Author, session.SignOff, session.NoVerify
	request.Reviewed = &session
	if session.IsRetry && c.attempt != nil {
		previous := *c.attempt
		request.Previous, request.PathScope = &previous, nil
	}
	if len(r.prep.PushTargetQuestions) > 0 {
		request.PushTargets = map[string]core.WorkspaceCommitPushTarget{}
		for _, q := range r.prep.PushTargetQuestions {
			request.PushTargets[q.RepositoryID] = q.Answer(r.choices[q.RepositoryID])
		}
	}
	c.busy = true
	kernel := a.kernel
	request = p.withWorkspaceRepositories(t, request)
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		prep, err := kernel.WorkspaceCommitPrepare(ctx, request)
		return func(a *App) {
			c.busy = false
			switch {
			case err != nil:
				c.review = nil
				a.commitFailed(err)
			case prep.ReviewChanged:
				c.review = &commitReview{prep: prep, choices: r.choices}
				a.notify(a.text.Commit.PlanChanged)
			case len(prep.PushTargetQuestions) > 0:
				c.review = &commitReview{prep: prep, choices: r.choices}
				a.notify(a.text.Commit.ChooseTarget)
			default:
				a.runCommit(p, t, prep.Session)
			}
		}
	})
}

// cancelReview closes the review of c without running anything.
func (a *App) cancelReview(c *commitState) {
	if c.busy {
		return
	}
	c.review, c.pushAfter = nil, false
}

// runCommit steps session until it finishes, then reads the checkout again and reports how
// the run ended. The steps run one after another in one background task: each is a commit or
// a push the kernel guards against the state the user reviewed.
func (a *App) runCommit(p *project, t commitTarget, session core.WorkspaceCommitSession) {
	c := t.state
	c.busy, c.review, c.attempt = true, nil, nil
	if t.console {
		a.showGitConsole(itemCommit)
	}
	kernel := a.kernel
	a.background(p, commitRunTimeout, func(ctx context.Context) func(*App) {
		// A push step may ask for credentials.
		ctx = a.gitAuthentication(ctx)
		var err error
		for !session.Finished {
			next, stepErr := kernel.WorkspaceCommitStep(ctx, session)
			if stepErr != nil {
				err = stepErr
				break
			}
			session = next
		}
		return func(a *App) {
			c.busy = false
			t.written(a)
			if err != nil {
				c.pushAfter = false
				a.commitFailed(err)
				return
			}
			a.commitFinished(c, session)
			if session.Succeeded && c.pushAfter {
				c.pushAfter = false
				a.pushCommitted(p, t, session)
			}
		}
	})
}

// pushCommitted opens the Push Commits dialog after Commit and Push on every repository the
// commit bound, with the ones it committed checked.
func (a *App) pushCommitted(p *project, t commitTarget, session core.WorkspaceCommitSession) {
	bindings := session.Repositories
	if len(bindings) == 0 {
		bindings = []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: t.root}}
	}
	names := make(map[string]string, len(bindings))
	for _, binding := range bindings {
		names[binding.ID] = t.repositoryName(binding.ID)
	}
	committed := map[string]bool{}
	for id, result := range session.Results {
		if result.Committed {
			committed[id] = true
		}
	}
	a.openWorkspacePush(p, bindings, names, committed, surfaceButton)
}

// commitFinished reports the end of a run. A run that succeeded clears the message, amend and
// the author; one that did not keeps its results, and a retry while it can continue.
func (a *App) commitFinished(c *commitState, session core.WorkspaceCommitSession) {
	switch {
	case session.Succeeded && session.Push:
		a.notifySuccess(a.text.Commit.Pushed)
	case session.Succeeded:
		a.notifySuccess(a.text.Commit.Done)
	default:
		a.notify(a.text.Commit.NeedsAttention)
		a.operationFailed("git_commit", incompleteRun(session))
	}
	if session.Succeeded {
		c.resetMessage()
		c.prefillTemplate()
		c.amend = false
		c.noVerify = false
		c.author.SetText("")
		c.attempt = nil
		return
	}
	c.attempt = &session
}

// incompleteRun is the error a run that stopped part of the way is logged with: the status
// and detail of the first repository that did not finish, in the order the plan ran them.
func incompleteRun(session core.WorkspaceCommitSession) error {
	for _, id := range session.OrderedIDs {
		result := session.Results[id]
		switch result.Status {
		case core.CommitCommitted, core.CommitCommittedAndPushed, core.CommitNotIncluded:
			continue
		}
		if result.Detail != "" {
			return fmt.Errorf("%s: %s", result.Status, result.Detail)
		}
		return errors.New(string(result.Status))
	}
	return errors.New("workspace commit did not succeed")
}

// dismissResults forgets the results of the last run of c.
func (a *App) dismissResults(c *commitState) {
	if c.busy {
		return
	}
	c.attempt, c.pushAfter = nil, false
}

// commitFailed reports a commit the kernel refused or could not run.
func (a *App) commitFailed(err error) {
	var e *core.Error
	if errors.As(err, &e) && e.Code == core.CodeGitCommitAuthorInvalid {
		a.notifyError(a.text.Commit.AuthorInvalid)
	} else {
		a.notifyError(a.text.Commit.Failed(err.Error()))
	}
	a.operationFailed("git_commit", err)
}

// The log event of a failure that leaves the user without what they asked for, or without a
// feature they rely on, and the level the kernel's event catalog declares for it. The window
// shows the failure: a notice, an error in the dialog or panel, or a failed state.
const (
	operationFailedEvent = "app.notification.operation_failed"
	operationFailedLevel = core.LevelError
)

// The log event of a failure of work the window runs on its own and falls back from: a stale
// or superseded answer, a decoration or preview it skips, cleanup after the work is done. It
// has the same fields as app.notification.operation_failed.
const (
	backgroundFailedEvent = "app.background.operation_failed"
	backgroundFailedLevel = core.LevelWarn
)

// operationFailed logs, on the window thread, an operation the user asked for or a feature
// they rely on that did not complete. Off the window thread, operationFailedIn logs it.
func (a *App) operationFailed(operation string, err error) {
	a.emit(operationFailedLevel, operationFailedEvent, operationFailedFields(operation, err))
}

// operationFailedIn logs the same failure from any goroutine, under the user action ctx
// belongs to: the settings window and other workers that never touch the window thread's
// state use it.
func (a *App) operationFailedIn(ctx context.Context, operation string, err error) {
	a.emitIn(ctx, operationFailedLevel, operationFailedEvent, operationFailedFields(operation, err))
}

// backgroundFailed logs, on the window thread, a failure of work the window runs on its own
// and falls back from.
func (a *App) backgroundFailed(operation string, err error) {
	a.emit(backgroundFailedLevel, backgroundFailedEvent, operationFailedFields(operation, err))
}

// backgroundFailedIn logs the same failure from any goroutine, under the user action ctx
// belongs to.
func (a *App) backgroundFailedIn(ctx context.Context, operation string, err error) {
	a.emitIn(ctx, backgroundFailedLevel, backgroundFailedEvent, operationFailedFields(operation, err))
}

// operationFailedFields are the fields of app.notification.operation_failed and
// app.background.operation_failed.
func operationFailedFields(operation string, err error) map[string]any {
	fields := core.LogErrorFields(err)
	fields["operation"] = operation
	return fields
}

// The log event of an operation the window refused before it ran, telling the user why: what
// it acts on is gone from the model or the file system, the answer it waited for is stale, or
// the action is not supported there. reason is a fixed token, never the notice or user input.
const (
	operationRejectedEvent = "app.notification.operation_rejected"
	operationRejectedLevel = core.LevelWarn
)

// operationRejected logs, on the window thread, an operation the window refused.
func (a *App) operationRejected(operation, reason string) {
	a.emit(operationRejectedLevel, operationRejectedEvent, operationRejectedFields(operation, reason))
}

// operationRejectedIn logs the same refusal from any goroutine, under the user action ctx
// belongs to.
func (a *App) operationRejectedIn(ctx context.Context, operation, reason string) {
	a.emitIn(ctx, operationRejectedLevel, operationRejectedEvent, operationRejectedFields(operation, reason))
}

// operationRejectedFields are the fields of app.notification.operation_rejected.
func operationRejectedFields(operation, reason string) map[string]any {
	return map[string]any{"operation": operation, "reason": reason}
}

// storedStateFailed logs, on the window thread, saved settings or window state that could not
// be read, which the window replaced with its defaults. stage names what was replaced. The
// error loses its path: the store's files are under the platform's application data folder.
func (a *App) storedStateFailed(stage string, err error) {
	a.emit(core.LevelWarn, "app.settings.decode_failed", storedStateFields(stage, err))
}

// storedStateFields are the fields of app.settings.decode_failed.
func storedStateFields(stage string, err error) map[string]any {
	fields := core.LogErrorFields(documentLogError(err))
	fields["stage"] = stage
	return fields
}

// stageChange stages or unstages one change, as a click on its checkbox asks: a change with
// nothing staged is staged, one that is partly staged gets the rest, and one that is fully
// staged is unstaged.
func (a *App) stageChange(p *project, change core.GitChange) {
	if p.commit.busy || !change.CanToggleStaging {
		return
	}
	stage := stagesChange(change)
	if stage {
		a.performed("git.stage", surfaceButton)
	} else {
		a.performed("git.unstage", surfaceButton)
	}
	a.writeStaging(p, stage, change.StagingPaths())
}

// stagesChange reports that a click on the checkbox of change stages it: a change that is
// staged and has nothing left in the worktree is unstaged instead.
func stagesChange(change core.GitChange) bool {
	return !change.Staged || change.Worktree
}

// allStaged reports that every one of the changes that can be staged is staged in full, and
// that there is one.
func allStaged(changes []core.GitChange) bool {
	found := false
	for _, change := range changes {
		if !change.CanToggleStaging {
			continue
		}
		if !change.Staged || change.Worktree {
			return false
		}
		found = true
	}
	return found
}

// stageAll stages every change of the active ChangeList, or unstages every staged one when
// everything is staged already, as the checkbox of the change list does. While only the
// default list exists that is every change of the repository.
func (a *App) stageAll(p *project, surface actionSurface) {
	if p.commit.busy || !p.listsReady() {
		return
	}
	if p.lists.inUse() {
		a.stageChanges(p, p.activeChanges(), surface)
		return
	}
	if allStaged(p.git.status.Changes) {
		a.unstageAll(p, surface)
		return
	}
	a.performed("git.stageAll", surface)
	a.enqueueStaging(p, stagingOp{
		root:  p.git.repositoryRoot(p.root),
		stage: true,
		all:   true,
	})
}

// stageChanges stages every one of changes, or unstages them all when they are all staged,
// as the checkbox of a ChangeList section does.
func (a *App) stageChanges(p *project, changes []core.GitChange, surface actionSurface) {
	if p.commit.busy || !p.listsReady() {
		return
	}
	changes, ok := a.normalizeGitChanges(p, p.git.repositoryRoot(p.root), changes)
	if !ok || len(changes) == 0 {
		return
	}
	if allStaged(changes) {
		if paths := stagedPaths(changes); len(paths) > 0 {
			a.performed("git.unstageAll", surface)
			a.writeStaging(p, false, paths)
		}
		return
	}
	var paths []string
	for _, change := range changes {
		if change.CanToggleStaging && stagesChange(change) {
			paths = append(paths, change.StagingPaths()...)
		}
	}
	if len(paths) == 0 {
		return
	}
	a.performed("git.stageAll", surface)
	a.writeStaging(p, true, paths)
}

// unstageAll unstages every staged change.
func (a *App) unstageAll(p *project, surface actionSurface) {
	if p.commit.busy {
		return
	}
	paths := stagedPaths(p.git.status.Changes)
	if len(paths) == 0 {
		return
	}
	a.performed("git.unstageAll", surface)
	a.writeStaging(p, false, paths)
}

// stagedPaths are the paths that unstage every staged one of the changes.
func stagedPaths(changes []core.GitChange) []string {
	var paths []string
	for _, change := range changes {
		if change.Staged && change.CanToggleStaging {
			paths = append(paths, change.StagingPaths()...)
		}
	}
	return paths
}

// writeStaging queues staging or unstaging paths with an immediate optimistic UI update.
func (a *App) writeStaging(p *project, stage bool, paths []string) {
	a.enqueueStaging(p, stagingOp{
		root:  p.git.repositoryRoot(p.root),
		stage: stage,
		paths: append([]string(nil), paths...),
	})
}

// enqueueStaging updates the displayed staging flags optimistically, coalesces consecutive
// same-direction writes on the same repository, and drains the queue serially before doing
// one Git status reload at the end.
func (a *App) enqueueStaging(p *project, op stagingOp) {
	p.applyOptimisticStaging(op)
	p.commit.files.invalidate()
	p.commit.stagingRevision++
	q := p.commit.stagingQueue
	if n := len(q); n > 0 && !op.all && !q[n-1].all && q[n-1].root == op.root &&
		q[n-1].ownStatusRoot == op.ownStatusRoot && q[n-1].stage == op.stage {
		q[n-1].paths = append(q[n-1].paths, op.paths...)
		p.commit.stagingQueue = q
	} else {
		p.commit.stagingQueue = append(q, op)
	}
	if !p.commit.stagingRunning {
		a.drainStaging(p)
	}
	a.refreshFileGitMenuIfOpen(p)
}

// drainStaging runs the next queued staging operation in the background. When the queue
// finishes draining, it reloads Git status once to reconcile with the repository.
func (a *App) drainStaging(p *project) {
	if p.commit.stagingRunning || len(p.commit.stagingQueue) == 0 {
		return
	}
	op := p.commit.stagingQueue[0]
	p.commit.stagingQueue = p.commit.stagingQueue[1:]
	p.commit.stagingRunning = true
	p.commit.stagingCurrent = &op
	kernel := a.kernel
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		var err error
		switch {
		case op.all:
			err = kernel.GitStageAll(ctx, op.root)
		case op.stage:
			err = kernel.GitStage(ctx, op.root, op.paths)
		default:
			err = kernel.GitUnstage(ctx, op.root, op.paths)
		}
		return func(a *App) {
			p.commit.stagingRunning = false
			p.commit.stagingCurrent = nil
			p.commit.stagingRevision++
			if err != nil {
				a.stagingFailed(op.stage, err)
			}
			if len(p.commit.stagingQueue) > 0 {
				a.drainStaging(p)
				a.refreshFileGitMenuIfOpen(p)
				return
			}
			a.reloadGit(p)
			a.refreshFileGitMenuIfOpen(p)
		}
	})
}

// applyOptimisticStaging updates in-memory Staged/Worktree flags for op so checkboxes
// respond immediately while the background Git write runs.
func (p *project) applyOptimisticStaging(op stagingOp) {
	if root := p.git.repositoryRoot(p.root); p.git.isRepository() && (root == op.root || root == op.ownStatusRoot) {
		applyStagingToChanges(p.git.status.Changes, op)
	}
	for i := range p.nested.repos {
		if p.nested.repos[i].root == op.root {
			applyStagingToChanges(p.nested.repos[i].changes, op)
		}
	}
	if p.workspaceMode() && p.nested.grouped {
		allWorkspaceStaged := len(p.nested.groups.Groups) > 0
		for i := range p.nested.groups.Groups {
			g := &p.nested.groups.Groups[i]
			g.AllStaged = allStaged(p.changesOf(g.ID))
			if !g.AllStaged {
				allWorkspaceStaged = false
			}
		}
		p.nested.groups.AllStaged = allWorkspaceStaged
	}
}

// reapplyPendingStaging re-applies any in-flight or queued staging ops onto p.git.status
// after an intervening status read so optimistic checkboxes do not flicker back before
// the staging queue finishes.
func (p *project) reapplyPendingStaging() {
	if p.commit.stagingCurrent != nil {
		p.applyOptimisticStaging(*p.commit.stagingCurrent)
	}
	for _, op := range p.commit.stagingQueue {
		p.applyOptimisticStaging(op)
	}
}

func (p *project) pendingGitStaging() []core.GitPendingStaging {
	count := len(p.commit.stagingQueue)
	if p.commit.stagingCurrent != nil {
		count++
	}
	if count == 0 {
		return nil
	}
	pending := make([]core.GitPendingStaging, 0, count)
	appendOp := func(op stagingOp) {
		entry := core.GitPendingStaging{
			Root:  op.root,
			Stage: op.stage,
			All:   op.all,
		}
		if !op.all {
			entry.Paths = append([]string(nil), op.paths...)
		}
		pending = append(pending, entry)
	}
	if p.commit.stagingCurrent != nil {
		appendOp(*p.commit.stagingCurrent)
	}
	for _, op := range p.commit.stagingQueue {
		appendOp(op)
	}
	return pending
}

func applyStagingToChanges(changes []core.GitChange, op stagingOp) {
	var pathSet map[string]struct{}
	if !op.all {
		pathSet = make(map[string]struct{}, len(op.paths))
		for _, path := range op.paths {
			pathSet[path] = struct{}{}
		}
	}
	for i := range changes {
		c := &changes[i]
		if !c.CanToggleStaging {
			continue
		}
		if !op.all {
			matched := false
			for _, sp := range c.StagingPaths() {
				if _, ok := pathSet[sp]; ok {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		c.Staged = op.stage
		c.Worktree = !op.stage
	}
}

// stagingFailed tells the user that staging or unstaging failed and logs it.
func (a *App) stagingFailed(stage bool, err error) {
	if stage {
		a.notifyError(a.text.Commit.StageFailed(err.Error()))
		a.operationFailed("git_stage", err)
		return
	}
	a.notifyError(a.text.Commit.UnstageFailed(err.Error()))
	a.operationFailed("git_unstage", err)
}

// refreshChanges reads the project's status again and re-discovers workspace repositories.
func (a *App) refreshChanges(p *project) {
	a.performed("git.refreshChanges", surfaceButton)
	p.nested.invalidateDiscovery()
	a.reloadGit(p)
}

// setMessage replaces the commit message with value and puts the cursor after it.
func (c *commitState) setMessage(value string) {
	c.editor = text.NewEditor(value)
	c.messageField = ui.Field{}
	c.messageField.Bind(c.editor)
}
