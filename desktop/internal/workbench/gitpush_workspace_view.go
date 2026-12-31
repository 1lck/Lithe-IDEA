package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the Push Commits dialog laid out as IDEA's: the repositories with their
// checkboxes, destinations and outgoing commits on the left, the changed files of the selected
// commit on the right, and the tag option under them. State and actions are in
// gitpush_workspace.go.

// workspacePushFilesWidth is the width of the changed files side.
const workspacePushFilesWidth = 320

// workspacePushTagIndexes number the choices of the tag select.
var workspacePushTagIndexes = []int{0, 1}

// drawWorkspacePushDialog declares the Push Commits dialog.
func (a *App) drawWorkspacePushDialog(p *project) {
	s := &p.review.workspacePush
	locked := s.busy || s.loading
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	open := true
	spec := ui.ModalSpec{Description: i18n.Shared(lang, "desktop.git.pushAll.description"), Width: reviewDialogWidth, Height: reviewDialogHeight, NoClose: s.busy}
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.git.pushAll.title"), spec, func() {
		ui.Column().Fill().Gap(8).Children(func() {
			switch {
			case !s.reviewed && s.err != "":
				s.resetTagsSelect()
				ui.Paragraph(s.err, 4).FontSize(size).Color(a.theme.Danger)
				return
			case !s.reviewed:
				s.resetTagsSelect()
				a.gitEmpty(i18n.Shared(lang, "git.pushDialog.loading"))
				return
			case len(s.repos) == 0:
				s.resetTagsSelect()
				a.gitEmpty(i18n.Shared(lang, "desktop.git.pushAll.noRepositories"))
				return
			}
			if s.err != "" {
				ui.Paragraph(s.err, 3).FontSize(size).Color(a.theme.Danger)
			}
			ui.Row().FillWidth().Grow(1).Gap(8).Children(func() {
				ui.Part("repositories")
				ui.Scroll().Scrollbars().Grow(1).FillHeight().
					Border(1, a.colors.Line).Radius(a.theme.Metrics.RadiusItem()).Children(func() {
					ui.Column().FillWidth().Pad(2).Children(func() {
						for _, repo := range s.repos {
							// A repository's row and its commits share a column named by the
							// repository, so a commit waiting in two repositories, as two
							// worktrees of one can have, is named once under each.
							ui.Key(repo.ID)
							ui.Column().FillWidth().Children(func() {
								a.drawWorkspacePushRepository(p, repo)
							})
						}
					})
				})
				ui.Part("files")
				ui.Column().Width(workspacePushFilesWidth).Shrink(0).FillHeight().
					Border(1, a.colors.Line).Radius(a.theme.Metrics.RadiusItem()).Children(func() {
					a.drawWorkspacePushFiles(p)
				})
			})
			locked = s.busy || s.loading
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
				label := i18n.Shared(lang, "desktop.git.pushAll.pushTags")
				if locked {
					// Separate identity bound to a local copy prevents in-flight mutation while locked.
					shown := s.tagsOn
					ui.Part("tags-on-disabled")
					ui.Checkbox(&shown, label).Disabled(true)
				} else {
					ui.Part("tags-on")
					if ui.Checkbox(&s.tagsOn, label).Changed() {
						a.loadWorkspacePush(p)
						locked = s.busy || s.loading
						ui.Canvas().RequestFrame()
					}
				}
				names := []string{i18n.Shared(lang, "desktop.git.pushAll.tagsCurrentBranch"), i18n.Shared(lang, "desktop.git.pushAll.tagsAll")}
				labelOf := func(i int) string { return names[i] }
				if locked || !s.tagsOn {
					s.resetTagsSelect()
					// Separate identity bound to a local copy closes an open popup immediately when locked or unchecked.
					// Rotating tagsSelectGen prevents Viva's 3-frame state retention from reopening the old popup on fast reloads.
					shown := s.tags
					ui.Part("tags-disabled")
					ui.Select(&shown, workspacePushTagIndexes, labelOf).Label(label).Disabled(true)
				} else {
					s.tagsSelectActive = true
					ui.Part("tags-" + strconv.Itoa(s.tagsSelectGen))
					if ui.Select(&s.tags, workspacePushTagIndexes, labelOf).Label(label).Changed() {
						a.loadWorkspacePush(p)
						ui.Canvas().RequestFrame()
					}
				}
				ui.Row().Items(ui.Center).Gap(4).Shrink(0).Children(func() {
					if locked {
						shown := s.noVerify
						ui.Part("no-verify-disabled")
						ui.Checkbox(&shown, i18n.Shared(lang, "desktop.push.noVerify")).Disabled(true)
					} else {
						ui.Part("no-verify")
						ui.Checkbox(&s.noVerify, i18n.Shared(lang, "desktop.push.noVerify"))
					}
					ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).Shrink(0).
						Tooltip(i18n.Shared(lang, "desktop.push.noVerifyHelp"))
				})
				ui.Spacer()
				if s.busy {
					if run := p.log.sync.last(p.root, "git_push"); run != nil {
						if words := a.syncProgressWords(run); words != "" {
							ui.Text(words).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1)
						}
						if run.hasProgress && run.progress.Percent != nil {
							ui.Progress(float32(*run.progress.Percent) / 100).Width(syncProgressWidth)
						}
					}
				}
			})
		})
	}, func() {
		if s.busy {
			if ui.Button(a.text.Sync.Cancel).Outline().Clicked() {
				ui.After(func() {
					if a.project != p || !p.review.workspacePush.busy {
						return
					}
					a.cancelSync(p, p.log.sync.last(p.root, "git_push"))
				})
			}
			return
		}
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
			open = false
		}
		if ui.Button(i18n.Shared(lang, "desktop.git.pushAll.push")).Primary().Disabled(!s.canPushWorkspace()).Clicked() {
			ui.After(func() {
				if a.project != p || !p.review.workspacePush.open || !p.review.workspacePush.canPushWorkspace() {
					return
				}
				a.submitWorkspacePush(p)
			})
		}
	})
	if (closed || !open) && !s.busy {
		ui.After(func() {
			if a.project != p || !p.review.workspacePush.open || p.review.workspacePush.busy {
				return
			}
			a.closeWorkspacePush(p)
		})
	}
}

// drawWorkspacePushRepository declares a repository's row, what its push needs or how it went,
// and the commits it would send under it.
func (a *App) drawWorkspacePushRepository(p *project, repo core.WorkspacePushRepository) {
	s := &p.review.workspacePush
	locked := s.busy || s.loading
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	commits := []core.GitCommit(nil)
	if repo.Preview != nil {
		commits = repo.Preview.Commits
	}
	name := s.nameOf(repo.ID)
	ui.Row().FillWidth().Height(logItemHeight).Shrink(0).Items(ui.Center).Gap(treelist.Gap).PadX(4).Children(func() {
		a.drawWorkspacePushFold(p, s, repo.ID, name, len(commits) > 0)
		blocked := workspaceRepoDirectPushBlocked(repo)
		ready := repo.State == core.WorkspacePushReady && !blocked
		checked := ready && s.checked[repo.ID]
		if locked || !ready {
			shown := checked
			ui.Part("check-disabled")
			a.treeCheckbox(&shown, name).Disabled(true)
		} else {
			ui.Part("check")
			if a.treeCheckbox(&checked, name).Changed() {
				if s.checked == nil {
					s.checked = map[string]bool{}
				}
				s.checked[repo.ID] = checked
				ui.Canvas().RequestFrame()
			}
		}
		ui.Text(name).FontSize(treeFontSize).Weight(gfx.WeightMedium).Ellipsis().Shrink(1)
		a.drawWorkspacePushDestination(repo)
	})
	indent := float32(treelist.Gutter + treelist.Disclosure + treelist.Gap)
	if workspaceRepoDirectPushBlocked(repo) {
		patterns := matchedProtectionPatterns(repo.Preview.BranchProtection.MatchedRules, func(m core.BranchProtectionMatch) bool {
			return m.BlockDirectPush
		})
		ui.Row().FillWidth().PadLeft(indent).Children(func() {
			ui.Paragraph(i18n.SharedFormat(lang, "desktop.git.branchProtection.workspaceDirectPushBlocked", map[string]string{
				"patterns": patterns,
			}), 2).FontSize(size).Color(a.theme.Danger).Grow(1).MinWidth(0)
		})
	}
	if repo.NeedsTarget && repo.Preview != nil {
		locked = a.drawWorkspacePushTargetChoice(p, repo, indent)
	}
	if outcome, ok := s.outcomes[repo.ID]; ok {
		text, color := i18n.Shared(lang, "desktop.git.pushAll.pushed"), a.colors.Success
		switch {
		case outcome.skippedFor != "":
			text = i18n.SharedFormat(lang, "desktop.git.pushAll.skipped", map[string]string{"repository": s.nameOf(outcome.skippedFor)})
			color = a.colors.Warning
		case outcome.err != "":
			// Git's own reason is shown as it words it.
			text, color = i18n.SharedFormat(lang, "desktop.git.pushAll.failed", map[string]string{"reason": outcome.err}), a.theme.Danger
		}
		ui.Row().FillWidth().Items(ui.Center).Gap(8).PadLeft(indent).Children(func() {
			ui.Paragraph(text, 3).FontSize(size).Color(color).Grow(1).MinWidth(0)
			if outcome.updatable {
				id, gen := repo.ID, s.gen
				ui.Part("pushUpdate")
				if ui.Button(i18n.Shared(lang, "desktop.pushUpdate.action")).Small().Outline().Disabled(locked).Clicked() && !locked {
					ui.After(func() {
						if a.project != p || !s.open || s.gen != gen || s.busy || s.loading {
							return
						}
						a.updateWorkspaceRejectedPush(p, id)
					})
				}
			}
		})
	}
	if s.folded[repo.ID] {
		return
	}
	for _, commit := range commits {
		ui.Key(commit.Hash)
		a.drawWorkspacePushCommit(p, repo.ID, commit, indent+float32(treelist.Indent))
	}
	if repo.Preview != nil && repo.Preview.HasMore {
		ui.Text(i18n.Shared(lang, "git.pushDialog.moreCommits")).FontSize(size).Muted().PadLeft(indent + float32(treelist.Indent))
	}
}

// drawWorkspacePushFold declares the arrow that shows or hides a repository's commits; a
// repository without commits keeps the arrow's room so the checkboxes line up.
func (a *App) drawWorkspacePushFold(p *project, s *workspacePushState, id, name string, foldable bool) {
	ui.Part("fold")
	if !foldable {
		ui.Row().Size(treelist.Disclosure, treelist.Icon).Shrink(0)
		return
	}
	open := !s.folded[id]
	label, chevron := i18n.Shared(a.language(), "native.collapseDirectory"), icons.ChevronDown
	if !open {
		label, chevron = i18n.Shared(a.language(), "native.expandDirectory"), icons.ChevronRight
	}
	expanded := open
	slot := ui.DisclosureBase(&expanded, label+" "+name).
		Size(treelist.Disclosure, treelist.Icon).Shrink(0).Radius(3).
		Hover(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(2, a.theme.Ring))
	slot.Children(func() {
		ui.Icon(chevron).Size(12, 12).Color(a.colors.Subtle)
	})
	if slot.Changed() {
		wantFolded, gen := !expanded, s.gen
		ui.After(func() {
			if a.project != p || !s.open || s.gen != gen {
				return
			}
			if s.folded == nil {
				s.folded = map[string]bool{}
			}
			s.folded[id] = wantFolded
		})
	}
}

// drawWorkspacePushDestination declares where a repository's branch would go, or why it cannot
// push, after its name: IDEA's "main → origin : main".
func (a *App) drawWorkspacePushDestination(repo core.WorkspacePushRepository) {
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	muted := func(text string) {
		ui.Text(text).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1)
	}
	switch repo.State {
	case core.WorkspacePushReady, core.WorkspacePushUpToDate:
		pv := repo.Preview
		if pv == nil {
			return
		}
		ui.Text(pv.LocalBranch).FontSize(size).Shrink(0)
		ui.Text("→").FontSize(size).Color(a.colors.Subtle).Shrink(0)
		ui.Text(pv.Remote + " : " + pv.RemoteBranch).FontSize(size).Color(a.colors.Accent).Ellipsis().Shrink(1)
		if pv.CreatesRemoteBranch {
			ui.Text(i18n.Shared(lang, "git.pushDialog.createsRemoteBranch")).FontSize(size).Color(a.colors.Success).Shrink(0)
		}
		if repo.State == core.WorkspacePushUpToDate {
			muted(i18n.Shared(lang, "desktop.git.pushAll.upToDate"))
		}
	case core.WorkspacePushNoRemote:
		if repo.Branch != "" {
			ui.Text(repo.Branch).FontSize(size).Shrink(0)
			ui.Text("→").FontSize(size).Color(a.colors.Subtle).Shrink(0)
		}
		ui.Text(i18n.Shared(lang, "desktop.git.pushAll.defineRemote")).FontSize(size).Color(a.colors.Accent).Shrink(0)
	case core.WorkspacePushEmpty:
		muted(i18n.Shared(lang, "desktop.git.pushAll.emptyRepository"))
	case core.WorkspacePushDetached:
		muted(i18n.Shared(lang, "desktop.git.pushAll.detachedHead"))
	default:
		// Core's detail is Git's own diagnostic, shown as it words it.
		ui.Text(i18n.SharedFormat(lang, "desktop.git.pushAll.readFailed", map[string]string{"reason": repo.Detail})).
			FontSize(size).Color(a.theme.Danger).Ellipsis().Shrink(1)
	}
}

// drawWorkspacePushTargetChoice declares the choice a divergent upstream needs: publish under
// the branch's own name, or push to the upstream it tracks, and returns the refreshed lock state.
func (a *App) drawWorkspacePushTargetChoice(p *project, repo core.WorkspacePushRepository, indent float32) bool {
	s := &p.review.workspacePush
	locked := s.busy || s.loading
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	pv := repo.Preview
	upstream := ""
	if pv.Upstream != nil {
		upstream = *pv.Upstream
	}
	ui.Part("target")
	ui.Column().FillWidth().Shrink(0).Gap(2).PadLeft(indent).Children(func() {
		ui.Paragraph(i18n.SharedFormat(lang, "git.pushDialog.divergentWarning", map[string]string{"branch": pv.LocalBranch, "upstream": upstream}), 3).
			FontSize(size).Color(a.colors.Warning)
		ui.Row().FillWidth().Shrink(0).Gap(8).Children(func() {
			id := repo.ID
			publish := s.targets[id] == core.PushTargetPublish
			publishLabel := i18n.SharedFormat(lang, "git.pushDialog.publishSameName", map[string]string{"remote": pv.Remote, "branch": pv.LocalBranch})
			toUpstream := s.targets[id] == core.PushTargetUpstream
			upstreamLabel := i18n.SharedFormat(lang, "git.pushDialog.pushToUpstream", map[string]string{"branch": upstream})
			if locked {
				ui.Part("publish-disabled")
				ui.Checkbox(&publish, publishLabel).Disabled(true)
			} else {
				ui.Part("publish")
				if ui.Checkbox(&publish, publishLabel).Changed() && s.targets[id] != core.PushTargetPublish {
					a.chooseWorkspacePushTarget(p, id, core.PushTargetPublish)
					locked = s.busy || s.loading
					ui.Canvas().RequestFrame()
				}
			}
			if locked {
				ui.Part("upstream-disabled")
				ui.Checkbox(&toUpstream, upstreamLabel).Disabled(true)
			} else {
				ui.Part("upstream")
				if ui.Checkbox(&toUpstream, upstreamLabel).Changed() && s.targets[id] != core.PushTargetUpstream {
					a.chooseWorkspacePushTarget(p, id, core.PushTargetUpstream)
					locked = s.busy || s.loading
					ui.Canvas().RequestFrame()
				}
			}
		})
	})
	return locked
}

// drawWorkspacePushCommit declares one outgoing commit; clicking it lists its changed files.
func (a *App) drawWorkspacePushCommit(p *project, id string, commit core.GitCommit, indent float32) {
	s := &p.review.workspacePush
	size := a.theme.Metrics.FontSizeS
	selected := s.selRepo == id && s.selCommit == commit.Hash
	row := ui.Row().FillWidth().Height(reviewRowHeight+2).Shrink(0).Items(ui.Center).Gap(8).
		PadSides(0, 8, 0, indent).Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), commit.Subject, gfx.HitOptions{Cursor: gfx.PointerCursorHand})
	if selected {
		row = row.Background(a.colors.Selection)
	} else {
		row = row.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	row.Children(func() {
		ui.Text(commit.Subject).FontSize(treeFontSize).Ellipsis().Grow(1)
		ui.Text(commit.ShortHash).Mono().FontSize(size).Color(a.colors.Subtle).Shrink(0)
	})
	if row.Clicked() {
		hash, gen := commit.Hash, s.gen
		ui.After(func() {
			if a.project != p || !s.open || s.gen != gen {
				return
			}
			a.selectWorkspacePushCommit(p, id, hash)
		})
	}
}

// drawWorkspacePushFiles declares the changed files of the selected commit; opening one shows
// its diff in that commit.
func (a *App) drawWorkspacePushFiles(p *project) {
	s := &p.review.workspacePush
	lang := a.language()
	switch s.fileState {
	case logFilesIdle:
		a.gitEmpty(i18n.Shared(lang, "desktop.git.pushAll.noCommitSelected"))
	case logFilesLoading:
		a.gitEmpty(i18n.Shared(lang, "desktop.git.pushAll.loadingFiles"))
	case logFilesFailed:
		ui.Paragraph(i18n.SharedFormat(lang, "desktop.git.pushAll.filesFailed", map[string]string{"reason": s.filesErr}), 4).
			FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Pad(8)
	default:
		if s.files.empty() {
			a.gitEmpty(i18n.Shared(lang, "desktop.git.pushAll.noChangedFiles"))
			return
		}
		a.drawSavedFileList(p, &s.files, a.workspacePushFileOpener(p, s))
	}
}

// workspacePushFileOpener captures the dialog's current selection so a queued ui.After
// open cannot open a diff after the dialog closes, reloads, or switches commit.
func (a *App) workspacePushFileOpener(p *project, s *workspacePushState) func(savedPath) {
	gen, selRepo, selCommit := s.gen, s.selRepo, s.selCommit
	return func(file savedPath) {
		if a.project != p || !s.open || s.gen != gen || s.selRepo != selRepo || s.selCommit != selCommit {
			return
		}
		a.openWorkspacePushFile(p, file.path)
	}
}
