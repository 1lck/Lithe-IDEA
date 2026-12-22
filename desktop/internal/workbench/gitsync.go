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

// syncState is what the log tab of a project knows about its fetch and update operations.
type syncState struct {
	dialog syncDialog
	// busy is set while an operation runs; label words it, and cancel stops it.
	busy   bool
	label  string
	cancel context.CancelFunc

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

	// progress is the latest Git phase of the running operation as the UI thread saw it;
	// relay carries it from the goroutine that runs Core, coalescing bursts.
	progress    core.GitProgress
	hasProgress bool
	relay       *syncProgressRelay

	// done, when set, is called once on the window thread with the outcome of the operation
	// that is running, for a dialog that follows it (the Push dialog).
	done func(a *App, err error)

	// preflight, branch and root, its repository, are what the diverged dialog is about.
	preflight core.GitPullPreflight
	branch    string
	root      string

	// pull is the Pull dialog, which reads its choices when it opens (gitpull.go).
	pull pullState

	// pushUpdate is the update of a rejected push (gitpush_update.go).
	pushUpdate pushUpdateState
}

// syncProgressRelay hands the newest Git phase from Core's request goroutine to the UI
// thread. Git prints many lines per second; only the latest one is worth a redraw.
type syncProgressRelay struct {
	mu      sync.Mutex
	pending bool
	latest  core.GitProgress
}

// postSyncProgress queues the newest phase of the operation owning relay for the UI thread.
// It never blocks on the UI thread, as Core requires of an event observer.
func (a *App) postSyncProgress(p *project, relay *syncProgressRelay, progress core.GitProgress) {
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
		if s := &p.log.sync; a.project == p && s.busy && s.relay == relay {
			s.progress, s.hasProgress = latest, true
		}
	})
}

// fetchReady reports whether no sync is running, the fetch dialog has loaded repository defaults,
// and when targeting one remote, holds a non-blank remote name.
func (s *syncState) fetchReady() bool {
	return !s.busy && !s.settingsLoading && (!s.onlyRemote || strings.TrimSpace(s.remote.Text()) != "")
}

// closeDialog dismisses the active sync dialog and clears transient Fetch Options validation errors.
func (s *syncState) closeDialog() {
	s.dialog = syncDialogNone
	s.fetchPlanErr = ""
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

// runSync runs work against the repository the log walks, see runSyncAt.
func (a *App) runSync(p *project, operation, label string, failed func(reason string) string,
	work func(ctx context.Context, kernel Kernel, root string) (func(*App), error)) {
	a.runSyncAt(p, p.logRepositoryRoot(), operation, label, failed, work)
}

// runSyncAt runs work against the repository at root in the background, with the status line
// and Cancel button. work returns what to do on the UI thread once it succeeded. The status
// and the log are read again afterwards whatever the outcome, since a failed fetch may have
// moved some references. The Pull dialog names its own repository, which may not be the one
// the log walks.
func (a *App) runSyncAt(p *project, root, operation, label string, failed func(reason string) string,
	work func(ctx context.Context, kernel Kernel, root string) (func(*App), error)) {
	s := &p.log.sync
	if s.busy {
		return
	}
	op, cancel := context.WithCancel(p.ctx)
	relay := &syncProgressRelay{}
	s.busy, s.label, s.cancel = true, label, cancel
	s.relay, s.progress, s.hasProgress = relay, core.GitProgress{}, false
	a.autoFetchSyncStarted(p)
	kernel := a.kernel
	a.backgroundHostWrite(p, syncTimeout, func(ctx context.Context) func(*App) {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		defer context.AfterFunc(op, stop)()
		ctx = core.WithGitProgress(ctx, func(progress core.GitProgress) { a.postSyncProgress(p, relay, progress) })
		// Every sync is one the user started, so its transfer may ask for credentials.
		done, err := work(a.gitAuthentication(ctx), kernel, root)
		readCtx, readCancel := context.WithTimeout(p.ctx, gitTimeout)
		defer readCancel()
		generation := p.gitStatusGeneration.Add(1)
		status, statusErr := kernel.GitStatus(core.WithQueryCategory(core.AutomaticRefresh(readCtx), core.GitQueryReload), p.root)
		nextState := a.newGitState(readCtx, p.root, p.remote != nil, status, statusErr)
		return func(a *App) {
			s := &p.log.sync
			s.busy, s.cancel, s.relay, s.hasProgress = false, nil, nil, false
			cancel()
			if statusErr == nil && a.setGit(p, nextState, generation) {
				a.gitStatusPublished(p)
			}
			if p.log.started {
				a.loadLog(p)
			}
			if hook := s.done; hook != nil {
				s.done = nil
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
}

// syncReason is the line of err to show: Git's own first line when Core gave one.
func syncReason(err error) string {
	var e *core.Error
	if errors.As(err, &e) && e.Message != "" {
		return e.Message
	}
	return err.Error()
}

// cancelSync stops the operation in flight.
func (a *App) cancelSync(p *project) {
	if s := &p.log.sync; s.busy && s.cancel != nil {
		s.cancel()
	}
}

// fetchAll fetches every remote of the repository the log walks with Core's default options.
func (a *App) fetchAll(p *project, surface actionSurface) {
	a.fetchAllAt(p, p.logRepositoryRoot(), surface)
}

// fetchAllAt fetches every remote of the repository at root with Core's default options.
// surface is where the user asked.
func (a *App) fetchAllAt(p *project, root string, surface actionSurface) {
	if p.log.sync.busy {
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
	if s.busy {
		return
	}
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
	if s.dialog != syncDialogFetch || !s.fetchReady() {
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
	if branch == "" || p.log.sync.busy {
		return
	}
	a.performed("git.updateBranch", surface)
	t := a.text.Sync
	snapshot := a.prepareHistorySnapshot(p)
	a.runSyncAt(p, root, "git_update_branch", t.Updating(branch), t.UpdateFailed,
		func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
			if err := kernel.GitFetch(ctx, root, nil); err != nil {
				return nil, err
			}
			pre, err := kernel.GitPullPreflight(ctx, root)
			if err != nil {
				return nil, err
			}
			switch {
			case pre.Upstream == "":
				return func(a *App) { a.notifyInfo(a.text.Sync.NoUpstream(branch)) }, nil
			case pre.IsUpToDate():
				return func(a *App) { a.notifyInfo(a.text.Sync.UpToDate(branch)) }, nil
			case pre.Diverged && pre.ConfiguredStrategy == "":
				return func(a *App) {
					s := &p.log.sync
					s.dialog, s.preflight, s.branch, s.root = syncDialogDiverged, pre, branch, root
				}, nil
			}
			strategy := pre.ConfiguredStrategy
			if strategy == "" {
				strategy = core.GitPullFastForward
			}
			snapshot.take(ctx, "beforeVcsUpdate", nil, pullSnapshot(root, pre.Upstream))
			return func(a *App) { a.notifySuccess(a.text.Sync.Updated(branch)) }, kernel.GitPull(ctx, root, strategy)
		})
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
	if !ok || p.log.sync.busy {
		return
	}
	branch := r.ShortName
	a.performed("git.updateBranch", surface)
	t := a.text.Sync
	snapshot := a.prepareCheckoutHistorySnapshot(p, root)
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
				if err := kernel.GitFetch(ctx, targetRoot, nil); err != nil {
					return nil, err
				}
				pre, err := kernel.GitPullPreflight(ctx, targetRoot)
				if err != nil {
					return nil, err
				}
				inspectPlan, err := kernel.GitUpdatePlanInspect(ctx, core.GitUpdatePlanInspectRequest{
					Preflight:   pre,
					Interactive: routePlan.Interactive,
				})
				if err != nil {
					return nil, err
				}
				switch inspectPlan.Step {
				case core.GitUpdatePlanStepBlocked:
					return func(a *App) {
						a.reportUpdatePlanBlocked("git_update_branch", branch, inspectPlan.Blocker)
					}, nil
				case core.GitUpdatePlanStepChooseStrategy:
					return func(a *App) {
						s := &p.log.sync
						s.dialog, s.preflight, s.branch, s.root = syncDialogDiverged, pre, branch, targetRoot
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
	if s.busy || s.dialog != syncDialogDiverged {
		return
	}
	branch := s.branch
	s.dialog = syncDialogNone
	t := a.text.Sync
	a.performed("git.pull", surfaceButton)
	snapshot := a.prepareHistorySnapshot(p)
	a.runSyncAt(p, s.root, "git_pull", t.Updating(branch), t.UpdateFailed,
		func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
			done := func(a *App) {
				if strategy == core.GitPullRebase {
					a.notifySuccess(a.text.Sync.Rebased(branch))
				} else {
					a.notifySuccess(a.text.Sync.Merged(branch))
				}
			}
			snapshot.take(ctx, "beforeVcsUpdate", nil, pullSnapshot(root, "@{upstream}"))
			return done, kernel.GitPull(ctx, root, strategy)
		})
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
