package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the Reflog dialog: the moves of HEAD, newest first, each with its commit,
// what moved HEAD there and when, and the commits only the reflog keeps marked; and the buttons
// that open a new branch, a checkout or a reset on the chosen commit. State and actions are in
// git_reflog.go.

const (
	gitReflogDialogWidth  = 780
	gitReflogListHeight   = 340
	gitReflogRowHeight    = 30
	gitReflogHashWidth    = 72
	gitReflogActionWidth  = 130
	gitReflogLostTagWidth = 96
)

// drawGitReflogDialog declares the Reflog modal.
func (a *App) drawGitReflogDialog(p *project) {
	s, lang := &p.reflog, a.language()
	open := true
	spec := ui.ModalSpec{Description: i18n.Shared(lang, "desktop.gitReflog.description"), Width: gitReflogDialogWidth}
	entry, picked := s.selectedEntry()
	busy := a.gitReflogBusy(p)
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.gitReflog.title"), spec, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if len(s.repos) > 1 {
				labelOf := func(i int) string { return s.repos[i].name }
				if busy {
					// Use a separate identity bound to a local copy so an open repository popup
					// closes immediately when loading or an overlapping Git write starts.
					shown := s.repo
					ui.Part("repo-disabled")
					ui.Select(&shown, pullChoices(len(s.repos)), labelOf).Label(a.text.Sync.Pull.Repository).FillWidth().Disabled(true)
				} else {
					repo := s.repo
					ui.Part("repo")
					ui.Select(&repo, pullChoices(len(s.repos)), labelOf).Label(a.text.Sync.Pull.Repository).FillWidth()
					if repo != s.repo {
						a.selectGitReflogRepository(p, repo)
					}
				}
			}
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				label := i18n.SharedFormat(lang, "desktop.gitReflog.lostOnly", map[string]string{"count": strconv.Itoa(s.lostCount())})
				if s.loading {
					shown := s.lostOnly
					ui.Part("lost-only-disabled")
					ui.Checkbox(&shown, label).Disabled(true)
				} else {
					ui.Part("lost-only")
					ui.Checkbox(&s.lostOnly, label)
				}
				ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
					Tooltip(i18n.Shared(lang, "desktop.gitReflog.lostHelp")).TooltipOn(ui.TooltipRight)
				ui.Spacer()
				if a.gitIconButton(i18n.Shared(lang, "desktop.gitReflog.refresh"), icons.RefreshCw, false, s.loading) && !s.loading {
					ui.After(func() { a.loadGitReflog(p) })
				}
				if a.gitIconButton(i18n.Shared(lang, "git.log.copyCommitHash"), icons.Copy, false, !picked) {
					label := i18n.Shared(lang, "git.log.copyCommitHash")
					ui.After(func() { a.copyRevisions([]string{entry.OID}, false, label) })
				}
			})
			a.drawGitReflogList(p)
			if s.reflog.Truncated {
				ui.Text(i18n.SharedFormat(lang, "desktop.gitReflog.truncated", map[string]string{"count": strconv.Itoa(len(s.reflog.Entries))})).
					FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
			if s.loadErr != "" {
				ui.Paragraph(i18n.SharedFormat(lang, "desktop.gitReflog.loadFailed", map[string]string{"reason": s.loadErr}), 3).
					FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "native.resetCurrentBranchToHere")).Outline().Disabled(!picked || busy).Clicked() && picked && !busy {
			ui.After(func() { a.runGitReflogAction(p, entry, gitReflogReset) })
		}
		if ui.Button(i18n.Shared(lang, "desktop.contextMenu.checkoutRevision")).Outline().Disabled(!picked || busy).Clicked() && picked && !busy {
			ui.After(func() { a.runGitReflogAction(p, entry, gitReflogCheckout) })
		}
		if ui.Button(i18n.Shared(lang, "native.newBranch.variant2")).Primary().Disabled(!picked || busy).Clicked() && picked && !busy {
			ui.After(func() { a.runGitReflogAction(p, entry, gitReflogNewBranch) })
		}
		if ui.Button(i18n.Shared(lang, "desktop.gitReflog.close")).Outline().Clicked() {
			ui.After(func() { a.closeGitReflog(p) })
		}
	})
	if closed {
		ui.After(func() { a.closeGitReflog(p) })
	}
}

// drawGitReflogList declares the entries the dialog shows: the commit's short hash, what moved
// HEAD there, the commit's subject with the rest of Git's message, the mark of a commit only the
// reflog keeps, and when HEAD moved. A click chooses an entry; a double click opens New Branch on
// it, the way to recover a lost commit.
func (a *App) drawGitReflogList(p *project) {
	s, lang := &p.reflog, a.language()
	busy := a.gitReflogBusy(p)
	shown := s.visible()
	frame := ui.Column().FillWidth().Height(gitReflogListHeight).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line)
	if len(shown) == 0 {
		frame.Center().Children(func() {
			message := i18n.Shared(lang, "desktop.gitReflog.empty")
			switch {
			case s.loading:
				message = i18n.Shared(lang, "desktop.gitReflog.loading")
			case s.lostOnly && len(s.reflog.Entries) > 0:
				message = i18n.Shared(lang, "desktop.gitReflog.noneLost")
			}
			a.gitEmpty(message)
		})
		return
	}
	frame.Children(func() {
		ui.List(&s.list, len(shown), func(row ui.ListRow) {
			index := shown[row.Index]
			entry := s.reflog.Entries[index]
			item := row.Element.FillWidth().Height(gitReflogRowHeight).PadX(10).Gap(10).Radius(4).Items(ui.Center).
				Hover(ui.Look{}.Background(a.colors.Hover))
			if index == s.selected {
				item = item.Background(a.colors.Active)
			}
			item.Children(func() {
				ui.Text(entry.ShortOID).Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Width(gitReflogHashWidth).Shrink(0)
				ui.Text(entry.Action).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(a.colors.Text).
					Ellipsis().Width(gitReflogActionWidth).Shrink(0)
				ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
					ui.Text(entry.Subject).Color(a.colors.Text).Ellipsis().Shrink(1)
					if entry.Description != "" && entry.Description != entry.Subject {
						ui.Text(entry.Description).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(2)
					}
				})
				if !entry.Referenced {
					ui.Text(i18n.Shared(lang, "desktop.gitReflog.lost")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning).
						Ellipsis().MaxWidth(gitReflogLostTagWidth).Shrink(0)
				}
				ui.Text(formatBlameDateTime(entry.Time)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
			})
			if item.DoubleClicked() && !busy {
				ui.After(func() {
					if a.gitReflogBusy(p) {
						return
					}
					s.selected = index
					a.runGitReflogAction(p, entry, gitReflogNewBranch)
				})
			} else if item.Clicked() && !busy {
				ui.After(func() {
					if !a.gitReflogBusy(p) {
						s.selected = index
					}
				})
			}
		}).Scrollbars().Pad(4).Fill().Label(i18n.Shared(lang, "desktop.gitReflog.title"))
	})
}
