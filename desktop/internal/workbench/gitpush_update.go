package workbench

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file updates a branch whose push the remote refused because it has commits the branch
// lacks, then pushes it again (#2759). Core classifies the refusal (pushRejection), decides
// whether to ask first and which strategies to offer (git.updatePlan, stage pushRejected), and
// fetches, merges or rebases and pushes (git.write pushUpdate). This file sequences those calls
// and keeps the confirm dialog and the push that waits for the conflicts of its update.

// pushUpdateKernel plans and runs the update of a rejected push; a kernel without it reports
// the rejection only.
type pushUpdateKernel interface {
	GitPushUpdatePlanOf(ctx context.Context, preflight core.GitPullPreflight, checkedOut, keepLocalCommits, autoUpdate bool) (core.GitPushUpdatePlan, error)
	GitPushUpdate(ctx context.Context, root string, request core.GitPushUpdateRequest) (core.GitPushUpdateResult, error)
}

// rejectedPush is a push the remote refused for lacking its new commits, and what pushing it
// again needs.
type rejectedPush struct {
	// root is the repository, branch the local branch and upstream the remote branch it pushes
	// to, as "remote/branch".
	root, branch, upstream string
	tags                   core.GitPushTags
	target                 core.PushTargetChoice
	// checkedOut says branch is the one checked out; only it can be updated in place.
	checkedOut bool
	// keepLocalCommits is set when another repository records the local commits, as a parent
	// repository records a submodule, so they may be merged but not rebased.
	keepLocalCommits bool
	// checkSubmodules has Git refuse the push while a recorded submodule commit is on no remote.
	checkSubmodules bool
	// noVerify skips Git hooks (--no-verify) when pushing after the update.
	noVerify bool
	// after runs once the branch is pushed, and review reopens the push the update came from
	// after it failed; either may be nil.
	after, review func(a *App)
}

// pushUpdateState is the confirm dialog of a rejected push and the push that waits for the
// conflicts of its update.
type pushUpdateState struct {
	// push and plan are what the confirm dialog (syncDialogPushRejected) asks about.
	push rejectedPush
	plan core.GitPushUpdatePlan
	// waiting is an update that stopped on conflicts. Continuing its merge or rebase in Lithe to
	// the end pushes it; aborting the operation, or finishing it outside Lithe, drops it.
	waiting *waitingPush
}

// waitingPush is a rejected push whose update stopped on conflicts.
type waitingPush struct {
	push     rejectedPush
	strategy core.GitPullStrategy
}

// updateRejectedPush asks Core how to update the branch of push, then opens the confirm dialog
// or updates and pushes at once, as the user's preference and the repository allow.
func (a *App) updateRejectedPush(p *project, push rejectedPush) {
	if _, ok := a.kernel.(pushUpdateKernel); !ok {
		return
	}
	auto := a.settings.AutoUpdateRejectedPush
	policy := a.branchProtectionPolicy(p, push.root)
	check := a.branchProtectionChecker()
	lang := a.language()
	run := a.runSyncAt(p, push.root, "git_push_update", pushUpdateLabel(lang, push.branch), nil,
		func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
			updater, ok := kernel.(pushUpdateKernel)
			if !ok {
				return nil, errors.New("push update is not available")
			}
			preflight, err := kernel.GitPullPreflight(ctx, root)
			if err != nil {
				return nil, err
			}
			plan, err := updater.GitPushUpdatePlanOf(ctx, preflight, push.checkedOut, push.keepLocalCommits, auto)
			switch {
			case err != nil:
				return nil, err
			case plan.Blocked:
				return func(a *App) {
					a.notifyError(i18n.SharedFormat(a.language(), "desktop.pushUpdate.notCheckedOut", map[string]string{"branch": push.branch}))
				}, nil
			case plan.Ask:
				return func(a *App) {
					s := &p.log.sync
					s.ask(func() {
						s.dialog, s.pushUpdate.push, s.pushUpdate.plan = syncDialogPushRejected, push, plan
					})
				}, nil
			}
			return pushUpdateWork(ctx, p, updater, push, plan.DefaultStrategy, false, check, policy)
		})
	a.followPushUpdate(run, push)
}

// followPushUpdate reports the outcome of run, the update of push, to the Push dialog; a nil run
// is an update of the same branch that was already running, so this push was not sent.
func (a *App) followPushUpdate(run *syncRun, push rejectedPush) {
	if run == nil {
		a.reportPushUpdateFailure(push, i18n.Shared(a.language(), "desktop.pushUpdate.syncBusy"))
		return
	}
	run.done = pushUpdateFailed(push)
}

// confirmPushUpdate updates and pushes the branch of the confirm dialog with strategy. Local
// changes Git stashes around the update are also kept in local history first.
func (a *App) confirmPushUpdate(p *project, strategy core.GitPullStrategy) {
	s := &p.log.sync
	if s.dialog != syncDialogPushRejected || a.pushUpdating(p, s.pushUpdate.push) {
		return
	}
	push, autoStash := s.pushUpdate.push, s.pushUpdate.plan.AutoStash
	policy := a.branchProtectionPolicy(p, push.root)
	check := a.branchProtectionChecker()
	s.closeDialog()
	a.performed("git.pushUpdate", surfaceButton)
	var snapshot historySnapshot
	if autoStash {
		snapshot = a.prepareHistorySnapshot(p)
	}
	run := a.runSyncAt(p, push.root, "git_push_update", pushUpdateLabel(a.language(), push.branch), nil,
		func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
			updater, ok := kernel.(pushUpdateKernel)
			if !ok {
				return nil, errors.New("push update is not available")
			}
			if autoStash {
				snapshot.take(ctx, "beforeVcsUpdate", nil, &core.HistorySnapshotVcs{RepositoryRoot: root, WorkingChanges: true})
			}
			return pushUpdateWork(ctx, p, updater, push, strategy, autoStash, check, policy)
		})
	a.followPushUpdate(run, push)
}

// pushUpdateWork updates and pushes the branch of push and says what the window does next: report
// the push, wait for the conflicts the update stopped on, or report conflicts it left outside any
// operation.
func pushUpdateWork(ctx context.Context, p *project, updater pushUpdateKernel, push rejectedPush, strategy core.GitPullStrategy, autoStash bool, check branchProtectionCheckFunc, policy branchProtectionPolicy) (func(*App), error) {
	rules, err := resolveBranchProtectionRules(ctx, check, policy)
	if err != nil {
		return nil, err
	}
	result, err := updater.GitPushUpdate(core.WithBranchProtectionRules(ctx, rules), push.root, core.GitPushUpdateRequest{
		Branch: push.branch, Strategy: strategy, AutoStash: autoStash, Tags: push.tags, Target: push.target,
		KeepLocalCommits: push.keepLocalCommits, CheckSubmodules: push.checkSubmodules, NoVerify: push.noVerify,
	})
	if err != nil {
		return nil, err
	}
	if result.Conflicts {
		return func(a *App) { a.pushUpdateStopped(p, push, strategy, result.Operation) }, nil
	}
	if result.Unresolved {
		return func(a *App) { a.pushUpdateUnresolved(push, result.StashReference) }, nil
	}
	return func(a *App) {
		a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.pushUpdate.pushed", map[string]string{"branch": push.branch}))
		if push.after != nil {
			push.after(a)
		}
	}, nil
}

// pushUpdateFailed reports an update or push that failed, with the action that reviews the push
// again. A cancelled one and a refused sign-in are reported by runSyncAt.
func pushUpdateFailed(push rejectedPush) func(a *App, err error) {
	return func(a *App, err error) {
		if err == nil || errors.Is(err, context.Canceled) || core.IsAuthenticationFailure(err) {
			return
		}
		lang := a.language()
		title := i18n.SharedFormat(lang, "desktop.gitReview.operationFailed", map[string]string{"reason": pushFailureReason(lang, err)})
		a.reportPushUpdateFailure(push, title)
	}
}

func (a *App) reportPushUpdateFailure(push rejectedPush, title string) {
	if push.review == nil {
		a.notifyError(title)
		return
	}
	a.notifyOperationAction(title, "", i18n.Shared(a.language(), "desktop.gitReview.pushReviewAction"), push.review)
}

// pushUpdateStopped keeps push waiting for the conflicts its update stopped on, and opens them:
// the operation banner, whose continue then pushes, and the conflict dialog.
func (a *App) pushUpdateStopped(p *project, push rejectedPush, strategy core.GitPullStrategy, operation core.GitOperation) {
	p.log.sync.pushUpdate.waiting = &waitingPush{push: push, strategy: strategy}
	h := &p.gitHistory
	if push.root != p.git.repositoryRoot(p.root) {
		h.operationRoot = push.root
	}
	h.operation = operation
	a.notify(i18n.Shared(a.language(), "desktop.pushUpdate.conflicts"))
	a.showChanges()
	a.showGitConflicts(p)
	a.loadGitOperation(p)
}

// pushUpdateUnresolved reports an update that left paths unmerged outside any merge or rebase,
// for example uncommitted changes Git could not restore cleanly after the update, so nothing was
// pushed, and shows the changes to resolve. No push waits: without an operation there is nothing
// to continue, so the notice offers the review that pushes again.
func (a *App) pushUpdateUnresolved(push rejectedPush, stash string) {
	lang := a.language()
	text := i18n.SharedFormat(lang, "desktop.pushUpdate.unresolved", map[string]string{"branch": push.branch})
	if stash != "" {
		text = i18n.SharedFormat(lang, "desktop.pushUpdate.unresolvedStash", map[string]string{"branch": push.branch, "stash": stash})
	}
	if push.review != nil {
		a.notifyAction(text, ui.ToastWarning, i18n.Shared(lang, "desktop.gitReview.pushReviewAction"), push.review)
	} else {
		a.notify(text)
	}
	a.showChanges()
}

// waitingPushAt is the push waiting for the conflicts of the operation in root, nil when none.
func (p *project) waitingPushAt(root string) *waitingPush {
	if w := p.log.sync.pushUpdate.waiting; w != nil && w.push.root == root {
		return w
	}
	return nil
}

// resumeWaitingPush pushes the branch whose update waited for conflicts once the user continued
// its operation to the end. The branch already contains the fetched commits, so Core only pushes
// unless the remote moved again.
func (a *App) resumeWaitingPush(p *project, waiting *waitingPush) {
	p.log.sync.pushUpdate.waiting = nil
	updater, ok := a.kernel.(pushUpdateKernel)
	if !ok {
		return
	}
	push := waiting.push
	policy := a.branchProtectionPolicy(p, push.root)
	check := a.branchProtectionChecker()
	run := a.runSyncAt(p, push.root, "git_push_update", pushUpdateLabel(a.language(), push.branch), nil,
		func(ctx context.Context, _ Kernel, _ string) (func(*App), error) {
			return pushUpdateWork(ctx, p, updater, push, waiting.strategy, false, check, policy)
		})
	a.followPushUpdate(run, push)
}

// setAutoUpdateRejectedPush stores the Git switch that updates a rejected push without asking.
func (a *App) setAutoUpdateRejectedPush(auto bool) {
	if a.settings.AutoUpdateRejectedPush == auto {
		return
	}
	a.settings.AutoUpdateRejectedPush = auto
	a.saveSettings()
}

// pushUpdating reports whether the update of push already runs.
func (a *App) pushUpdating(p *project, push rejectedPush) bool {
	return p.log.sync.find(push.root, "git_push_update", pushUpdateLabel(a.language(), push.branch)) != nil
}

// pushUpdateLabel is the status line of an update before a push of branch.
func pushUpdateLabel(lang i18n.Language, branch string) string {
	return i18n.SharedFormat(lang, "desktop.pushUpdate.updating", map[string]string{"branch": branch})
}

// pushFailureReason words why a push failed: a refusal Core classified in the user's language,
// with the remote's own words when it gave some, and Git's first line otherwise.
func pushFailureReason(lang i18n.Language, err error) string {
	if violation, ok := core.BranchProtectionOf(err); ok {
		return branchProtectionViolationMessage(lang, violation)
	}
	rejection, ok := core.PushRejectionOf(err)
	if !ok {
		return syncReason(err)
	}
	switch rejection.Reason {
	case core.GitPushRejectedFetchFirst, core.GitPushRejectedNonFastForward:
		return i18n.Shared(lang, "desktop.pushRejected.behind")
	case core.GitPushRejectedStaleInfo:
		return i18n.Shared(lang, "desktop.pushRejected.staleInfo")
	}
	if rejection.Detail != "" {
		// The remote's words, such as a hook's, are shown as it wrote them.
		return i18n.SharedFormat(lang, "desktop.pushRejected.refusedBecause", map[string]string{"detail": rejection.Detail})
	}
	return i18n.Shared(lang, "desktop.pushRejected.refused")
}

// updatableRejection reports that err is a push refusal an update can get past.
func updatableRejection(err error) bool {
	rejection, ok := core.PushRejectionOf(err)
	return ok && rejection.Updatable
}
