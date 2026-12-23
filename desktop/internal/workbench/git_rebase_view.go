package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// drawRebaseDialog declares the Rebase from Here dialog: the commits the preview replays, each
// with the action the user chose, or the reasons Core refuses the rebase. State and the calls
// are in git_rebase.go.
func (a *App) drawRebaseDialog(p *project) {
	r := &p.rebase
	lang := a.language()
	open := true
	description := i18n.SharedFormat(lang, "desktop.rebase.description", map[string]string{"hash": shortHash(r.base)})
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.rebase.title"), ui.ModalSpec{Description: description, Width: reviewDialogWidth, Height: reviewDialogHeight, NoClose: r.busy}, func() {
		ui.Column().Fill().Gap(8).Children(func() {
			if r.err != "" {
				ui.Paragraph(r.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
			switch {
			case r.editMode != rebaseEditNone:
				a.drawRebaseEditor(p)
			case r.previewBusy || r.busy:
				a.gitEmpty(i18n.Shared(lang, "desktop.rebase.loading"))
			case !r.preview.Allowed && len(r.preview.Blockers) > 0:
				for _, blocker := range r.preview.Blockers {
					ui.Paragraph(blocker.Message, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
				}
			case len(r.preview.Commits) == 0:
				a.gitEmpty(i18n.Shared(lang, "desktop.rebase.empty"))
			default:
				if r.planErr != "" {
					ui.Paragraph(r.planErr, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
				} else if r.planReady && r.plan.Issue != nil {
					ui.Paragraph(rebasePlanIssueText(lang, *r.plan.Issue), 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
				}
				if r.planReady && r.planErr == "" {
					ui.Text(i18n.SharedFormat(lang, "desktop.rebase.outputCommits", map[string]string{"count": strconv.Itoa(r.plan.OutputCommitCount)})).FontSize(a.theme.Metrics.FontSizeS).Muted()
				}
				a.drawRebaseRows(p)
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.close")).Outline().Disabled(r.busy).Clicked() {
			open = false
		}
		startable := !r.busy && !r.previewBusy && r.editMode == rebaseEditNone && r.preview.Allowed && len(r.preview.Commits) > 0 && r.planReady && r.plan.Issue == nil
		if ui.Button(i18n.Shared(lang, "desktop.rebase.start")).Primary().Disabled(!startable).Clicked() {
			ui.After(func() { a.startRebase(p) })
		}
	})
	if (closed || !open) && !r.busy {
		ui.After(func() { a.closeRebase(p) })
	}
}

// drawRebaseRows declares the commits of the preview, oldest first as they replay. A click on
// an action walks it through the actions in turn; reword and squash open the message editor
// first, and the action is kept when that editor is cancelled.
func (a *App) drawRebaseRows(p *project) {
	r := &p.rebase
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	ui.List(&r.list, len(r.order), func(row ui.ListRow) {
		commit, ok := r.commitByHash(r.order[row.Index])
		if !ok {
			return
		}
		action := r.actions[commit.Hash]
		row.Element.FillWidth().Height(reviewRowHeight + 6).Items(ui.Center).Gap(8).PadX(8).Children(func() {
			if ui.Button(i18n.Shared(lang, "desktop.rebase.moveUp")).Ghost().Shrink(0).Disabled(row.Index == 0).Clicked() {
				hash := commit.Hash
				ui.After(func() { a.moveRebaseCommit(p, hash, -1) })
			}
			if ui.Button(i18n.Shared(lang, "desktop.rebase.moveDown")).Ghost().Shrink(0).Disabled(row.Index == len(r.order)-1).Clicked() {
				hash := commit.Hash
				ui.After(func() { a.moveRebaseCommit(p, hash, 1) })
			}
			if ui.Button(rebaseActionText(lang, action)).Outline().MinWidth(108).Shrink(0).Clicked() {
				next := nextRebaseAction(action)
				if next == "reword" || next == "squash" {
					ui.After(func() { a.openRebaseMessage(p, commit, next) })
				} else {
					ui.After(func() { a.setRebaseAction(p, commit.Hash, next) })
				}
			}
			hashColor := a.colors.Accent
			if r.planReady && r.plan.Issue != nil && r.plan.Issue.Hash != nil && *r.plan.Issue.Hash == commit.Hash {
				hashColor = a.theme.Danger
			}
			ui.Text(shortHash(commit.Hash)).Mono().FontSize(size).Color(hashColor).Width(64).Shrink(0)
			ui.Text(firstLine(r.stepMessage(row.Index, commit))).FontSize(size).Ellipsis().Grow(1)
		})
	}).Grow(1).Scrollbars()
}

// drawRebaseEditor declares the message editor of the dialog: the message of a reword or a
// squash, or the amended message of a commit a session paused at an edit.
func (a *App) drawRebaseEditor(p *project) {
	r := &p.rebase
	lang := a.language()
	title := i18n.Shared(lang, "desktop.rebase.messageTitle")
	if r.editMode == rebaseEditAmend {
		title = i18n.Shared(lang, "desktop.rebase.amendTitle")
	}
	ui.Column().Fill().Gap(8).Children(func() {
		ui.Text(title).Weight(gfx.WeightMedium)
		if r.editErr != "" {
			ui.Paragraph(r.editErr, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
		}
		if ui.TextArea(&r.message, title, title).FillWidth().Grow(1).Disabled(r.busy).Changed() {
			r.editErr = ""
			if canvas := ui.Canvas(); canvas != nil {
				canvas.RequestFrame()
			}
		}
		ui.Row().FillWidth().Shrink(0).Gap(6).Children(func() {
			ui.Spacer()
			if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Disabled(r.busy).Clicked() {
				ui.After(func() { a.cancelRebaseMessage(p) })
			}
			applyDisabled := r.busy ||
				((r.editMode == rebaseEditAmend || (r.editMode == rebaseEditPlan && r.editAction == "reword")) &&
					strings.TrimSpace(r.message.Text()) == "")
			if ui.Button(i18n.Shared(lang, "desktop.rebase.messageApply")).Primary().Disabled(applyDisabled).Clicked() {
				ui.After(func() { a.confirmRebaseMessage(p) })
			}
		})
	})
}

// indexOfAction is the position of action in rebaseActions, 0 for an unknown one.
func indexOfAction(action string) int {
	for i, a := range rebaseActions {
		if a == action {
			return i
		}
	}
	return 0
}

// drawRebaseBanner declares the rebase the repository holds while it is not finished: its
// status, the conflicted files, and the controls Core allows.
func (a *App) drawRebaseBanner(p *project) {
	s := p.rebase.session
	if s == nil || rebaseDone(s.Status) {
		return
	}
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	busy := p.rebase.busy
	ui.Column().FillWidth().Shrink(0).Gap(4).PadX(8).PadY(4).Children(func() {
		ui.Text(i18n.SharedFormat(lang, "desktop.rebase.status", map[string]string{"status": s.Status})).FontSize(size).Weight(gfx.WeightMedium)
		if n := len(s.ConflictedPaths); n > 0 {
			ui.Text(i18n.SharedFormat(lang, "desktop.rebase.conflicts", map[string]string{"count": strconv.Itoa(n)})).FontSize(size).Color(a.theme.Danger)
		}
		ui.Row().FillWidth().Gap(6).Children(func() {
			if ui.Button(i18n.Shared(lang, "desktop.rebase.continue")).Primary().Disabled(busy || !s.CanContinue).Clicked() {
				ui.After(func() { a.controlRebase(p, "continue") })
			}
			if ui.Button(i18n.Shared(lang, "desktop.rebase.skip")).Outline().Disabled(busy || !s.CanSkip).Clicked() {
				ui.After(func() { a.controlRebase(p, "skip") })
			}
			if ui.Button(i18n.Shared(lang, "desktop.rebase.abort")).Danger().Outline().Disabled(busy || !s.CanAbort).Clicked() {
				ui.After(func() { a.controlRebase(p, "abort") })
			}
			if s.Status == "edit" && s.CurrentMessage != nil {
				if ui.Button(i18n.Shared(lang, "desktop.rebase.amend")).Outline().Disabled(busy).Clicked() {
					ui.After(func() { a.openRebaseAmend(p) })
				}
			}
		})
	})
	ui.Divider()
}

// rebasePlanIssueText formats a Core git.rebasePlanPreview issue for inline display.
func rebasePlanIssueText(lang i18n.Language, issue core.RebasePlanIssue) string {
	hash := ""
	if issue.Hash != nil {
		hash = shortHash(*issue.Hash)
	}
	switch issue.Code {
	case "missingPrecedingCommit":
		return i18n.SharedFormat(lang, "desktop.rebase.issue.missingPrecedingCommit", map[string]string{"hash": hash})
	case "emptyRewordMessage":
		return i18n.SharedFormat(lang, "desktop.rebase.issue.emptyRewordMessage", map[string]string{"hash": hash})
	case "emptySquashMessage":
		return i18n.SharedFormat(lang, "desktop.rebase.issue.emptySquashMessage", map[string]string{"hash": hash})
	case "invalidMessage":
		if issue.Hash == nil {
			return i18n.Shared(lang, "desktop.rebase.issue.planTooLarge")
		}
		return i18n.SharedFormat(lang, "desktop.rebase.issue.invalidMessage", map[string]string{"hash": hash})
	default:
		return i18n.Shared(lang, "desktop.rebase.issue.invalid")
	}
}

// rebaseActionText is the button text of a rebase plan action.
func rebaseActionText(lang i18n.Language, action string) string {
	switch action {
	case "reword":
		return i18n.Shared(lang, "desktop.rebase.action.reword")
	case "edit":
		return i18n.Shared(lang, "desktop.rebase.action.edit")
	case "squash":
		return i18n.Shared(lang, "desktop.rebase.action.squash")
	case "fixup":
		return i18n.Shared(lang, "desktop.rebase.action.fixup")
	case "drop":
		return i18n.Shared(lang, "desktop.rebase.action.drop")
	default:
		return i18n.Shared(lang, "desktop.rebase.action.pick")
	}
}
