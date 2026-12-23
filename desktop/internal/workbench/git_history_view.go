package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the commit menu of the log, the dialogs of its history actions and the
// banner of the operation Git holds active. State and the calls are in git_history.go.

// historyRewriteMenuOperations are the reviewed rewrites, in the order the commit menu shows them.
var historyRewriteMenuOperations = []string{core.HistoryUndoCommit, core.HistoryEditCommitMessage, core.HistorySquashCommits, core.HistoryDeleteCommit}

// historyRewriteMenuText is the commit menu item of the rewrite operation.
func historyRewriteMenuText(lang i18n.Language, operation string) string {
	switch operation {
	case core.HistoryUndoCommit:
		return i18n.Shared(lang, "desktop.gitHistory.undoCommit")
	case core.HistoryEditCommitMessage:
		return i18n.Shared(lang, "native.editCommitMessage.variant2")
	case core.HistorySquashCommits:
		return i18n.Shared(lang, "native.squashCommits.variant2")
	default:
		return i18n.Shared(lang, "desktop.gitHistory.deleteCommit")
	}
}

// logCommitMenu declares the commit menu of log row, in the repository of the row's commit
// (logMenuTarget): a Copy submenu with the hashes of the commits it acts on and the message of
// one; comparing one commit with the local working tree or exporting it as a patch; checking out
// one commit, a branch or a tag at it; a cherry-pick, a revert or a reset at it; and the Edit
// History submenu of the reviewed rewrites and Rebase from Here. Core's hints only grey out what
// cannot fit the selection; the dialogs decide.
func (a *App) logCommitMenu(p *project, row int) func(*ui.MenuItems) {
	return func(menu *ui.MenuItems) {
		root, keys, revisions := a.logMenuTarget(p, row)
		if len(revisions) == 0 {
			return
		}
		lang := a.language()
		single, revision := len(revisions) == 1, revisions[0]
		commit, _ := p.log.commit(keys[0])
		// Each item waits only for its own kind of work in the window: the history actions for
		// one another, the branch dialogs for theirs. Core queues the Git writes that change the
		// same state.
		busy := p.historyBusy()
		branchBusy := a.branch.busy
		hints, ready := a.historyHints(p, root, revisions)
		menu.WidthRange(220, 300)
		menu.Sub(i18n.Shared(lang, "menu.copy"), func(sub *ui.MenuItems) {
			for _, short := range []bool{false, true} {
				label := i18n.Shared(lang, "git.log.copyCommitHash")
				if short {
					label = i18n.Shared(lang, "git.log.copyShortHash")
				}
				if sub.Item(label).Clicked() {
					a.copyRevisions(revisions, short, label)
				}
			}
			if sub.Item(i18n.Shared(lang, "git.log.copyCommitMessage")).Disabled(!single).Clicked() {
				a.copyCommitMessage(p, commit)
			}
		}).Icon(a.actionIcon(actionicons.Copy))
		menu.Separator()
		_, canCompare := a.reviewKernel()
		if menu.Item(i18n.Shared(lang, "desktop.contextMenu.compareWithLocal")).Icon(a.actionIcon(actionicons.Diff)).Disabled(!single || !canCompare || !p.hasRepository() || p.log.comparing).Clicked() {
			ui.After(func() { a.compareCommitWithLocal(p, root, revision) })
		}
		if menu.Item(i18n.Shared(lang, "desktop.gitPatch.exportCommit")).Disabled(!single || !a.gitPatchExportable(p)).Clicked() {
			a.exportCommitGitPatch(p, root, commit)
		}
		if menu.Item(i18n.Shared(lang, "desktop.contextMenu.checkoutRevision")).Disabled(!single || branchBusy).Clicked() {
			a.checkoutRevisionAt(p, root, revision)
		}
		if menu.Item(i18n.Shared(lang, "native.newBranch.variant2")).Disabled(!single || branchBusy).Clicked() {
			a.beginBranchAt(p, root, revision)
		}
		if menu.Item(i18n.Shared(lang, "git.log.newTag")).Disabled(!single).Clicked() {
			a.beginTagAt(p, root, revision)
		}
		menu.Separator()
		// Until the hints arrive a cherry-pick stays offered, as its preflight still decides.
		if menu.Item(i18n.Shared(lang, "native.cherryPickCommit")).Disabled(!single || busy || ready && !hints.CanCherryPick).Clicked() {
			a.beginCherryPick(p, gitOperationCherryPick, root, revision, commit.Subject)
		}
		if menu.Item(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickMenu")).Disabled(!single || !a.gitPatchAvailable(p)).Clicked() {
			ui.After(func() { a.beginPartialCherryPick(p, root, commit, nil, surfaceContextMenu) })
		}
		if menu.Item(i18n.Shared(lang, "native.revertCommit")).Icon(a.actionIcon(actionicons.Revert)).Disabled(!single || busy).Clicked() {
			a.beginCherryPick(p, gitOperationRevert, root, revision, commit.Subject)
		}
		if menu.Item(i18n.Shared(lang, "native.resetCurrentBranchToHere")).Icon(a.actionIcon(actionicons.Reset)).Disabled(!single || busy).Clicked() {
			a.beginHistoryReset(p, root, revision)
		}
		menu.Sub(i18n.Shared(lang, "desktop.contextMenu.editHistory"), func(sub *ui.MenuItems) {
			for _, operation := range historyRewriteMenuOperations {
				item := sub.Item(historyRewriteMenuText(lang, operation))
				if icon, ok := historyRewriteMenuIcon(operation); ok {
					item = item.Icon(a.actionIcon(icon))
				}
				if operation == core.HistoryDeleteCommit {
					item = item.Destructive()
				}
				if item.Disabled(busy || !historyRewriteFits(operation, single, ready, hints)).Clicked() {
					a.beginHistoryRewrite(p, operation, root, revisions)
				}
			}
			sub.Separator()
			if sub.Item(i18n.Shared(lang, "desktop.rebase.fromHere")).Disabled(!single || busy).Clicked() {
				// The rebase works in the repository of the commit, nested or the project's own.
				a.beginRebaseFromHere(p, root, revision, "")
			}
		}).Icon(a.actionIcon(actionicons.Edit))
		if rootNamesOffered(p) {
			// The keyboard's way to the root column, whose cells take no Tab stop.
			menu.Separator()
			if menu.Item(i18n.Shared(lang, "desktop.git.graph.rootNames")).Checked(p.log.rootNames).Clicked() {
				p.log.rootNames = !p.log.rootNames
			}
		}
	}
}

// historyRewriteMenuIcon is the icon of the commit menu item of the rewrite operation, if it has
// one.
func historyRewriteMenuIcon(operation string) (actionicons.Icon, bool) {
	switch operation {
	case core.HistoryUndoCommit:
		return actionicons.Undo, true
	case core.HistoryEditCommitMessage:
		return actionicons.Edit, true
	case core.HistoryDeleteCommit:
		return actionicons.Delete, true
	}
	return 0, false
}

// historyRewriteFits reports that the menu offers the rewrite operation for its selection:
// undo and squash as Core's hints allow them, which wait for the hints, the others for a single
// commit.
func historyRewriteFits(operation string, single, ready bool, hints core.HistoryActionCapabilities) bool {
	switch operation {
	case core.HistoryUndoCommit:
		return ready && hints.CanUndo
	case core.HistorySquashCommits:
		return ready && hints.CanSquash
	default:
		return single
	}
}

// historyRewriteTitle is the title of the dialog of the rewrite operation.
func historyRewriteTitle(lang i18n.Language, operation string) string {
	switch operation {
	case core.HistoryUndoCommit:
		return i18n.Shared(lang, "git.undoCommit")
	case core.HistoryEditCommitMessage:
		return i18n.Shared(lang, "git.editCommitMessage")
	case core.HistorySquashCommits:
		return i18n.Shared(lang, "git.squashCommits")
	default:
		return i18n.Shared(lang, "git.deleteCommit")
	}
}

// historyRewriteAction is the label of the button that writes the rewrite operation.
func historyRewriteAction(lang i18n.Language, operation string) string {
	if operation == core.HistoryEditCommitMessage {
		return i18n.Shared(lang, "git.saveCommitMessage")
	}
	return historyRewriteTitle(lang, operation)
}

// historyRewriteImpact says what the reviewed rewrite operation of count commits does.
func historyRewriteImpact(lang i18n.Language, operation string, count int) string {
	switch operation {
	case core.HistoryUndoCommit:
		return i18n.Shared(lang, "git.historyReview.undoCommit")
	case core.HistoryEditCommitMessage:
		return i18n.Shared(lang, "git.historyReview.editCommitMessage")
	case core.HistorySquashCommits:
		return i18n.SharedFormat(lang, "git.historyReview.squashCommits", map[string]string{"count": strconv.Itoa(count)})
	default:
		return i18n.Shared(lang, "git.historyReview.deleteCommit")
	}
}

// drawHistoryDialogs declares the dialogs of the history actions that are open.
func (a *App) drawHistoryDialogs(p *project) {
	h := &p.gitHistory
	if h.rewrite.open {
		a.drawHistoryRewriteDialog(p)
	}
	if h.confirm.open {
		a.drawHistoryConfirmDialog(p)
	}
	if h.partialCherryPick.open {
		a.drawPartialCherryPickDialog(p)
	}
	if h.reset.open {
		a.drawHistoryResetDialog(p)
	}
	if h.integrate.open {
		a.drawRefIntegrateDialog(p)
	}
	if h.conflicts.open {
		a.drawGitConflictDialog(p)
	}
}

// drawHistoryRewriteDialog declares the review of a rewrite: what it does, the reasons Core
// refuses it, every commit whose identity changes, oldest first, and the message an edit or a
// squash writes. A write that failed after its recovery point shows where the old history is.
func (a *App) drawHistoryRewriteDialog(p *project) {
	r := &p.gitHistory.rewrite
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	open := true
	spec := ui.ModalSpec{Description: i18n.Shared(lang, "git.historyReview.description"), Width: reviewDialogWidth, Height: reviewDialogHeight}
	closed := ui.Modal(&open, historyRewriteTitle(lang, r.operation), spec, func() {
		ui.Column().Fill().Gap(8).Children(func() {
			if r.err != "" {
				ui.Paragraph(r.err, 4).FontSize(size).Color(a.theme.Danger)
			}
			switch {
			case r.recovery != nil:
				a.drawHistoryRecovery(p)
			case r.busy && !r.loaded:
				a.gitEmpty(i18n.Shared(lang, "git.historyReview.loading"))
			case r.busy:
				a.gitEmpty(i18n.Shared(lang, "git.historyReview.running"))
			case !r.loaded:
			case !r.preview.Allowed:
				// Core's reasons are its own diagnostics, shown as it words them.
				for _, blocker := range r.preview.Blockers {
					ui.Paragraph(blocker.Message, 3).FontSize(size).Color(a.theme.Danger)
				}
			default:
				a.drawHistoryPreview(p)
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
			open = false
		}
		if r.stale {
			if ui.Button(i18n.Shared(lang, "git.historyReview.reload")).Outline().Disabled(r.busy).Clicked() {
				ui.After(func() { a.reloadHistoryRewrite(p) })
			}
		}
		if r.recovery != nil {
			if ui.Button(i18n.Shared(lang, "git.historyReview.copyRecovery")).Outline().Clicked() {
				ui.After(func() { a.copyRecoveryReference(p) })
			}
			return
		}
		apply := ui.Button(historyRewriteAction(lang, r.operation)).Primary().Disabled(!r.historyRewritable())
		if r.operation == core.HistoryDeleteCommit {
			apply = apply.Danger()
		}
		if apply.Clicked() {
			ui.After(func() { a.runHistoryRewrite(p) })
		}
	})
	if closed || !open {
		ui.After(func() { a.closeHistoryRewrite(p) })
	}
}

// drawHistoryPreview declares an allowed preview: what the rewrite does, the commits it rebuilds
// and the message an edit or a squash writes.
func (a *App) drawHistoryPreview(p *project) {
	r := &p.gitHistory.rewrite
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	affected := r.preview.AffectedCommits
	ui.Paragraph(historyRewriteImpact(lang, r.operation, len(r.preview.SelectedCommits)), 4).FontSize(size)
	ui.Text(i18n.SharedFormat(lang, "git.historyReview.affected", map[string]string{"count": strconv.Itoa(len(affected))})).FontSize(size).Weight(gfx.WeightMedium)
	list := ui.List(&r.list, len(affected), func(row ui.ListRow) {
		commit := affected[row.Index]
		row.Element.FillWidth().Height(reviewRowHeight).Items(ui.Center).Gap(8).PadX(8).Children(func() {
			ui.Text(shortHash(commit.Hash)).Mono().FontSize(size).Color(a.colors.Accent).Width(64).Shrink(0)
			ui.Text(firstLine(commit.Message)).FontSize(size).Ellipsis().Grow(1)
		})
	}).Scrollbars()
	if !historyTakesMessage(r.operation) {
		list.Grow(1)
		return
	}
	list.Height(float32(min(len(affected), 6)+1) * reviewRowHeight).Shrink(0)
	label := i18n.Shared(lang, "git.log.commitMessage")
	ui.Text(label).FontSize(size).Weight(gfx.WeightMedium)
	ui.TextArea(&r.message, label, label).FillWidth().Grow(1)
}

// drawHistoryRecovery declares what a write that failed after its recovery point left, and the
// reference that keeps the old history.
func (a *App) drawHistoryRecovery(p *project) {
	result := p.gitHistory.rewrite.recovery
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	ui.Paragraph(historyRecoveryOutcome(lang, result), 4).FontSize(size)
	ui.Paragraph(i18n.Shared(lang, "git.historyReview.recovery"), 3).FontSize(size).Color(a.colors.Subtle)
	ui.Text(i18n.SharedFormat(lang, "native.recoveryReference", map[string]string{"arg1": result.RecoveryReference})).Mono().FontSize(size)
}

// drawHistoryConfirmDialog declares the confirmation of a cherry-pick or a revert.
func (a *App) drawHistoryConfirmDialog(p *project) {
	h := &p.gitHistory
	lang := a.language()
	hash, subject := shortHash(h.confirm.revision), h.confirm.subject
	title := i18n.Shared(lang, "git.cherryPickCommit")
	description := i18n.SharedFormat(lang, "git.cherryPickCommitConfirm", map[string]string{"hash": hash, "message": subject})
	action := i18n.Shared(lang, "native.cherryPick")
	if h.confirm.operation == gitOperationRevert {
		title = i18n.Shared(lang, "git.revertCommit")
		description = i18n.SharedFormat(lang, "git.revertCommitConfirm", map[string]string{"hash": hash, "message": subject})
		action = i18n.Shared(lang, "native.revert")
	}
	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Description: description, Width: 460}, nil, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
			open = false
		}
		if ui.Button(action).Primary().Disabled(p.historyBusy()).Clicked() {
			ui.After(func() { a.runCherryPick(p) })
		}
	})
	if closed || !open {
		ui.After(func() { h.confirm.open = false })
	}
}

// drawHistoryResetDialog declares the reset of the current branch to a commit, with its mode.
func (a *App) drawHistoryResetDialog(p *project) {
	h := &p.gitHistory
	lang := a.language()
	busy := p.historyBusy()
	open := true
	description := i18n.SharedFormat(lang, "git.resetToCommitPrompt", map[string]string{"hash": shortHash(h.reset.revision)})
	closed := ui.Modal(&open, i18n.Shared(lang, "git.resetToCommit"), ui.ModalSpec{Description: description, Width: 460}, func() {
		ui.Column().FillWidth().Gap(4).Children(func() {
			for _, mode := range historyResetModes {
				button := ui.Button(historyResetModeText(lang, mode)).Primary().FillWidth().Disabled(busy)
				if h.reset.mode != mode {
					button = button.Ghost()
				}
				if button.Clicked() {
					ui.After(func() {
						if !p.historyBusy() {
							h.reset.mode = mode
						}
					})
				}
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
			open = false
		}
		reset := ui.Button(i18n.Shared(lang, "native.reset")).Primary().Disabled(busy)
		if h.reset.mode == core.GitResetHard {
			reset = reset.Danger()
		}
		if reset.Clicked() {
			ui.After(func() { a.runHistoryReset(p) })
		}
	})
	if closed || !open {
		ui.After(func() { h.reset.open = false })
	}
}

// historyResetModeText is the label of the reset mode.
func historyResetModeText(lang i18n.Language, mode core.GitResetMode) string {
	switch mode {
	case core.GitResetSoft:
		return i18n.Shared(lang, "git.resetSoft")
	case core.GitResetHard:
		return i18n.Shared(lang, "git.resetHard")
	default:
		return i18n.Shared(lang, "git.resetMixed")
	}
}

// drawGitOperationBanner declares the merge, cherry-pick, revert or rebase Git holds active:
// what it is, the step of a rebase, the conflicts left, and continue, skip and abort.
func (a *App) drawGitOperationBanner(p *project) {
	if !p.historyOperationShown() {
		return
	}
	op := p.gitHistory.operation
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	busy := p.historyBusy()
	conflicts := len(op.ConflictedPaths)
	title, resume := historyOperationTexts(lang, op.Kind)
	waiting := p.waitingPushAt(p.historyOperationRoot())
	if waiting != nil {
		resume = i18n.Shared(lang, "desktop.pushUpdate.continueAndPush")
	}
	ui.Column().FillWidth().Shrink(0).Gap(4).PadX(8).PadY(4).Children(func() {
		ui.Text(title).FontSize(size).Weight(gfx.WeightMedium)
		if op.Step != nil && op.Total != nil {
			ui.Text(i18n.SharedFormat(lang, "git.operationStep", map[string]string{"step": strconv.Itoa(*op.Step), "total": strconv.Itoa(*op.Total)})).FontSize(size).Color(a.colors.Subtle)
		}
		if waiting != nil {
			ui.Paragraph(i18n.SharedFormat(lang, "desktop.pushUpdate.waiting", map[string]string{"upstream": waiting.push.upstream}), 2).FontSize(size).Color(a.colors.Subtle)
		}
		if conflicts == 0 && len(p.gitHistory.markerPaths) == 0 {
			ui.Paragraph(i18n.Shared(lang, "git.conflictsResolved"), 2).FontSize(size).Color(a.colors.Subtle)
		} else {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Icon(icons.GitCompare).Size(14, 14).Color(a.colors.Warning).Shrink(0)
				label := i18n.SharedFormat(lang, "desktop.gitConflicts.files", map[string]string{"count": strconv.Itoa(conflicts)})
				if conflicts == 0 {
					label = i18n.SharedFormat(lang, "desktop.gitConflicts.stagedFiles", map[string]string{"count": strconv.Itoa(len(p.gitHistory.markerPaths))})
				}
				ui.Text(label).FontSize(size).Ellipsis().Grow(1).MinWidth(0)
				ui.Part("resolveConflicts")
				if ui.Button(i18n.Shared(lang, "desktop.gitConflicts.resolve")).Small().Outline().Disabled(p.remote != nil).Clicked() {
					ui.After(func() { a.showGitConflicts(p) })
				}
			})
		}
		if op.Kind != "" {
			ui.Row().FillWidth().Gap(6).Children(func() {
				if ui.Button(resume).Primary().Disabled(busy || conflicts > 0).Clicked() {
					ui.After(func() { a.controlGitOperation(p, core.GitOperationContinue) })
				}
				if op.Kind == gitOperationRebase {
					if ui.Button(i18n.Shared(lang, "git.skipCommit")).Outline().Disabled(busy).Clicked() {
						ui.After(func() { a.controlGitOperation(p, core.GitOperationSkip) })
					}
				}
				if ui.Button(i18n.Shared(lang, "git.abort")).Danger().Outline().Disabled(busy).Clicked() {
					ui.After(func() { a.controlGitOperation(p, core.GitOperationAbort) })
				}
			})
		}
	})
	ui.Divider()
}

// historyOperationTexts are the banner title and the continue button of the active operation kind.
func historyOperationTexts(lang i18n.Language, kind string) (title, resume string) {
	switch kind {
	case "":
		return i18n.Shared(lang, "desktop.gitConflicts.unresolvedTitle"), ""
	case gitOperationMerge:
		return i18n.Shared(lang, "git.mergeInProgress"), i18n.Shared(lang, "git.continueMerge")
	case gitOperationCherryPick:
		return i18n.Shared(lang, "git.cherryPickInProgress"), i18n.Shared(lang, "git.continueCherryPick")
	case gitOperationRevert:
		return i18n.Shared(lang, "git.revertInProgress"), i18n.Shared(lang, "git.continueRevert")
	default:
		return i18n.Shared(lang, "git.rebaseInProgress"), i18n.Shared(lang, "git.continueRebase")
	}
}
