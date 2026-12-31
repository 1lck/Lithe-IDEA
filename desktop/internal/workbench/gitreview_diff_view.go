package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file declares the dialogs of the Git review: the annotation (blame) dialog, the listing
// of an untracked directory and the rollback confirmation, with the helpers the Diff tab shares
// for its line numbers. State and actions are in gitreview.go; the Diff tab is declared in
// difftab_view.go.

// reviewOverlays declares the review dialogs of the project that are open. They paint over
// the workbench like the other Git dialogs.
func (a *App) reviewOverlays(p *project) {
	r := &p.review
	if r.blame.open {
		a.drawBlameDialog(p)
	}
	if r.untracked.open {
		a.drawUntrackedDialog(p)
	}
	if r.rollback.open {
		a.drawRollbackDialog(p)
	}
	if r.push.open {
		a.drawPushDialog(p)
	}
	if r.workspacePush.open {
		a.drawWorkspacePushDialog(p)
	}
	if r.tools.open {
		a.drawToolsDialog(p)
	}
	if p.rebase.open {
		a.drawRebaseDialog(p)
	}
	if p.patch.open {
		a.drawGitPatchDialog(p)
	}
	if p.remotes.open {
		a.drawGitRemotesDialog(p)
	}
	if p.tracking.open {
		a.drawGitTrackingDialog(p)
	}
	if p.reflog.open {
		a.drawGitReflogDialog(p)
	}
	if p.hooks.open {
		a.drawGitHooksDialog(p)
	}
	a.drawHistoryDialogs(p)
}

// shortHash is the first seven characters of hash, the way Git abbreviates a commit.
func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// lineNumber is a line number as the diff's gutter shows it, empty for none.
func lineNumber(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

// --- Blame ---

// drawBlameDialog declares the annotations of one file: for every line the short commit, its
// author and date, and the line's text.
func (a *App) drawBlameDialog(p *project) {
	b := &p.review.blame
	open := true
	title := i18n.SharedFormat(a.language(), "desktop.gitReview.blameTitle", map[string]string{"file": b.path})
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: reviewDialogWidth, Height: reviewDialogHeight}, func() {
		switch {
		case b.loading:
			a.gitEmpty(i18n.Shared(a.language(), "git.loadingDiff"))
		case b.err != "":
			ui.Paragraph(b.err, 4).Color(a.theme.Danger)
		case len(b.lines) == 0:
			a.gitEmpty(i18n.Shared(a.language(), "desktop.vcs.annotate.empty"))
		default:
			size := a.theme.Metrics.FontSizeS
			hashWidth, whenWidth := float32(64), float32(84)
			if len(b.displayRevs) > 0 {
				hashWidth = 72
			}
			if len(b.dateTexts) > 0 {
				whenWidth = 132
			}
			ui.List(&b.list, len(b.lines), func(row ui.ListRow) {
				line := b.lines[row.Index]
				text := ""
				if line.Line-1 < len(b.text) && line.Line >= 1 {
					text = b.text[line.Line-1]
				}
				uncommitted := line.Uncommitted()
				if b.isProvider {
					uncommitted = line.Hash == ""
				}
				hash, who, when := line.Hash, line.AuthorName, ""
				if uncommitted {
					hash, who = "", i18n.Shared(a.language(), "git.blame.uncommitted")
				} else {
					if row.Index < len(b.displayRevs) && b.displayRevs[row.Index] != "" {
						hash = b.displayRevs[row.Index]
					} else {
						hash = shortHash(hash)
					}
					if row.Index < len(b.dateTexts) && b.dateTexts[row.Index] != "" {
						when = b.dateTexts[row.Index]
					} else {
						when = blameDate(line)
					}
				}
				row.Element.FillWidth().Height(reviewRowHeight).Items(ui.Center).Gap(8).PadX(8).Children(func() {
					ui.Text(hash).Mono().FontSize(size).Color(a.colors.Accent).Ellipsis().Width(hashWidth).Shrink(0)
					ui.Text(who).FontSize(size).Color(a.colors.Subtle).Ellipsis().Width(140).Shrink(0)
					ui.Text(when).FontSize(size).Color(a.colors.Subtle).Ellipsis().Width(whenWidth).Shrink(0)
					ui.Text(strconv.Itoa(line.Line)).Mono().FontSize(size).Color(a.colors.Subtle).Width(40).Shrink(0).TextEnd()
					ui.Text(text).Mono().FontSize(size).Ellipsis().Grow(1)
				})
			}).Scrollbars().Grow(1).FillWidth().Background(a.colors.Editor)
		}
	}, func() {
		if ui.Button(i18n.Shared(a.language(), "desktop.gitReview.close")).Outline().Clicked() {
			open = false
		}
	})
	if closed || !open {
		ui.After(func() { b.open = false; b.gen++ })
	}
}

// --- Untracked directory ---

// drawUntrackedDialog declares the listing of one level of a summarized untracked directory.
// A subdirectory opens, a file can be staged on its own.
func (a *App) drawUntrackedDialog(p *project) {
	u := &p.review.untracked
	if len(u.trail) == 0 {
		return
	}
	busy := u.busy()
	directory := u.trail[len(u.trail)-1]
	open := true
	title := i18n.SharedFormat(a.language(), "desktop.gitReview.untrackedTitle", map[string]string{"path": directory})
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: 620, Height: 440, NoClose: u.staging}, func() {
		switch {
		case u.loading:
			a.gitEmpty(i18n.Shared(a.language(), "git.loadingDiff"))
		case u.err != "":
			ui.Paragraph(u.err, 4).Color(a.theme.Danger)
		default:
			ui.List(&u.list, len(u.changes), func(row ui.ListRow) {
				change := u.changes[row.Index]
				folder := len(change.Path) > 0 && change.Path[len(change.Path)-1] == '/'
				rowBox := row.Element.FillWidth().Height(reviewRowHeight + 4).Items(ui.Center).Gap(8).PadX(8).Disabled(busy)
				rowBox.Children(func() {
					label := ui.Text(change.Path).Ellipsis().Grow(1)
					if busy {
						label.Color(a.colors.Subtle)
					}
					if folder {
						ui.Text(strconv.Itoa(change.UntrackedFileCount)).Muted().Shrink(0)
						if ui.Button(a.text.Commit.StageFile(change.Path)).Ghost().Disabled(busy).Clicked() && !busy {
							ui.After(func() { a.stageUntracked(p, change) })
						}
						return
					}
					if ui.Button(a.text.Commit.StageFile(change.Path)).Ghost().Disabled(busy).Clicked() && !busy {
						ui.After(func() { a.stageUntracked(p, change) })
					}
				})
				if folder && !busy && row.Element.Clicked() {
					ui.After(func() { a.enterUntracked(p, change.Path) })
				}
			}).Scrollbars().Grow(1).FillWidth()
		}
	}, func() {
		if len(u.trail) > 1 && ui.Button("..").Outline().Disabled(busy).Clicked() && !busy {
			ui.After(func() { a.leaveUntracked(p) })
		}
		if ui.Button(i18n.Shared(a.language(), "desktop.gitReview.close")).Outline().Disabled(u.staging).Clicked() && !u.staging {
			open = false
		}
	})
	if (closed || !open) && !u.staging {
		ui.After(func() { a.closeUntracked(p) })
	}
}

// --- Rollback ---

// drawRollbackDialog declares the confirmation of a rollback: what is rolled back, and the
// choice to delete the local copies of added files.
func (a *App) drawRollbackDialog(p *project) {
	r := &p.review.rollback
	open := true
	lang := a.language()
	count := strconv.Itoa(len(r.changes))
	var noSteps bool
	closed := ui.Modal(&open, i18n.Shared(lang, "git.rollback.title"), ui.ModalSpec{Width: 520,
		Description: i18n.SharedFormat(lang, "git.rollbackPathsConfirm", map[string]string{"count": count}),
		NoClose:     r.busy}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Paragraph(i18n.Shared(lang, "git.rollback.warning"), 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			for _, change := range r.changes {
				ui.Text(change.Path).Ellipsis()
			}
			if r.busy {
				shown := r.deleteAdded
				ui.Part("delete-added-disabled")
				ui.Checkbox(&shown, i18n.Shared(lang, "git.rollback.deleteAdded")).Disabled(true)
			} else {
				deleteAdded := r.deleteAdded
				ui.Part("delete-added")
				if ui.Checkbox(&deleteAdded, i18n.Shared(lang, "git.rollback.deleteAdded")).Changed() {
					a.setRollbackDeleteAdded(p, deleteAdded)
					if canvas := ui.Canvas(); canvas != nil {
						canvas.RequestFrame()
					}
				}
			}
			noSteps = r.planned && r.plannedDeleteAdded == r.deleteAdded && len(r.plannedSteps) == 0
			if noSteps {
				ui.Paragraph(i18n.Shared(lang, "desktop.gitReview.rollbackNoSteps"), 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Disabled(r.busy).Clicked() && !r.busy {
			open = false
		}
		confirmDisabled := r.busy || noSteps
		if ui.Button(i18n.Shared(lang, "git.rollback.confirm")).Danger().Disabled(confirmDisabled).Clicked() && !confirmDisabled {
			ui.After(func() { a.runRollback(p) })
		}
	})
	if (closed || !open) && !r.busy {
		ui.After(func() { a.closeRollbackDialog(p) })
	}
}
