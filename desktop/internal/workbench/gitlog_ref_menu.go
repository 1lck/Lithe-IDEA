package workbench

import (
	"context"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// This file is the menu a reference of the log's reference pane opens with the secondary
// button, in IDEA's order: a branch from it, the comparisons, the checkout, the checkout and
// rebase, the merge and the rebase of a branch that is not the
// checked-out one, the pulls of a remote branch, the update, push, rename and tracking branch of
// a local branch, the delete of a branch or tag and the copy of the name. Everything acts in the
// repository the log walks. The merge, the rebase, the checkout and rebase and the pulls are confirmed first; Core
// runs them and refuses what Git does not allow, and one that stops at conflicts is shown on the
// Commit tool window by the operation banner of git_history.go.

// refKernel is the part of the kernel the reference menu writes with. *core.Client implements it.
type refKernel interface {
	GitMerge(ctx context.Context, root string, reference core.GitReference) error
	GitRebaseOnto(ctx context.Context, root string, reference core.GitReference) error
	GitCheckoutAndRebase(ctx context.Context, root string, reference core.GitReference) error
	GitSetUpstream(ctx context.Context, root string, branch, upstream core.GitReference) error
	GitUnsetUpstream(ctx context.Context, root string, branch core.GitReference) error
	GitIntegrationPreflight(ctx context.Context, root, operation, reference string) (core.IntegrationPreflight, error)
}

// The integrations of a reference the menu confirms first, for historyIntegrateState.operation.
// The merge and the rebase take the names git.integrationPreflight knows them by.
const (
	refMerge             = gitOperationMerge
	refRebase            = gitOperationRebase
	refCheckoutAndRebase = "checkoutAndRebase"
	refPullRebase        = "pullRebase"
	refPullMerge         = "pullMerge"
)

// historyIntegrateState is the dialog that confirms an integration of a reference: a merge into
// the current branch, a rebase of it, a checkout and rebase, or a pull of a remote branch.
type historyIntegrateState struct {
	open      bool
	operation string
	reference core.GitReference
	// root is the repository the log walked when the menu was opened, where the write runs.
	root string
}

// drawLogRefMenu gives the name of a reference row the menu of reference r, which opens from
// the name or anywhere on its row, with Shift+F10 too while the row has the focus.
func (a *App) drawLogRefMenu(name ui.Box, p *project, r core.GitReference) {
	ui.ContextMenu(name, func(menu *ui.MenuItems) {
		a.drawLogRefMenuItems(menu, p, r)
	})
}

// drawLogRefMenuItems declares the items of the menu of reference r. The checked-out branch is
// not checked out, merged, rebased or deleted; only a branch while one is checked out is merged
// or rebased, only a remote branch pulled, and only a local branch updated, pushed, renamed or
// given a tracking branch. A remote branch is deleted from its remote. When r is marked with
// other rows of the pane, the menu only deletes the marked branches (branch_delete.go).
func (a *App) drawLogRefMenuItems(menu *ui.MenuItems, p *project, r core.GitReference) {
	l, v, t, g := &p.log, &a.logView, a.text.Branch, a.text.Git
	lang := a.language()
	root := p.logRepositoryRoot()
	// Each item waits only for its own kind of work in the window; Core queues the Git
	// operations that change the same state and runs the others side by side.
	busy, integrating := a.branch.busy, p.historyBusy()
	if batch, skipped, several := a.logChosenBranches(p); several && v.refMarks[r.FullName] {
		// A reference marked with others opens the menu of the marks, which deletes their branches.
		label := i18n.SharedFormat(lang, "desktop.branch.deleteSelected", map[string]string{"count": strconv.Itoa(len(batch))})
		if menu.Item(label).Destructive().Disabled(busy || len(batch) == 0).Clicked() {
			ui.After(func() {
				a.adoptLogBranches(p)
				a.beginDeleteBranches(batch, skipped)
			})
		}
		return
	}
	head := l.currentReference()
	onBranch := head.Kind == "local" && head.IsCurrent
	current := r.Kind == "local" && r.IsCurrent
	fav := a.branchFavorite(p, root, r.FullName)
	favLabel := i18n.Shared(lang, "desktop.branch.addToFavorites")
	if fav {
		favLabel = i18n.Shared(lang, "desktop.branch.removeFromFavorites")
	}
	if menu.Item(favLabel).Icon(a.actionIcon(actionicons.Pin)).Disabled(busy).Clicked() {
		ui.After(func() { a.toggleBranchFavorite(p, root, r, surfaceContextMenu) })
	}
	menu.Separator()
	if menu.Item(t.NewBranchFrom(r.ShortName)).Disabled(busy).Clicked() {
		ui.After(func() {
			a.adoptLogBranches(p)
			a.beginCreate(p, r)
		})
	}
	if menu.Item(g.CompareWorkingTree).Disabled(l.comparing).Clicked() {
		ui.After(func() { a.compareReferencesAtWithSurface(p, root, r, nil, surfaceContextMenu) })
	}
	if !current && onBranch && menu.Item(g.CompareWithCurrent).Disabled(l.comparing).Clicked() {
		ui.After(func() { a.compareReferencesAtWithSurface(p, root, head, &r, surfaceContextMenu) })
	}
	if source := v.compareSource; source != nil && v.compareRoot == root && source.FullName != r.FullName {
		label := i18n.SharedFormat(lang, "native.compareWith", map[string]string{"arg1": source.ShortName, "arg2": r.ShortName})
		if menu.Item(label).Disabled(l.comparing).Clicked() {
			base := *source
			ui.After(func() {
				v.compareSource = nil
				a.compareReferencesAtWithSurface(p, root, base, &r, surfaceContextMenu)
			})
		}
	} else if menu.Item(i18n.Shared(lang, "native.selectForCompare")).Clicked() {
		ui.After(func() { v.compareSource, v.compareRoot = &r, root })
	}
	if !current {
		menu.Separator()
		if menu.Item(t.Checkout).Disabled(busy).Clicked() {
			ui.After(func() {
				a.adoptLogBranches(p)
				a.checkoutBranch(p, r, surfaceContextMenu)
			})
		}
		if r.Kind != "tag" {
			a.logRefIntegrateItem(menu, p, r, refCheckoutAndRebase, i18n.Shared(lang, "native.checkoutAndRebaseOntoCurrentBranch"), integrating || !onBranch)
			a.logRefIntegrateItem(menu, p, r, refMerge, i18n.Shared(lang, "native.mergeIntoCurrentBranch"), integrating || !onBranch)
			a.logRefIntegrateItem(menu, p, r, refRebase, i18n.Shared(lang, "native.rebaseCurrentBranchOnto"), integrating || !onBranch)
		}
	}
	if r.Kind == "remote" {
		menu.Separator()
		a.logRefIntegrateItem(menu, p, r, refPullRebase, i18n.Shared(lang, "native.pullWithRebase"), !onBranch)
		a.logRefIntegrateItem(menu, p, r, refPullMerge, i18n.Shared(lang, "native.pullWithMerge"), !onBranch)
	}
	if r.Kind == "local" {
		menu.Separator()
		// Any other local branch fast-forwards from its upstream in place, as in IDEA.
		if menu.Item(i18n.Shared(lang, "git.log.updateBranch")).Disabled(a.syncUpdating(p, root, r.ShortName) || !current && r.UpstreamShortName == "").Clicked() {
			ui.After(func() { a.updateBranchAt(p, root, r, surfaceContextMenu) })
		}
		if menu.Item(i18n.Shared(lang, "git.contextMenu.push")).Clicked() {
			ui.After(func() { a.openPushOf(p, root, r, surfaceContextMenu) })
		}
		if menu.Item(t.Rename).Disabled(busy).Clicked() {
			ui.After(func() {
				a.adoptLogBranches(p)
				a.beginRename(p, r)
			})
		}
		menu.Sub(i18n.Shared(lang, "native.trackingBranch"), func(sub *ui.MenuItems) {
			a.drawLogTrackingMenu(sub, p, r, busy)
		}).Disabled(busy)
	}
	if r.Kind == "tag" || deletableBranch(r) {
		menu.Separator()
		if menu.Item(t.Delete).Destructive().Disabled(busy).Clicked() {
			ui.After(func() {
				a.adoptLogBranches(p)
				if r.Kind == "tag" {
					a.beginDeleteTag(r)
				} else {
					a.beginDelete(r)
				}
			})
		}
	}
	if r.Kind != "tag" {
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "git.log.copyBranchName")).Clicked() {
			ui.After(func() {
				if err := app.SetClipboardText(r.ShortName); err != nil {
					a.operationFailed("clipboard_copy", err)
					a.notifyError(i18n.SharedFormat(a.language(), "git.log.copyFailed", map[string]string{"label": r.ShortName}))
				}
			})
		}
	}
}

// logRefIntegrateItem declares the item named label that asks to confirm the integration
// operation of r.
func (a *App) logRefIntegrateItem(menu *ui.MenuItems, p *project, r core.GitReference, operation, label string, disabled bool) {
	if menu.Item(label).Disabled(disabled).Clicked() {
		ui.After(func() {
			p.gitHistory.integrate = historyIntegrateState{open: true, operation: operation, reference: r, root: p.logRepositoryRoot()}
		})
	}
}

// drawLogTrackingMenu declares the submenu that sets the remote branch the local branch r
// tracks: the one it tracks, checked, with the item that stops tracking it, then the remote
// branches of the repository in the folders of the reference pane's remote section.
func (a *App) drawLogTrackingMenu(sub *ui.MenuItems, p *project, r core.GitReference, busy bool) {
	lang := a.language()
	if r.UpstreamShortName != "" {
		sub.Item(r.UpstreamShortName).Checked(true).Disabled(true)
		if sub.Item(i18n.Shared(lang, "native.stopTrackingBranch")).Disabled(busy).Clicked() {
			ui.After(func() { a.setLogUpstream(p, r, nil) })
		}
		sub.Separator()
	}
	remotes := &p.log.sections[1]
	if len(remotes.refs) == 0 {
		sub.Item(i18n.Shared(lang, "native.noRemoteBranches")).Disabled(true)
	}
	a.drawLogTrackingNodes(sub, p, r, remotes, remotes.nodes, busy)
	if a.canManageGitTracking(p) {
		sub.Separator()
		if sub.Item(i18n.Shared(lang, "desktop.git.branchTracking")).Disabled(busy).Clicked() {
			branchName := r.ShortName
			ui.After(func() { a.openGitTracking(p, surfaceContextMenu, branchName) })
		}
	}
}

// drawLogTrackingNodes declares the nodes of the remote section's tree in menu: a folder, such
// as the remote "origin" or "codex" in "origin/codex/fix", opens a submenu of what it holds, and
// a remote branch is an item named by its last part that makes r track it. The tree is Core's
// git.referenceTree, so the folders and their order are the reference pane's.
func (a *App) drawLogTrackingNodes(menu *ui.MenuItems, p *project, r core.GitReference, s *logSection, nodes []core.ReferenceTreeNode, busy bool) {
	for i := range nodes {
		node := &nodes[i]
		if node.Reference == nil {
			menu.Sub(node.Name, func(folder *ui.MenuItems) {
				a.drawLogTrackingNodes(folder, p, r, s, node.Children, busy)
			})
			continue
		}
		if j := *node.Reference; j >= 0 && j < len(s.refs) {
			remote := s.refs[j]
			if menu.Item(node.Name).Disabled(busy || remote.ShortName == r.UpstreamShortName).Clicked() {
				ui.After(func() { a.setLogUpstream(p, r, &remote) })
			}
		}
	}
}

// adoptLogBranches makes the branch dialogs act on the references and the repository of the log.
func (a *App) adoptLogBranches(p *project) {
	a.branch.refs = p.log.refs
	a.branch.tags = p.log.tags
	a.branch.repo = p.logBranchRepo()
}

// setLogUpstream makes the local branch track upstream, or nothing when upstream is nil.
func (a *App) setLogUpstream(p *project, branch core.GitReference, upstream *core.GitReference) {
	rk, ok := a.kernel.(refKernel)
	if !ok || a.branch.busy {
		return
	}
	a.adoptLogBranches(p)
	a.performed("git.log.trackingBranch", surfaceContextMenu)
	lang := a.language()
	a.runBranchWrite(p, "git_set_upstream",
		func(reason string) string {
			return i18n.SharedFormat(lang, "git.operationError", map[string]string{"error": reason})
		},
		func(ctx context.Context, _ Kernel, root string) error {
			if upstream == nil {
				return rk.GitUnsetUpstream(ctx, root, branch)
			}
			return rk.GitSetUpstream(ctx, root, branch, *upstream)
		},
		func(a *App, _ core.GitStatus) {
			if upstream == nil {
				a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.refs.trackingStopped", map[string]string{"branch": branch.ShortName}))
				return
			}
			a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.refs.trackingSet", map[string]string{"branch": branch.ShortName, "upstream": upstream.ShortName}))
		})
}

// runRefIntegration runs the integration the dialog confirmed. A pull runs as the other pulls
// do, with progress and Cancel; the others ask Core first which local changes they would
// overwrite. One that stops at conflicts leaves its operation active for the banner.
func (a *App) runRefIntegration(p *project) {
	h := &p.gitHistory
	in := h.integrate
	if !in.open || integrationBusy(p, in.operation) {
		return
	}
	h.integrate.open = false
	a.performed("git.log."+in.operation, surfaceButton)
	if in.operation == refPullRebase || in.operation == refPullMerge {
		a.runRefPull(p, in)
		return
	}
	rk, ok := a.kernel.(refKernel)
	if !ok {
		return
	}
	h.busy = true
	a.showGitConsole(in.root)
	var transition branchContextTransition
	if in.operation == refCheckoutAndRebase {
		transition = a.beginBranchContextTransition(p, in.root)
	}
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		var ctxLoadErr, ctxSaveErr, targetErr error
		var targetSession savedEditorSession
		var hasTarget bool
		var preflight core.IntegrationPreflight
		var err error
		if in.operation != refCheckoutAndRebase {
			// Core checks the working tree of a checkout and rebase itself.
			preflight, err = rk.GitIntegrationPreflight(ctx, in.root, in.operation, in.reference.FullName)
		} else {
			ctxLoadErr, ctxSaveErr = transition.saveDeparting(ctx)
		}
		blocked := err == nil && len(preflight.BlockingPaths) > 0
		if err == nil && !blocked {
			switch in.operation {
			case refMerge:
				err = rk.GitMerge(ctx, in.root, in.reference)
			case refRebase:
				err = rk.GitRebaseOnto(ctx, in.root, in.reference)
			default:
				err = rk.GitCheckoutAndRebase(ctx, in.root, in.reference)
				if err == nil && transition.track {
					if st, stErr := a.kernel.GitStatus(core.AutomaticRefresh(ctx), in.root); stErr == nil {
						targetSession, hasTarget, targetErr = transition.loadTarget(ctx, st.Branch)
					} // log-exempt: 同一次失败已经记录过：afterHistoryWrite 随后重读状态并报告 GitStatus 故障。
				}
			}
		}
		return func(a *App) {
			a.logBranchContextErrors(ctxLoadErr, ctxSaveErr, targetErr)
			p.gitHistory.busy = false
			lang := a.language()
			name := in.reference.ShortName
			switch {
			case blocked:
				a.notifyError(i18n.SharedFormat(lang, "git.log.operationBlocked", map[string]string{"paths": historyPathList(preflight.BlockingPaths)}))
				return
			case err != nil:
				a.notifyError(i18n.SharedFormat(lang, "git.operationError", map[string]string{"error": reviewReason(err)}))
				a.operationFailed("git_"+in.operation, err)
			case in.operation == refMerge:
				a.notifySuccess(i18n.SharedFormat(lang, "desktop.refs.merged", map[string]string{"branch": name}))
			case in.operation == refRebase:
				a.notifySuccess(i18n.SharedFormat(lang, "desktop.refs.rebased", map[string]string{"branch": name}))
			default:
				if hasTarget {
					a.applyBranchContext(p, targetSession, hasTarget)
				}
				a.notifySuccess(i18n.SharedFormat(lang, "desktop.refs.checkedOutAndRebased", map[string]string{"branch": name}))
			}
			a.afterHistoryWrite(p, in.root)
		}
	})
}

// runRefPull pulls the remote branch of the confirmed dialog into the current branch, with a
// rebase or a merge, and reads the operation Git holds active afterwards.
func (a *App) runRefPull(p *project, in historyIntegrateState) {
	pk, ok := a.kernel.(pullKernel)
	if !ok || a.syncPulling(p, in.root, in.reference.ShortName) {
		return
	}
	strategy := core.GitPullMerge
	if in.operation == refPullRebase {
		strategy = core.GitPullRebase
	}
	t := a.text.Sync
	snapshot := a.prepareHistorySnapshot(p)
	run := a.runSyncAt(p, in.root, "git_pull", t.Updating(in.reference.ShortName), t.UpdateFailed,
		func(ctx context.Context, kernel Kernel, root string) (func(*App), error) {
			remoteName := remoteNameForReference(ctx, pk, root, in.reference)
			return a.executeExplicitPull(ctx, kernel, pk, root, remoteName, in.reference, strategy, snapshot)
		})
	if run != nil {
		run.done = func(a *App, _ error) {
			if in.root != p.git.repositoryRoot(p.root) {
				p.gitHistory.operationRoot = in.root
			}
			a.loadGitOperation(p)
		}
	}
}

// integrationBusy reports whether the integration operation of the reference dialog must wait:
// a merge or rebase waits for the history action or rebase running in the window, since they
// share its state. A pull runs as the other sync operations do, refused only while the same
// pull runs.
func integrationBusy(p *project, operation string) bool {
	if operation == refPullRebase || operation == refPullMerge {
		return false
	}
	return p.historyBusy()
}

// drawRefIntegrateDialog declares the confirmation of an integration of a reference.
func (a *App) drawRefIntegrateDialog(p *project) {
	h := &p.gitHistory
	lang := a.language()
	name := h.integrate.reference.ShortName
	var title, description, action string
	switch h.integrate.operation {
	case refMerge:
		title, action = i18n.Shared(lang, "native.mergeBranch"), i18n.Shared(lang, "native.merge")
		description = i18n.SharedFormat(lang, "desktop.refs.mergeConfirm", map[string]string{"branch": name})
	case refRebase:
		title, action = i18n.Shared(lang, "native.rebaseBranch"), i18n.Shared(lang, "native.rebase")
		description = i18n.SharedFormat(lang, "desktop.refs.rebaseConfirm", map[string]string{"branch": name})
	case refCheckoutAndRebase:
		title, action = i18n.Shared(lang, "native.checkoutAndRebaseBranch"), i18n.Shared(lang, "native.checkoutAndRebase")
		description = i18n.SharedFormat(lang, "native.checkoutThenReplayItOntoTheBranchThatIsCurrentNow", map[string]string{"arg1": name})
	case refPullRebase:
		title, action = i18n.Shared(lang, "native.pullRemoteBranchWithRebase"), i18n.Shared(lang, "native.pullWithRebase")
		description = i18n.SharedFormat(lang, "native.pullIntoTheCurrentBranchAndReplayLocalCommits", map[string]string{"arg1": name})
	default:
		title, action = i18n.Shared(lang, "native.pullRemoteBranchWithMerge"), i18n.Shared(lang, "native.pullWithMerge")
		description = i18n.SharedFormat(lang, "native.pullIntoTheCurrentBranchWithAMerge", map[string]string{"arg1": name})
	}
	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Description: description, Width: 460}, nil, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
			open = false
		}
		if ui.Button(action).Primary().Disabled(integrationBusy(p, h.integrate.operation)).Clicked() {
			ui.After(func() { a.runRefIntegration(p) })
		}
	})
	if closed || !open {
		ui.After(func() { h.integrate.open = false })
	}
}
