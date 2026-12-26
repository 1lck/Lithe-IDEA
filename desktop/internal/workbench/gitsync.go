package workbench

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// The menu of the log tab fetches the remotes and updates the checked out branch. Both talk
// to a remote, so they can take long: they run in the background with a status line and a
// Cancel button, and their failures are worded for the user (a refused sign-in says what
// to set up). Core runs Git and decides how histories combine; this file sequences the
// calls and keeps the dialogs' state.

// syncTimeout bounds one fetch or update, with its network wait.
const syncTimeout = 10 * time.Minute

// syncDialog says which dialog of the log tab's sync operations is open.
type syncDialog int

const (
	syncDialogNone syncDialog = iota
	// syncDialogFetch asks for the options of one fetch.
	syncDialogFetch
	// syncDialogDiverged asks how to combine a diverged branch with its upstream.
	syncDialogDiverged
	// syncDialogPull asks which remote branch to pull into which repository, and how.
	syncDialogPull
	// syncDialogPushRejected asks how to update a branch whose push was rejected before pushing
	// it again (gitpush_update.go).
	syncDialogPushRejected
)

// The choices of the fetch dialog's two selects, in the order of syncSubmoduleChoices and
// syncTagChoices.
var (
	syncSubmoduleChoices = []core.GitFetchSubmodules{core.GitFetchSubmodulesInherit, core.GitFetchSubmodulesNo, core.GitFetchSubmodulesOnDemand, core.GitFetchSubmodulesYes}
	syncTagChoices       = []core.GitFetchTags{core.GitFetchTagsInherit, core.GitFetchTagsAll, core.GitFetchTagsNone, core.GitFetchTagsPrune}
)

// syncState is what the log tab of a project knows about its fetch, update, pull and push
// operations.
type syncState struct {
	dialog syncDialog
	// runs are the operations running now, oldest first. Several may run at once: Core queues
	// the ones that change the same Git state and lets the others run side by side, so the
	// window only refuses a second copy of an operation that is already running.
	runs []*syncRun
	// started counts the operations started, numbering each run.
	started int
	// questions are the dialogs of ended operations waiting for the open one to close (ask).
	questions []func()

	// The fetch dialog: one remote instead of all, whether stale tracking branches stay,
	// and the picked submodule and tag policies.
	onlyRemote bool
	remote     ui.Field
	keepStale  bool
	submodules int
	tags       int

	// The dialog shows what the repository's Git configuration selects, read when it opens.
	// settingsGen identifies the read, so a stale answer cannot overwrite a later dialog.
	settingsGen     int
	settingsLoading bool
	settingsNote    string
	tagBehavior     string
	// fetchPlanErr holds Core git.fetchPlan validation failure text while the Fetch Options
	// dialog stays open so the user can fix invalid remote names or incompatible options.
	fetchPlanErr string

	// The diverged dialog owns the facts and tips of the update it asks about.
	branchUpdateQuestion

	// pull is the Pull dialog, which reads its choices when it opens (gitpull.go).
	pull pullState

	// pushUpdate is the update of a rejected push (gitpush_update.go).
	pushUpdate pushUpdateState
}

// syncRun is one sync operation running in the background. Its fields change on the window
// thread only.
type syncRun struct {
	// id numbers it among the project's runs, for the Background Tasks list.
	id int
	// root is the repository it works in and operation the kind of work; with label, which
	// names its target, they identify it, so the same request is not started twice.
	root      string
	operation string
	// label words it, and cancel stops it.
	label  string
	cancel context.CancelFunc

	// progress is the latest Git phase as the window thread saw it; relay carries it from the
	// goroutine that runs Core, coalescing bursts.
	progress    core.GitProgress
	hasProgress bool
	relay       *syncProgressRelay

	// done, when set, is called once on the window thread with the outcome, for a dialog that
	// follows it (the Push dialog).
	done func(a *App, err error)
}

// active reports whether any sync operation runs.
func (s *syncState) active() bool {
	return len(s.runs) > 0
}

// running reports whether an operation of kind operation runs in the repository at root.
func (s *syncState) running(root, operation string) bool {
	return slices.ContainsFunc(s.runs, func(r *syncRun) bool { return r.root == root && r.operation == operation })
}

// find is the running operation that does what operation and label say in root, nil when none.
func (s *syncState) find(root, operation, label string) *syncRun {
	for _, r := range s.runs {
		if r.root == root && r.operation == operation && r.label == label {
			return r
		}
	}
	return nil
}

// last is the newest running operation of kind operation in root, nil when none.
func (s *syncState) last(root, operation string) *syncRun {
	for _, r := range slices.Backward(s.runs) {
		if r.root == root && r.operation == operation {
			return r
		}
	}
	return nil
}

// syncPulling reports whether source is already being pulled into the repository at root.
func (a *App) syncPulling(p *project, root, source string) bool {
	return p.log.sync.find(root, "git_pull", a.text.Sync.Updating(source)) != nil
}

// syncUpdating reports whether branch of the repository at root is being brought up to its
// upstream, so its Update item waits for that run.
func (a *App) syncUpdating(p *project, root, branch string) bool {
	return p.log.sync.find(root, "git_update_branch", a.text.Sync.Updating(branch)) != nil
}

// fetching reports whether a fetch runs in the repository the log walks, so another one waits
// for it instead of fetching the same remotes again.
func (p *project) fetching() bool {
	return p.log.sync.running(p.logRepositoryRoot(), "git_fetch")
}

// finish forgets run once it ended and releases its context.
func (s *syncState) finish(run *syncRun) {
	run.cancel()
	s.runs = slices.DeleteFunc(s.runs, func(r *syncRun) bool { return r == run })
}

// syncProgressRelay hands the newest Git phase from Core's request goroutine to the UI
// thread. Git prints many lines per second; only the latest one is worth a redraw.
type syncProgressRelay struct {
	mu      sync.Mutex
	pending bool
	latest  core.GitProgress
}

// postSyncProgress queues the newest phase of run for the UI thread. It never blocks on the
// UI thread, as Core requires of an event observer.
func (a *App) postSyncProgress(p *project, run *syncRun, progress core.GitProgress) {
	relay := run.relay
	relay.mu.Lock()
	relay.latest = progress
	if relay.pending {
		relay.mu.Unlock()
		return
	}
	relay.pending = true
	relay.mu.Unlock()
	a.post(func(a *App) {
		relay.mu.Lock()
		latest := relay.latest
		relay.pending = false
		relay.mu.Unlock()
		if a.project == p && slices.Contains(p.log.sync.runs, run) {
			run.progress, run.hasProgress = latest, true
		}
	})
}

// fetchReady reports whether the fetch dialog has loaded repository defaults and, when targeting
// one remote, holds a non-blank remote name.
func (s *syncState) fetchReady() bool {
	return !s.settingsLoading && (!s.onlyRemote || strings.TrimSpace(s.remote.Text()) != "")
}

// ask opens the question an operation ended with. Operations end while the user may be filling in
// another dialog, which must not turn into the question under the pointer, so the question waits
// until that dialog closes.
func (s *syncState) ask(open func()) {
	if s.dialog != syncDialogNone {
		s.questions = append(s.questions, open)
		return
	}
	open()
}

// closeDialog dismisses the active sync dialog, clears transient Fetch Options validation errors,
// and opens the next question waiting for it (ask).
func (s *syncState) closeDialog() {
	s.dialog = syncDialogNone
	s.fetchPlanErr = ""
	if len(s.questions) > 0 {
		next := s.questions[0]
		s.questions = s.questions[1:]
		next()
	}
}

// fetchOptions are the options the fetch dialog describes.
func (s *syncState) fetchOptions() core.GitFetchOptions {
	options := core.DefaultGitFetchOptions()
	if s.onlyRemote {
		remote := strings.TrimSpace(s.remote.Text())
		options.Remote = &remote
	}
	options.Prune = !s.keepStale
	options.Submodules = syncSubmoduleChoices[s.submodules]
	options.Tags = syncTagChoices[s.tags]
	return options
}

// startSync adds a run of operation in root to the running ones, with the context its Cancel
// button ends. It returns no run when the same operation already runs.
func (a *App) startSync(p *project, root, operation, label string) (context.Context, *syncRun) {
	s := &p.log.sync
	if s.find(root, operation, label) != nil {
		return nil, nil
	}
	op, cancel := context.WithCancel(p.ctx)
	s.started++
	run := &syncRun{id: s.started, root: root, operation: operation, label: label, cancel: cancel, relay: &syncProgressRelay{}}
	s.runs = append(s.runs, run)
	a.autoFetchSyncStarted(p)
	return op, run
}

// syncWork returns the UI action to run after a successful background operation.
type syncWork func(ctx context.Context, kernel Kernel, root string) (func(*App), error)

// runSync runs work against the repository the log walks, see runSyncAt.
func (a *App) runSync(p *project, operation, label string, failed func(reason string) string,
	work syncWork) *syncRun {
	return a.runSyncAt(p, p.logRepositoryRoot(), operation, label, failed, work)
}

// runSyncAt runs work against the repository at root in the background, with a status line
// and Cancel button of its own. work returns what to do on the UI thread once it succeeded.
// The status and the log are read again afterwards whatever the outcome, since a failed fetch
// may have moved some references. The Pull dialog names its own repository, which may not be
// the one the log walks.
//
// It returns the started operation, whose done hook the caller may set, or nil when the same
// operation already runs. It does not wait for other operations: Core queues the ones that
// change the same Git state.
func (a *App) runSyncAt(p *project, root, operation, label string, failed func(reason string) string,
	work syncWork) *syncRun {
	op, run := a.startSync(p, root, operation, label)
	if run == nil {
		return nil
	}
	kernel := a.kernel
	background := a.backgroundHostWrite
	if operation == "git_fetch" {
		// A fetch moves references only, so nothing that watches the open files waits for it.
		background = a.background
	}
	background(p, syncTimeout, func(ctx context.Context) func(*App) {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		defer context.AfterFunc(op, stop)()
		ctx = core.WithGitProgress(ctx, func(progress core.GitProgress) { a.postSyncProgress(p, run, progress) })
		// Every sync is one the user started, so its transfer may ask for credentials.
		done, err := work(a.gitAuthentication(ctx), kernel, root)
		readCtx, readCancel := context.WithTimeout(p.ctx, gitTimeout)
		defer readCancel()
		generation := p.gitStatusGeneration.Add(1)
		status, statusErr := kernel.GitStatus(core.WithQueryCategory(core.AutomaticRefresh(readCtx), core.GitQueryReload), p.root)
		nextState := a.newGitState(readCtx, p.root, p.remote != nil, status, statusErr)
		return func(a *App) {
			p.log.sync.finish(run)
			if statusErr == nil && a.setGit(p, nextState, generation) {
				a.gitStatusPublished(p)
			}
			if p.log.started {
				a.loadLog(p)
			}
			if hook := run.done; hook != nil {
				run.done = nil
				hook(a, err)
			}
			a.autoFetchSyncEnded(p, err)
			switch {
			case err == nil:
				if done != nil {
					done(a)
				}
			case errors.Is(err, context.Canceled):
				a.notifyInfo(a.text.Sync.Cancelled)
			case core.IsAuthenticationFailure(err):
				a.notifyError(a.text.Sync.AuthFailed(syncReason(err)))
				a.operationFailed(operation, err)
			default:
				if failed != nil {
					a.notifyError(failed(syncReason(err)))
				}
				a.operationFailed(operation, err)
			}
		}
	})
	return run
}

// syncReason is the line of err to show: Git's own first line when Core gave one.
func syncReason(err error) string {
	var e *core.Error
	if errors.As(err, &e) && e.Message != "" {
		return e.Message
	}
	return err.Error()
}

// cancelSync stops run if it still runs.
func (a *App) cancelSync(p *project, run *syncRun) {
	if slices.Contains(p.log.sync.runs, run) && run.cancel != nil {
		run.cancel()
	}
}

// fetchAll fetches every remote of the repository the log walks with Core's default options.
func (a *App) fetchAll(p *project, surface actionSurface) {
	a.fetchAllAt(p, p.logRepositoryRoot(), surface)
}

// fetchAllAt fetches every remote of the repository at root with Core's default options.
// surface is where the user asked.
func (a *App) fetchAllAt(p *project, root string, surface actionSurface) {
	if p.log.sync.running(root, "git_fetch") {
		return
	}
	a.performed("git.fetch", surface)
	a.runSyncAt(p, root, "git_fetch", a.text.Sync.Fetching(), a.text.Sync.FetchFailed,
		func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
			return func(a *App) { a.notifySuccess(a.text.Sync.Fetched) }, kernel.GitFetch(ctx, root, nil)
		})
}

// openFetchOptions opens the dialog that fetches with chosen options. It shows the choices
// the repository's Git configuration selects, read in the background without writing
// anything; until that answer arrives the dialog cannot fetch, so no stale default is sent.
func (a *App) openFetchOptions(p *project) {
	s := &p.log.sync
	s.dialog = syncDialogFetch
	s.onlyRemote, s.keepStale, s.submodules, s.tags = false, false, 0, 0
	s.remote.SetText("")
	s.settingsGen++
	gen := s.settingsGen
	s.settingsLoading, s.settingsNote, s.tagBehavior, s.fetchPlanErr = true, "", "", ""
	kernel, root := a.kernel, p.logRepositoryRoot()
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		settings, err := kernel.GitFetchSettingsOf(ctx, root)
		return func(a *App) {
			s := &p.log.sync
			if s.dialog != syncDialogFetch || s.settingsGen != gen {
				return
			}
			s.settingsLoading = false
			switch {
			case err != nil:
				// log-exempt: 用户取消：项目关闭后取消获取默认配置读取。
				if p.ctx != nil && p.ctx.Err() != nil && errors.Is(err, context.Canceled) {
					return
				}
				a.backgroundFailed("git_fetch_settings", err)
				s.keepStale = false
				s.settingsNote = a.text.Sync.SettingsFailed(syncReason(err))
			default:
				a.applyFetchSettings(s, settings)
			}
		}
	})
}

// applyFetchSettings fills the open fetch dialog with the choices Core resolved.
func (a *App) applyFetchSettings(s *syncState, settings core.GitFetchSettings) {
	t := a.text.Sync
	if settings.Invalid {
		s.settingsNote = t.SettingsInvalid(settings.Problem)
	}
	options := settings.Options
	if options.Remote != nil {
		s.onlyRemote = true
		s.remote.SetText(*options.Remote)
	}
	s.keepStale = !options.Prune
	if i := slices.Index(syncSubmoduleChoices, options.Submodules); i >= 0 {
		s.submodules = i
	}
	if i := slices.Index(syncTagChoices, options.Tags); i >= 0 {
		s.tags = i
	}
	if settings.TagBehavior != "" {
		s.tagBehavior = t.TagBehavior(settings.TagBehavior)
	}
}

// validateFetchOptions validates the dialog's explicit fetch choices through Core's
// git.fetchPlan without inspecting a repository, so malformed remote names or
// incompatible prune/tag combinations fail before closing the dialog or running Git.
func (a *App) validateFetchOptions(p *project, options core.GitFetchOptions) (core.GitFetchPlan, error) {
	parent := context.Background()
	if p != nil && p.ctx != nil {
		parent = p.ctx
	}
	ctx, cancel := context.WithTimeout(a.operationContext(parent), kernelCallTimeout)
	defer cancel()
	return a.kernel.GitFetchPlan(ctx, options, "")
}

// submitFetchOptions validates and fetches with the options of the open dialog.
func (a *App) submitFetchOptions(p *project) {
	if p == nil {
		return
	}
	s := &p.log.sync
	if s.dialog != syncDialogFetch || !s.fetchReady() || p.fetching() {
		return
	}
	options := s.fetchOptions()
	a.performed("git.fetch.options", surfaceButton)
	plan, err := a.validateFetchOptions(p, options)
	if err != nil {
		// log-exempt: 用户取消：项目关闭后取消获取选项校验。
		if p.ctx != nil && p.ctx.Err() != nil && errors.Is(err, context.Canceled) {
			return
		}
		var coreErr *core.Error
		if errors.As(err, &coreErr) && coreErr.Code == core.CodeInvalidRequest {
			a.operationRejected("git_fetch_plan", "invalid_options")
		} else {
			a.operationFailed("git_fetch_plan", err)
		}
		s.fetchPlanErr = a.text.Sync.FetchFailed(syncReason(err))
		a.invalidator.Invalidate()
		return
	}
	s.closeDialog()
	a.runSync(p, "git_fetch", a.text.Sync.Fetching(), a.text.Sync.FetchFailed,
		func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
			repoPlan, err := kernel.GitFetchPlan(ctx, plan.Options, root)
			if err != nil {
				return nil, err
			}
			return func(a *App) { a.notifySuccess(a.text.Sync.Fetched) }, kernel.GitFetch(ctx, root, &repoPlan.Options)
		})
}

// currentUpdateBranchName returns the checked-out branch name for updateCurrentBranch and the
// git.updateBranch command, returning empty when no repository is open or HEAD is detached.
func currentUpdateBranchName(p *project) string {
	if p == nil || !p.hasRepository() {
		return ""
	}
	branch := p.git.branch()
	if repo := p.logRepo(); repo != nil {
		branch = p.branchOf(repo.id)
	}
	if branch == "detached" {
		return ""
	}
	if p.log.current != "" && p.log.current != "detached" {
		return p.log.current
	}
	return branch
}

// updateCurrentBranch fetches, then brings the branch checked out in the repository the log
// walks up to its upstream, see updateCurrentBranchAt.
func (a *App) updateCurrentBranch(p *project, surface actionSurface) {
	a.updateCurrentBranchAt(p, p.logRepositoryRoot(), currentUpdateBranchName(p), surface)
}

// updateCurrentBranchAt fetches, then brings branch, the one checked out in the repository at
// root, up to its upstream. A branch that has diverged asks how to combine, unless Git's
// configuration already says. surface is where the user asked.
func (a *App) updateCurrentBranchAt(p *project, root, branch string, surface actionSurface) {
	if branch == "" || a.syncUpdating(p, root, branch) {
		return
	}
	a.performed("git.updateBranch", surface)
	a.runCurrentBranchUpdate(p, branchUpdateQuestion{root: root, branch: branch}, "")
}

// The dialog owns the exact Core preflight, including both reviewed tips.
type branchUpdateQuestion struct {
	root, branch string
	preflight    core.GitPullPreflight
}

// fetchUpdateUpstream uses Core's tracking relationship, including when the tracked
// remote is excluded from Fetch All. A local upstream needs no network transfer.
func fetchUpdateUpstream(ctx context.Context, kernel Kernel, root, branch string) (core.GitTrackedBranch, error) {
	tracking, err := kernel.GitTrackingOverview(ctx, root)
	if err != nil {
		return core.GitTrackedBranch{}, err
	}
	for _, b := range tracking.Branches {
		if !b.Current || b.Name != branch || b.UpstreamBranch == "" {
			continue
		}
		if b.State == "local" {
			return b, nil
		}
		if !slices.Contains(tracking.Remotes, b.UpstreamRemote) {
			break
		}
		settings, err := kernel.GitFetchSettingsOf(ctx, root)
		if err != nil {
			return b, err
		}
		if settings.Invalid {
			return b, errors.New(settings.Problem)
		}
		settings.Options.Remote = &b.UpstreamRemote
		return b, kernel.GitFetch(ctx, root, &settings.Options)
	}
	return core.GitTrackedBranch{}, nil
}

// Match the selected branch even if another checkout completed before
// preflight. An older Core cannot bind a write to the reviewed commits.
func matchesUpdateBranch(branch string, target core.GitUpdateTarget) bool {
	return target.Branch == "refs/heads/"+branch && target.Head != "" && target.Upstream != "" && target.UpstreamHead != "" &&
		target.UpstreamRemote != "" && target.UpstreamSourceRef != ""
}

func askUpdateStrategy(p *project, root, branch string, pre core.GitPullPreflight) func(*App) {
	return func(a *App) {
		if !matchesUpdateBranch(branch, pre.UpdateTarget) {
			a.reportUpdatePlanBlocked("git_update_branch", branch, core.GitUpdatePlanBlockerStateChanged)
			return
		}
		question := branchUpdateQuestion{root: root, branch: branch, preflight: pre}
		s := &p.log.sync
		s.ask(func() { s.dialog, s.branchUpdateQuestion = syncDialogDiverged, question })
	}
}

// Both the initial request and a confirmed choice refresh the upstream before
// inspecting. Only Core selects a strategy or decides whether to ask the user.
func (a *App) runCurrentBranchUpdate(p *project, update branchUpdateQuestion, choice core.GitPullStrategy) {
	operation, work := a.prepareCurrentBranchUpdate(p, update, choice)
	t := a.text.Sync
	a.runSyncAt(p, update.root, operation, t.Updating(update.branch), t.UpdateFailed, work)
}

// Prepare the UI state before entering the worker. A selected branch can become
// current between the log read and Core's inspection of the live worktrees.
func (a *App) prepareCurrentBranchUpdate(p *project, update branchUpdateQuestion, choice core.GitPullStrategy) (string, syncWork) {
	branch := update.branch
	operation := "git_update_branch"
	request := core.GitUpdatePlanInspectRequest{Interactive: true}
	if choice != "" {
		operation = "git_pull"
		request.Confirmation = &core.GitUpdatePlanConfirmation{Preflight: update.preflight, Strategy: choice}
	}
	snapshot := a.prepareHistorySnapshot(p)
	return operation, func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
		fetched, err := fetchUpdateUpstream(ctx, kernel, root, branch)
		if err != nil {
			return nil, err
		}
		pre, err := kernel.GitPullPreflight(ctx, root)
		if err != nil {
			return nil, err
		}
		stale := func(a *App) { a.reportUpdatePlanBlocked(operation, branch, core.GitUpdatePlanBlockerStateChanged) }
		// Bind both ends of the fetch mapping. Different sources can
		// feed one ref, and even identically named upstreams can resolve
		// to different full refs. Leave a pruned upstream to Core.
		if pre.Upstream != "" && (fetched.UpstreamRef == "" ||
			pre.UpdateTarget.Upstream != fetched.UpstreamRef ||
			pre.UpdateTarget.UpstreamRemote != fetched.UpstreamRemote ||
			pre.UpdateTarget.UpstreamSourceRef != fetched.UpstreamSourceRef) {
			return stale, nil
		}
		request.Preflight = pre
		plan, err := kernel.GitUpdatePlanInspect(ctx, request)
		if err != nil {
			return nil, err
		}
		switch plan.Step {
		case core.GitUpdatePlanStepBlocked:
			return func(a *App) { a.reportUpdatePlanBlocked(operation, branch, plan.Blocker) }, nil
		case core.GitUpdatePlanStepChooseStrategy:
			return askUpdateStrategy(p, root, branch, pre), nil
		case core.GitUpdatePlanStepPull:
			if plan.Strategy == "" {
				return nil, errors.New("git update plan omitted pull strategy")
			}
		default:
			return nil, fmt.Errorf("unexpected git update plan inspect step %q", plan.Step)
		}
		// Never replace a confirmed target with a later observation. Core
		// also checks this exact target after acquiring its write lease.
		target := pre.UpdateTarget
		if request.Confirmation != nil {
			target = request.Confirmation.Preflight.UpdateTarget
		}
		if !matchesUpdateBranch(branch, target) {
			return stale, nil
		}
		snapshot.take(ctx, "beforeVcsUpdate", nil, pullSnapshot(root, target.UpstreamHead))
		err = kernel.GitPullReviewed(ctx, root, plan.Strategy, target)
		var failure *core.Error
		if errors.As(err, &failure) && failure.Code == core.CodeGitCheckoutChanged {
			return stale, nil
		}
		done := func(a *App) {
			switch {
			case request.Confirmation == nil:
				a.notifySuccess(a.text.Sync.Updated(branch))
			case plan.Strategy == core.GitPullRebase:
				a.notifySuccess(a.text.Sync.Rebased(branch))
			default:
				a.notifySuccess(a.text.Sync.Merged(branch))
			}
		}
		return done, err
	}
}

// branchUpdateKernel fast-forwards a local branch that is not checked out.
type branchUpdateKernel interface {
	GitUpdateBranch(ctx context.Context, root string, branch core.GitReference) error
}

// updateBranch brings the local branch r of the repository the log walks up to its upstream,
// see updateBranchAt; any other reference updates the checked out branch.
func (a *App) updateBranch(p *project, r core.GitReference, surface actionSurface) {
	if r.Kind != "local" {
		a.updateCurrentBranch(p, surface)
		return
	}
	a.updateBranchAt(p, p.logRepositoryRoot(), r, surface)
}

// updateBranchAt brings the local branch r of the repository at root up to its upstream by
// asking Core git.updatePlan across registered worktrees: checked-out branches pull inside
// their own worktree under an expectedBranch guard, and unchecked-out branches fast-forward
// without touching HEAD.
func (a *App) updateBranchAt(p *project, root string, r core.GitReference, surface actionSurface) {
	if r.IsCurrent {
		a.updateCurrentBranchAt(p, root, r.ShortName, surface)
		return
	}
	updater, ok := a.kernel.(branchUpdateKernel)
	if !ok || a.syncUpdating(p, root, r.ShortName) {
		return
	}
	branch := r.ShortName
	a.performed("git.updateBranch", surface)
	t := a.text.Sync
	snapshot := a.prepareCheckoutHistorySnapshot(p, root)
	_, interactive := a.prepareCurrentBranchUpdate(p, branchUpdateQuestion{root: root, branch: branch}, "")
	a.runSyncAt(p, root, "git_update_branch", t.Updating(branch), t.UpdateFailed,
		func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
			worktrees, err := kernel.GitWorktrees(ctx, root)
			if err != nil {
				return nil, err
			}
			routePlan, err := kernel.GitUpdatePlanRoute(ctx, r, worktrees)
			if err != nil {
				return nil, err
			}
			switch routePlan.Step {
			case core.GitUpdatePlanStepBlocked:
				return func(a *App) {
					a.reportUpdatePlanBlocked("git_update_branch", branch, routePlan.Blocker)
				}, nil
			case core.GitUpdatePlanStepFastForwardReference:
				if err := kernel.GitFetch(ctx, root, nil); err != nil {
					return nil, err
				}
				return func(a *App) { a.notifySuccess(a.text.Sync.Updated(branch)) }, updater.GitUpdateBranch(ctx, root, r)
			case core.GitUpdatePlanStepInspect:
				targetRoot := routePlan.Checkout
				if targetRoot == "" {
					targetRoot = root
				}
				if routePlan.Interactive {
					return interactive(ctx, kernel, targetRoot)
				}
				if err := kernel.GitFetch(ctx, targetRoot, nil); err != nil {
					return nil, err
				}
				pre, err := kernel.GitPullPreflight(ctx, targetRoot)
				if err != nil {
					return nil, err
				}
				inspectPlan, err := kernel.GitUpdatePlanInspect(ctx, core.GitUpdatePlanInspectRequest{
					Preflight: pre,
				})
				if err != nil {
					return nil, err
				}
				switch inspectPlan.Step {
				case core.GitUpdatePlanStepBlocked:
					return func(a *App) {
						a.reportUpdatePlanBlocked("git_update_branch", branch, inspectPlan.Blocker)
					}, nil
				case core.GitUpdatePlanStepPull:
					upstream := pre.Upstream
					if upstream == "" {
						upstream = routePlan.Upstream
					}
					snapshot.take(ctx, targetRoot, "beforeVcsUpdate", pullSnapshot(targetRoot, upstream))
					expected := routePlan.ExpectedBranch
					if expected == "" {
						expected = r.FullName
					}
					return func(a *App) { a.notifySuccess(a.text.Sync.Updated(branch)) }, kernel.GitPullBranch(ctx, targetRoot, inspectPlan.Strategy, expected)
				default:
					return nil, fmt.Errorf("unexpected git update plan inspect step %q", inspectPlan.Step)
				}
			default:
				return nil, fmt.Errorf("unexpected git update plan route step %q", routePlan.Step)
			}
		})
}

// executeExplicitPull fetches remoteName if non-empty, validates preflight through Core
// git.updatePlan with explicitSource enabled, snapshots pre-update state, and runs GitPullFrom.
func (a *App) executeExplicitPull(ctx context.Context, kernel Kernel, pk pullKernel, root, remoteName string, source core.GitReference, strategy core.GitPullStrategy, snapshot historySnapshot) (func(*App), error) {
	if err := kernel.GitFetch(ctx, root, pullFetchOptions(remoteName)); err != nil {
		return nil, err
	}
	pre, err := kernel.GitPullPreflight(ctx, root)
	if err != nil {
		return nil, err
	}
	plan, err := kernel.GitUpdatePlanInspect(ctx, core.GitUpdatePlanInspectRequest{
		Preflight:      pre,
		Interactive:    false,
		ExplicitSource: true,
		Strategy:       strategy,
	})
	if err != nil {
		return nil, err
	}
	switch plan.Step {
	case core.GitUpdatePlanStepBlocked:
		return func(a *App) {
			a.reportUpdatePlanBlocked("git_pull", source.ShortName, plan.Blocker)
		}, nil
	case core.GitUpdatePlanStepPull:
		snapshot.take(ctx, "beforeVcsUpdate", nil, pullSnapshot(root, source.FullName))
		return func(a *App) { a.notifySuccess(a.text.Sync.Updated(source.ShortName)) }, pk.GitPullFrom(ctx, root, source, plan.Strategy)
	default:
		return nil, fmt.Errorf("unexpected git update plan step %q", plan.Step)
	}
}

func (a *App) reportUpdatePlanBlocked(operation, name string, blocker core.GitUpdatePlanBlocker) {
	lang := a.language()
	switch blocker {
	case core.GitUpdatePlanBlockerUpToDate:
		a.notifyInfo(a.text.Sync.UpToDate(name))
	case core.GitUpdatePlanBlockerNoUpstream:
		a.notifyInfo(a.text.Sync.NoUpstream(name))
		a.operationRejected(operation, "no_upstream")
	case core.GitUpdatePlanBlockerLocalChanges:
		a.notify(i18n.SharedFormat(lang, "desktop.sync.localChanges", map[string]string{"name": name}))
		a.operationRejected(operation, "local_changes")
	case core.GitUpdatePlanBlockerNotFastForward:
		a.notify(i18n.SharedFormat(lang, "desktop.sync.notFastForward", map[string]string{"name": name}))
		a.operationRejected(operation, "not_fast_forward")
	case core.GitUpdatePlanBlockerStateChanged:
		a.notify(i18n.SharedFormat(lang, "desktop.sync.stateChanged", map[string]string{"name": name}))
		a.operationRejected(operation, "state_changed")
	default:
		a.notify(i18n.SharedFormat(lang, "desktop.sync.updateBlocked", map[string]string{"name": name}))
		a.operationRejected(operation, "update_blocked")
	}
}

// resolveDiverged combines the diverged branch with its upstream the way the user chose.
func (a *App) resolveDiverged(p *project, strategy core.GitPullStrategy) {
	s := &p.log.sync
	if s.dialog != syncDialogDiverged || a.syncPulling(p, s.root, s.branch) {
		return
	}
	update := s.branchUpdateQuestion // closeDialog may open another branch's question.
	s.closeDialog()
	a.performed("git.pull", surfaceButton)
	a.runCurrentBranchUpdate(p, update, strategy)
}

// showChanges opens the Commit tool window on its Changes tab, which lists the working
// tree changes.
func (a *App) showChanges() {
	if a.layout.commitTab != commitTabChanges {
		a.layout.commitTab = commitTabChanges
		a.invalidator.Invalidate()
	}
	if !a.chrome.isOpen(catalogIndex[itemCommit]) {
		a.reduceChrome(core.SetChromeOpen(itemCommit, true))
	}
}
