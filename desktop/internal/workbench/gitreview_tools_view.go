package workbench

import (
	"path/filepath"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

// This file declares the Push dialog and the repositories dialog, and the menu that opens them,
// the Commit tool window's Stash tab and the Git tool window's Worktrees tab. State and actions are in gitreview_tools.go.

// pushTagIndexes number the choices of the Push dialog's tag select.
var pushTagIndexes = []int{0, 1, 2}

// drawGitReviewMenu declares the Git tools button of the Git tool window's stripe, with the
// menu that opens the Push dialog, the Stash and Shelf tabs, the Worktrees tab and the
// repositories.
func (a *App) drawGitReviewMenu(p *project) {
	r := &a.reviewMenu
	button, clicked := a.gitToolButton(i18n.Shared(a.language(), "desktop.gitReview.menuLabel"), icons.Ellipsis, r.open, !p.hasRepository())
	if clicked {
		r.open = !r.open
	}
	ui.Menu(button, &r.open, func(menu *ui.MenuItems) {
		menu.WidthRange(240, 320)
		if menu.Item(i18n.Shared(a.language(), "git.contextMenu.push")).Clicked() {
			ui.After(func() { a.openPush(p, surfaceMenu) })
		}
		if menu.Item(i18n.Shared(a.language(), "git.saved.stashes")).Clicked() {
			ui.After(a.showStashes)
		}
		if menu.Item(i18n.Shared(a.language(), "git.saved.shelves")).Clicked() {
			ui.After(a.showShelves)
		}
		if menu.Item(i18n.Shared(a.language(), "git.worktrees")).Clicked() {
			ui.After(a.showWorktrees)
		}
		if menu.Item(i18n.Shared(a.language(), "git.repositories")).Clicked() {
			ui.After(func() { a.openTools(p) })
		}
		if a.canManageGitTracking(p) && menu.Item(i18n.Shared(a.language(), "desktop.git.branchTracking")).Clicked() {
			ui.After(func() { a.openGitTracking(p, surfaceMenu, "") })
		}
		if a.canOpenGitReflog(p) && menu.Item(i18n.Shared(a.language(), "desktop.git.reflog")).Clicked() {
			ui.After(func() { a.openGitReflog(p, surfaceMenu) })
		}
		if a.canOpenGitHooks(p) && menu.Item(i18n.Shared(a.language(), "desktop.git.hooks")).Clicked() {
			ui.After(func() { a.openGitHooks(p, surfaceMenu) })
		}
	})
}

// reviewMenuState is the window's state of the Git tools menu.
type reviewMenuState struct{ open bool }

// drawPushDialog declares the Push dialog: the destination and the commits Core found, the
// tag policy, the choice a divergent destination needs and the force option, with Git's
// progress while the push runs.
func (a *App) drawPushDialog(p *project) {
	s := &p.review.push
	locked := s.busy || s.loading
	title := i18n.SharedFormat(a.language(), "git.pushDialog.title", map[string]string{"repository": p.name})
	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: 640, Height: 480, Description: i18n.Shared(a.language(), "git.pushDialog.description"), NoClose: s.busy}, func() {
		ui.Column().Fill().Gap(8).Children(func() {
			switch {
			case s.loading && !s.hasPrev:
				a.gitEmpty(i18n.Shared(a.language(), "git.pushDialog.loading"))
				return
			case s.err != "":
				ui.Paragraph(s.err, 4).Color(a.theme.Danger)
				return
			}
			pv := s.preview
			bp := pv.BranchProtection
			forceBlocked := bp != nil && (bp.BlockForcePush || bp.BlockDirectPush)
			directBlocked := bp != nil && bp.BlockDirectPush
			if forceBlocked {
				s.force = false
			}
			destination := pv.Remote + "/" + pv.RemoteBranch
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
				ui.Text(pv.LocalBranch).Weight(600).Shrink(0)
				ui.Text("→").Muted().Shrink(0)
				ui.Text(destination).Ellipsis().Shrink(1)
				if pv.CreatesRemoteBranch {
					ui.Text(i18n.Shared(a.language(), "git.pushDialog.createsRemoteBranch")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Accent).Shrink(0)
				}
			})
			if pv.TargetKind == "divergent" {
				upstream := ""
				if pv.Upstream != nil {
					upstream = *pv.Upstream
				}
				ui.Paragraph(i18n.SharedFormat(a.language(), "git.pushDialog.divergentWarning", map[string]string{"branch": pv.LocalBranch, "upstream": upstream}), 3).
					FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
				ui.Row().FillWidth().Shrink(0).Gap(8).Children(func() {
					publish := s.target == core.PushTargetPublish
					if ui.Checkbox(&publish, i18n.SharedFormat(a.language(), "git.pushDialog.publishSameName", map[string]string{"remote": pv.Remote, "branch": pv.LocalBranch})).Disabled(locked).Clicked() && !locked && s.target != core.PushTargetPublish {
						ui.After(func() {
							if a.project != p || !s.open || s.busy || s.loading {
								return
							}
							s.target = core.PushTargetPublish
							a.loadPush(p)
						})
					}
					toUpstream := s.target == core.PushTargetUpstream
					if ui.Checkbox(&toUpstream, i18n.SharedFormat(a.language(), "git.pushDialog.pushToUpstream", map[string]string{"branch": upstream})).Disabled(locked).Clicked() && !locked && s.target != core.PushTargetUpstream {
						ui.After(func() {
							if a.project != p || !s.open || s.busy || s.loading {
								return
							}
							s.target = core.PushTargetUpstream
							a.loadPush(p)
						})
					}
				})
			}
			if len(pv.Commits) == 0 && !pv.CreatesRemoteBranch {
				ui.Text(i18n.Shared(a.language(), "git.pushDialog.noCommits")).Muted()
			}
			size := a.theme.Metrics.FontSizeS
			ui.Scroll().Scrollbars().Grow(1).FillWidth().Children(func() {
				for _, commit := range pv.Commits {
					ui.Key(commit.Hash)
					ui.Row().FillWidth().Height(reviewRowHeight + 2).Items(ui.Center).Gap(8).PadX(4).Children(func() {
						ui.Text(commit.ShortHash).Mono().FontSize(size).Color(a.colors.Accent).Shrink(0)
						ui.Text(commit.Subject).Ellipsis().Grow(1)
						ui.Text(commit.AuthorName).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(0).MaxWidth(160)
					})
				}
				if pv.HasMore {
					ui.Text(i18n.Shared(a.language(), "git.pushDialog.moreCommits")).FontSize(size).Muted()
				}
			})
			if directBlocked {
				patterns := matchedProtectionPatterns(bp.MatchedRules, func(m core.BranchProtectionMatch) bool {
					return m.BlockDirectPush
				})
				ui.Paragraph(i18n.SharedFormat(a.language(), "desktop.git.branchProtection.directPushBlocked", map[string]string{
					"branch":   pv.RemoteBranch,
					"patterns": patterns,
				}), 3).FontSize(size).Color(a.theme.Danger)
			}
			// Keep the restriction visible even when the options row has little space.
			if forceBlocked {
				patterns := matchedProtectionPatterns(bp.MatchedRules, func(m core.BranchProtectionMatch) bool {
					return m.BlockForcePush || m.BlockDirectPush
				})
				ui.Text(i18n.SharedFormat(a.language(), "desktop.git.branchProtection.forcePushBlockedInline", map[string]string{
					"patterns": patterns,
				})).FontSize(size).Color(a.colors.Subtle).FillWidth().Ellipsis().Shrink(0)
			}
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
				lang := a.language()
				pushTagsLabel := i18n.Shared(lang, "git.pushDialog.pushTags")
				ui.Text(pushTagsLabel).Shrink(0)
				names := []string{i18n.Shared(lang, "git.pushDialog.tagsNone"), i18n.Shared(lang, "git.pushDialog.tagsReachable"), i18n.Shared(lang, "git.pushDialog.tagsAll")}
				before := s.tags
				ui.Select(&s.tags, pushTagIndexes, func(i int) string { return names[i] }).Label(pushTagsLabel).Disabled(locked)
				if locked {
					s.tags = before
				} else if s.tags != before {
					ui.After(func() {
						if a.project != p || !s.open || s.busy || s.loading {
							return
						}
						a.loadPush(p)
					})
				}
				ui.Spacer()
				ui.Row().Items(ui.Center).Gap(4).Shrink(0).Children(func() {
					beforeNoVerify := s.noVerify
					ui.Checkbox(&s.noVerify, i18n.Shared(lang, "desktop.push.noVerify")).Disabled(locked)
					if locked {
						s.noVerify = beforeNoVerify
					}
					ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).Shrink(0).
						Tooltip(i18n.Shared(lang, "desktop.push.noVerifyHelp"))
				})
				beforeForce := s.force
				ui.Checkbox(&s.force, i18n.Shared(lang, "git.pushDialog.forcePush")).Disabled(locked || forceBlocked)
				if locked || forceBlocked {
					s.force = beforeForce
				}
			})
			if s.force {
				ui.Paragraph(i18n.Shared(a.language(), "git.pushDialog.forcePushHint"), 3).FontSize(size).Color(a.colors.Warning)
			}
			if s.busy {
				ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
					ui.Text(i18n.Shared(a.language(), "git.pushing")).Shrink(0)
					if run := p.log.sync.last(s.root, "git_push"); run != nil {
						if words := a.syncProgressWords(run); words != "" {
							ui.Text(words).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1)
						}
						if run.hasProgress && run.progress.Percent != nil {
							ui.Progress(float32(*run.progress.Percent) / 100).Width(syncProgressWidth)
						}
					}
				})
			}
		})
	}, func() {
		if s.busy {
			if ui.Button(a.text.Sync.Cancel).Outline().Clicked() {
				ui.After(func() { a.cancelSync(p, p.log.sync.last(p.review.push.root, "git_push")) })
			}
			return
		}
		if ui.Button(i18n.Shared(a.language(), "desktop.gitReview.cancel")).Outline().Clicked() {
			open = false
		}
		label := i18n.Shared(a.language(), "git.push")
		if s.force {
			label = i18n.Shared(a.language(), "git.pushDialog.forcePush")
		}
		btn := ui.Button(label).Primary().Disabled(!s.canPush())
		if s.force {
			btn = btn.Danger()
		}
		if btn.Clicked() {
			ui.After(func() { a.submitPush(p) })
		}
	})
	if (closed || !open) && !s.busy {
		ui.After(func() { a.closePush(p) })
	}
}

// drawToolsDialog declares the dialog of the repositories Core discovered under the project
// folder.
func (a *App) drawToolsDialog(p *project) {
	t := &p.review.tools
	open := true
	closed := ui.Modal(&open, i18n.Shared(a.language(), "git.repositories"), ui.ModalSpec{Width: 720, Height: 520}, func() {
		ui.Column().Fill().Gap(8).Children(func() {
			if t.err != "" {
				ui.Paragraph(t.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
			a.drawRepositories(p)
		})
	}, func() {
		if ui.Button(i18n.Shared(a.language(), "desktop.gitReview.refresh")).Outline().Disabled(t.loading).Clicked() && !t.loading {
			ui.After(func() { a.loadTools(p) })
		}
		if ui.Button(i18n.Shared(a.language(), "desktop.gitReview.close")).Outline().Clicked() {
			open = false
		}
	})
	if closed || !open {
		ui.After(func() { a.closeTools(p) })
	}
}

// drawRepositories declares the repositories Core discovered under the project folder, the
// first being the one the Commit window acts on.
func (a *App) drawRepositories(p *project) {
	t := &p.review.tools
	if len(t.repositories) == 0 {
		a.gitEmpty(i18n.Shared(a.language(), "git.noRepositoriesFound"))
		return
	}
	ui.List(&t.repoList, len(t.repositories), func(row ui.ListRow) {
		repo := t.repositories[row.Index]
		row.Element.FillWidth().Height(reviewRowHeight + 6).Items(ui.Center).Gap(8).PadX(8).Children(func() {
			ui.Icon(icons.GitBranch).Size(14, 14).Color(a.colors.Subtle)
			ui.Text(filepath.Base(filepath.FromSlash(repo.Path))).Shrink(0)
			ui.Text(strconv.Itoa(row.Index + 1)).Muted().Shrink(0)
			ui.Text(filepath.FromSlash(repo.Path)).Muted().Ellipsis().Grow(1)
		})
	}).Scrollbars().Grow(1).FillWidth()
}
