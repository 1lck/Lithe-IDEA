package workbench

import (
	"path"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the Commit tool window as a Page, laid out as the macOS one is: the
// toolbar, the change list with a checkbox on every change, and under a splitter the commit
// area with the message and the commit buttons. A review the plan asks for opens as a dialog
// over the window. The state and the actions are in commit.go; commit_page.go hosts the page.

// commitReviewHeight is the most the steps of a review take before they scroll.
const commitReviewHeight = 320

// changeTreeGap is the space between the parts of a line of the change tree.
const changeTreeGap = 6

// The change tree lines its rows up on one grid, as IDEA's does. A level is a checkbox and the
// gap after it to the right of its parent, so a row's checkbox sits under its parent's name, or
// under the color of its repository. A fold has a slot of a checkbox with a gap on either side
// before the row's checkbox, so the fold of a row is centered under its parent's checkbox; a row
// without a fold among rows with one keeps the slot empty. The first level starts at 8.

// changeTreeLevel is how much further right a level of the change tree starts than its parent.
func (a *App) changeTreeLevel() float32 { return components.CheckboxExtent(a.theme) + changeTreeGap }

// changeTreeSlot is the width of the slot of a fold of the change tree.
func (a *App) changeTreeSlot() float32 {
	return components.CheckboxExtent(a.theme) + 2*changeTreeGap
}

// changeRowIndent is the left padding of a change right under a change list whose line has no
// fold: its checkbox is under the list's title.
func (a *App) changeRowIndent() float32 { return 8 + a.changeTreeLevel() }

// repositoryChangeIndent is the left padding of a change under a repository's group, two levels
// under the change list's line, past the empty slot of a fold: its checkbox is under the color
// of its repository (drawRepositoryGroup).
func (a *App) repositoryChangeIndent() float32 {
	return 8 + 2*a.changeTreeLevel() + a.changeTreeSlot()
}

// drawChangeTreeFold declares the fold of a line of the change tree in its slot, named collapse
// while the line is open and expand while it is folded, and reports a click.
func (a *App) drawChangeTreeFold(folded bool, collapse, expand string) bool {
	chevron, label := icons.ChevronDown, collapse
	if folded {
		chevron, label = icons.ChevronRight, expand
	}
	side := a.changeTreeSlot()
	return ui.Button(label).Icon(chevron).IconOnly().Ghost().Size(side, min(side, logItemHeight)).Shrink(0).
		Tooltip(label).Clicked()
}

// commitPageView declares the body of the Commit tool window.
func (a *App) commitPageView() {
	v := &a.commitView
	v.begin()
	p := a.project
	if p == nil {
		return
	}
	a.syncChangeListSettings(p)
	ui.Column().Fill().Background(a.colors.Editor).Children(func() {
		a.drawCommitToolbar(p)
		if !a.drawCommitStatus(p) {
			return
		}
		a.drawChangeListBar(p)
		a.drawCommitBody(v, "commit.area", func() ui.Box { return a.drawCommitChanges(p) },
			func() ui.Box { return a.drawCommitAreaWithFocus(p, &v.focus) })
	})
	a.drawGeneratedMessageConfirm(p)
	a.drawCommitOfferConfirm(p)
	a.drawChangeListDialog(p)
}

// drawCommitToolbar declares the buttons over the change list, as on macOS: read the status
// again, roll back the active ChangeList's changes, stage or unstage all of them, preview the
// first one, and the branch that is checked out.
func (a *App) drawCommitToolbar(p *project) {
	cs, t, lang := &p.commit, a.text.Commit, a.language()
	changes := p.activeChanges()
	var first *core.GitChange
	if a.settings.GitChangesFolderView {
		if f := &cs.files; f.data != nil {
			f.collect(p)
			first = f.first
		}
	} else if len(changes) > 0 {
		first = &changes[0]
	}
	_, review := a.reviewKernel()
	ui.Row().Height(logToolbarHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(4).PadX(6).Children(func() {
		if a.gitIconButton(t.Refresh, icons.RefreshCw, false, false) {
			ui.After(func() { a.refreshChanges(p) })
		}
		if a.gitIconButton(i18n.Shared(lang, "git.rollback.title"), icons.Undo2, false, cs.busy || cs.stagingActive() || cs.files.nestedSelection.repoID != "" || !review || len(changes) == 0) {
			ui.After(func() { a.openToolbarRollback(p) })
		}
		label, icon := t.StageAll, icons.Plus
		if allStaged(changes) {
			label, icon = t.UnstageAll, icons.Minus
		}
		if a.gitIconButton(label, icon, false, cs.busy || !p.listsReady() || !hasToggleable(changes)) {
			ui.After(func() { a.stageAll(p, surfaceButton) })
		}
		if a.gitIconButton(i18n.Shared(lang, "git.previewFirstChange"), icons.Eye, false, !review || first == nil) {
			ui.After(func() { a.openChange(p, *first, surfaceButton) })
		}
		foldable := cs.files.hasFolders()
		if a.gitIconButton(i18n.Shared(lang, "outline.expandAll"), icons.ChevronsUpDown, false, !foldable) {
			ui.After(func() {
				a.performed("git.commit.expandAll", surfaceButton)
				cs.files.expandAll(p)
			})
		}
		if a.gitIconButton(i18n.Shared(lang, "files.collapseAll"), icons.ChevronsDownUp, false, !foldable) {
			ui.After(func() {
				a.performed("git.commit.collapseAll", surfaceButton)
				cs.files.collapseAll()
			})
		}
		button, clicked := a.gitToolButton(i18n.Shared(lang, "git.viewOptions"), icons.Ellipsis, a.commitView.viewOptionsOpen, false)
		if clicked {
			a.commitView.viewOptionsOpen = !a.commitView.viewOptionsOpen
		}
		ui.Menu(button, &a.commitView.viewOptionsOpen, func(menu *ui.MenuItems) {
			exportReady := a.gitPatchExportable(p)
			if menu.Item(i18n.Shared(lang, "desktop.gitPatch.exportWorkingTree")).Disabled(!exportReady).Clicked() {
				ui.After(func() {
					a.exportGitPatch(p, core.GitPatchExportRequest{Root: p.logRepositoryRoot(), Source: core.GitPatchWorkingTree}, surfaceMenu)
				})
			}
			if menu.Item(i18n.Shared(lang, "desktop.gitPatch.exportStaged")).Disabled(!exportReady).Clicked() {
				ui.After(func() {
					a.exportGitPatch(p, core.GitPatchExportRequest{Root: p.logRepositoryRoot(), Source: core.GitPatchStaged}, surfaceMenu)
				})
			}
			if menu.Item(i18n.Shared(lang, "desktop.gitPatch.applyMenu")).Disabled(!a.gitPatchAvailable(p)).Clicked() {
				ui.After(func() { a.chooseGitPatch(p, p.logRepositoryRoot(), surfaceMenu) })
			}
			menu.Separator()
			grouped := a.settings.GitChangesFolderView
			if menu.Item(i18n.Shared(lang, "git.groupByDirectory")).Chosen(grouped).Clicked() && !grouped {
				ui.After(func() { a.setCommitDirectoryView(true) })
			}
			if menu.Item(i18n.Shared(lang, "git.flatList")).Chosen(!grouped).Clicked() && grouped {
				ui.After(func() { a.setCommitDirectoryView(false) })
			}
			menu.Separator()
			compact := a.compactFolders()
			if menu.Item(i18n.Shared(lang, "desktop.files.compactFolders")).Checked(compact).Disabled(!grouped).Clicked() {
				ui.After(func() {
					a.performed("workspace.tree.compactFolders", surfaceMenu)
					a.setCompactFolders(!compact)
				})
			}
		})
		ui.Spacer()
		if branch := p.git.branch(); branch != "" {
			ui.Text(branch).Muted().Ellipsis().Shrink(1)
		}
	})
}

// drawCommitStatus declares what stands for the change list while there is none to show,
// and reports whether there is one.
func (a *App) drawCommitStatus(p *project) bool {
	g := a.text.Git
	switch {
	case p.git.safeMode:
		a.commitView.focus = false
		a.safeModePanel(p, i18n.Shared(a.language(), "desktop.trust.gitSafeMode"))
	case p.git.remoteAbove:
		a.commitView.focus = false
		a.gitEmpty(i18n.Shared(a.language(), "desktop.remote.workspace.gitAbove"))
	case !p.git.loaded:
		a.gitEmpty(g.Loading)
	case p.git.err != nil:
		a.commitView.focus = false
		ui.Column().Fill().Center().Gap(8).PadX(shellContentPad).Children(func() {
			ui.Paragraph(g.Failed(p.git.err.Error()), 3).FillWidth().TextCenter().Color(a.colors.Subtle)
			if ui.Button(g.Retry).Ghost().Clicked() {
				ui.After(func() { a.refreshChanges(p) })
			}
		})
	case !p.hasRepository():
		a.commitView.focus = false
		a.gitEmpty(g.NotRepository)
	default:
		return true
	}
	return false
}

// drawCommitChanges declares the change list: one checkbox for the whole list, then every
// change with its own.
func (a *App) drawCommitChanges(p *project) ui.Box {
	t := a.text.Commit
	return ui.Column().FillWidth().Clip().Children(func() {
		a.drawRebaseBanner(p)
		a.drawGitOperationBanner(p)
		a.drawDiscoveryTruncatedBanner(p)
		workspace := !p.lists.inUse() && p.workspaceMode()
		if workspace && !p.nested.grouped {
			a.gitEmpty(a.text.Git.Loading)
			return
		}
		if !p.lists.inUse() && ((!workspace && len(p.git.status.Changes) == 0) || (workspace && len(p.nested.groups.Groups) == 0)) {
			ui.Column().Fill().Center().Gap(8).Children(func() {
				ui.Icon(icons.Check).Size(20, 20).Color(a.colors.Success)
				ui.Text(t.Clean).Color(a.colors.Subtle)
			})
			return
		}
		a.drawCommitFiles(p)
	})
}

// drawCommitChange declares the row of one change of the project's repository, indent from the
// left, and reports whether the row itself (not its staging checkbox) was single-clicked.
func (a *App) drawCommitChange(p *project, change core.GitChange, indent float32, showPath bool) bool {
	rowSelected := p.lists.selected == change.Path || p.lists.marked[change.Path]
	ui.Key(change.Path)
	toggled, opened, clicked, mods := a.drawChangeRow(change, p.commit.busy, rowSelected, indent, showPath, func() func(*ui.MenuItems) {
		return a.changeMenuItems(p, change)
	})
	if clicked && !toggled {
		ui.After(func() { a.clickChangeRow(p, change, mods) })
	}
	if toggled {
		ui.After(func() { a.stageChange(p, change) })
	}
	if opened {
		ui.After(func() { a.openChange(p, change, surfaceButton) })
	}
	return clicked && !toggled
}

// drawChangeRows declares the rows of a change list in a scroll: the checkbox that stages or
// unstages them all, with the list's title and size, over a row per change.
func (a *App) drawChangeRows(title, size string, changes []core.GitChange, busy bool, toggleAll func(), row func(core.GitChange)) {
	ui.Scroll().Scrollbars().Grow(1).FillWidth().PadY(4).Children(func() {
		a.drawChangeListHeader(gfx.ID{}, title, size, allStaged(changes), hasToggleable(changes), busy, nil, toggleAll)
		for _, change := range changes {
			row(change)
		}
	})
}

// drawChangeListHeader declares the line over a change list: the checkbox that stages or unstages
// all of its changes, checked when all is set and enabled when toggleable is, with the list's title
// and size. With folded, the line starts with the fold of the list, which flips it.
func (a *App) drawChangeListHeader(row gfx.ID, title, size string, all, toggleable, busy bool, folded *bool, toggleAll func()) {
	ui.Row().Height(logItemHeight).FillWidth().Shrink(0).Items(ui.Center).PadX(8).Children(func() {
		if folded != nil {
			lang := a.language()
			collapse := i18n.SharedFormat(lang, "git.log.collapse", map[string]string{"name": title})
			expand := i18n.SharedFormat(lang, "git.log.expand", map[string]string{"name": title})
			ui.Key("changelist-fold")
			if a.drawChangeTreeFold(*folded, collapse, expand) {
				ui.After(func() { *folded = !*folded })
			}
		}
		ui.Row().Grow(1).Shrink(1).Items(ui.Center).Gap(changeTreeGap).Children(func() {
			if a.treeCheckbox(&all, title).Disabled(busy || !toggleable).Clicked() {
				ui.After(toggleAll)
			}
			if row.IsZero() {
				ui.Text(title).Weight(gfx.WeightMedium).Ellipsis().Shrink(1)
			} else {
				name := a.sidebarName(row, false)
				name.Style.Size, name.Style.Weight = a.theme.Metrics.FontSizeM, gfx.WeightMedium
				sidebarNameSlot().Children(func() { name.Label(title) })
			}
			ui.Text(size).Muted().Shrink(0)
		})
	})
}

// treeCheckbox is the checkbox of a line of the change tree, named label for assistive
// technology. It is laid out no wider than its square, so it sits as close to the fold before it
// and to the name after it as the checkboxes of IDEA's change tree do; Viva still declares the
// enlarged region around the square that a click hits.
func (a *App) treeCheckbox(value *bool, label string) ui.Box {
	side := components.CheckboxExtent(a.theme)
	return ui.Checkbox(value, "").Label(label).Size(side, side).Shrink(0)
}

// The caller keys the row by its checkout and path.
// drawChangeRow declares the row of one change: its checkbox, its icon, its name and folder,
// and whether it is staged, indent from the left, with the context menu menu builds. It reports a
// click on the checkbox and a double click on the row.
func (a *App) drawChangeRow(change core.GitChange, busy, selected bool, indent float32, showPath bool, menu func() func(*ui.MenuItems)) (toggled, opened, clicked bool, mods gfx.Modifiers) {
	t := a.text.Commit
	state, label := t.UnstagedState, t.StageFile(change.Path)
	switch {
	case change.Staged && change.Worktree:
		state = t.PartlyStagedState
	case change.Staged:
		state, label = t.StagedState, t.UnstageFile(change.Path)
	}
	tint := a.changeColor(change)
	folder := strings.HasSuffix(change.Path, "/")
	dir, name := path.Split(strings.TrimSuffix(change.Path, "/"))
	if change.OriginalPath != "" && change.OriginalPath != change.Path {
		name = path.Base(change.OriginalPath) + " → " + name
	}
	rowID := ui.ID()
	row := ui.Row().Height(logItemHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(changeTreeGap).
		PadSides(0, 8, 0, indent).Hover(ui.Look{}.Background(a.colors.Hover)).
		HitWith(rowID, change.Path, gfx.HitOptions{Cursor: gfx.PointerCursorHand})
	if selected {
		row = row.Background(a.colors.Selection)
	}
	ui.ContextMenu(row, menu())
	row.Children(func() {
		staged := change.Staged
		toggled = a.treeCheckbox(&staged, label).Disabled(busy || !change.CanToggleStaging).Clicked()
		icon := fileicons.ForFile(path.Base(change.Path), a.colors.Dark)
		if folder {
			icon = fileicons.ForDirectory(path.Base(strings.TrimSuffix(change.Path, "/")), a.colors.Dark)
		}
		ui.Icon(icon).Size(14, 14).Color(a.colors.Subtle)
		label := a.sidebarName(rowID, selected)
		label.Style.Size, label.Style.Color, label.File = a.theme.Metrics.FontSizeM, tint, !folder
		sidebarNameSlot().MaxWidth(320).Children(func() { label.Label(name) })
		if showPath {
			ui.Text(strings.TrimSuffix(dir, "/")).Muted().Ellipsis().Grow(1)
		} else {
			ui.Spacer()
		}
		// A summarized untracked directory stands for its files: its count is shown beside it
		// (matrix git-large-untracked-directories).
		if change.UntrackedFileCount > 0 {
			ui.Text(t.Files(change.UntrackedFileCount)).Muted().Shrink(0)
		}
		ui.Text(state).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
	})
	if row.Clicked() {
		info, _ := ui.Canvas().ClickInfo()
		mods = info.Modifiers
		clicked = true
	}
	return toggled, row.DoubleClicked(), clicked, mods
}

// changeColor is the color of a change's name, by the side of the change the row shows: the
// index when something is staged, the worktree otherwise.
func (a *App) changeColor(change core.GitChange) gfx.Color {
	status := change.Status
	switch {
	case change.Untracked || status == "??":
		return a.colors.GitUntracked
	case len(status) < 2:
		return a.colors.Text
	case strings.ContainsRune(status, 'U') || status == "AA" || status == "DD":
		return a.colors.GitConflicted
	}
	side := status[1]
	if change.Staged {
		side = status[0]
	}
	return a.colors.gitStatusColor(side, change.Staged)
}

// hasToggleable reports that some of the changes can be staged or unstaged.
func hasToggleable(changes []core.GitChange) bool {
	for _, change := range changes {
		if change.CanToggleStaging {
			return true
		}
	}
	return false
}

// fileCount is the number of files the changes stand for: an untracked folder shown as
// one change counts each file in it.
func fileCount(changes []core.GitChange) int {
	n := 0
	for _, change := range changes {
		if change.UntrackedFileCount > 0 {
			n += change.UntrackedFileCount
			continue
		}
		n++
	}
	return n
}

// drawCommitArea declares the commit area: amend and the staged count, the message, the
// results of the last run, and the commit buttons.
func (a *App) drawCommitArea(p *project) ui.Box {
	return a.drawCommitAreaWithFocus(p, nil)
}

// drawCommitAreaWithFocus declares the project's commit area and, when focus is set, moves
// keyboard focus to its message field once.
func (a *App) drawCommitAreaWithFocus(p *project, focus *bool) ui.Box {
	return a.drawCommitAreaOf(p, commitArea{
		target: p.projectCommit(),
		staged: p.activeStagedCount(),
		ready:  p.canCommit,
		lists:  true,
		focus:  focus,
	})
}

// commitArea is what a commit area commits: the checkout of target, with staged changes in
// it and ready saying the buttons may start a commit. lists says it is the project's own
// checkout, which is held to the active ChangeList and has its message generated. focus, when
// non-nil and true, requests focus on the message field and clears itself.
type commitArea struct {
	target commitTarget
	staged int
	ready  func() bool
	lists  bool
	focus  *bool
}

// drawCommitAreaOf declares the commit area of area: amend, the staged count, the plugins' message
// actions and the message history, the message, how the last run ended, the buttons that commit, and
// commit and push, and the commit options.
func (a *App) drawCommitAreaOf(p *project, area commitArea) ui.Box {
	cs, t := area.target.state, a.text.Commit
	return ui.Column().FillWidth().Clip().Pad(8).Gap(6).Children(func() {
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
			ui.Checkbox(&cs.amend, t.Amend).Disabled(cs.busy)
			ui.Spacer()
			ui.Text(t.Staged(area.staged)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
			if area.lists {
				a.drawCommitActions(p)
			}
			a.drawCommitHistory(p, area.target)
		})
		if area.lists && p.otherStaged() {
			ui.Paragraph(i18n.Shared(a.language(), "native.otherChangeListsHaveStagedFilesUnstageThemBeforeCommittingTheCurrentChangeList"), 2).
				FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
		}
		message := ui.TextArea(&cs.messageField, t.MessageLabel, t.MessagePlaceholder).FillWidth().Grow(1).Disabled(cs.busy)
		a.bindCommitHistory(p, area.target, message)
		if area.focus != nil && *area.focus {
			*area.focus = false
			if !cs.busy {
				message.RequestFocus()
			}
		}
		if message.Shortcut(ui.Primary, "enter") {
			ui.After(func() {
				if area.ready() {
					a.startCommitIn(p, area.target, false, surfaceShortcut)
				}
			})
		}
		if cs.attempt != nil {
			a.drawCommitResults(p, area.target)
		}
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
			label := t.Commit
			if cs.checking {
				label = i18n.Shared(a.language(), "desktop.commitChecks.checking")
			} else if cs.busy {
				label = t.Committing
			}
			ready := area.ready()
			if ui.Button(label).Primary().Disabled(!ready).Clicked() {
				ui.After(func() { a.startCommitIn(p, area.target, false, surfaceButton) })
			}
			if ui.Button(t.CommitAndPush).Outline().MinWidth(0).Shrink(1).Disabled(!ready).Clicked() {
				ui.After(func() { a.startCommitIn(p, area.target, true, surfaceButton) })
			}
			if area.lists {
				a.drawGenerateCommitButton(p)
			}
			ui.Spacer()
			a.drawCommitOptions(p, cs, area.lists)
		})
	})
}

// drawCommitOptions declares the gear at the end of the commit buttons and the options it
// opens, grouped as the commit options of other IDEs are: Git (the sign-off, whether the
// parent repositories' references are updated, and the author of the next commit) and, where
// the message can be generated, AI (the instructions handed to the generation, and the way to
// the AI settings). The gear is highlighted while the sign-off or the author is set, so a
// commit under another name is never a surprise.
func (a *App) drawCommitOptions(p *project, cs *commitState, generates bool) {
	t, lang := a.text.Commit, a.language()
	button, clicked := a.gitToolButton(t.Options, icons.Settings, cs.signOff || cs.authorText() != "", false)
	if clicked {
		cs.optionsOpen = !cs.optionsOpen
		if cs.optionsOpen && generates && p != nil && len(p.runConfigs.list) == 0 && !p.runConfigs.loading {
			ui.After(func() { a.refreshRunConfigurations(p) })
		}
	}
	// The options open beside the commit panel, over the editor, rather than over the message
	// they belong to; they line up with the gear at the bottom and grow upwards, and open on
	// the left when the panel is docked at the window's right edge.
	spec := ui.PopoverSpec{Side: components.PopoverRight, Align: ui.End, Width: 360}
	ui.Popover(button, &cs.optionsOpen, spec, func() {
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(520).Children(func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				a.commitOptionHeading(i18n.Shared(lang, "desktop.commit.optionsGit"))
				ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
					ui.Text(t.Author).Shrink(0)
					a.commitOptionHelp(t.AuthorHelp)
				})
				ui.TextField(&cs.author, t.Author, t.AuthorPlaceholder).FillWidth().Disabled(cs.busy)
				ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
					// The checkbox writes a click into signOff only when it is asked, after Disabled.
					if ui.Checkbox(&cs.signOff, t.SignOff).Disabled(cs.busy).Changed() {
						a.performed("git.commit.signOff", surfaceButton)
					}
					a.commitOptionHelp(t.SignOffHelp)
				})
				// The Version Control setting can hide the option; the commit then updates the parent
				// references all the same (commitRequest in commit.go).
				if !a.settings.HideParentReferences {
					ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
						ui.Checkbox(&cs.parents, i18n.Shared(lang, "git.workspaceCommit.parents")).Disabled(cs.busy)
						a.commitOptionHelp(i18n.Shared(lang, "desktop.commit.parentsHelp"))
					})
				}
				a.drawCommitCheckOptions(p, func() bool { return cs.busy }, preCommitCheckCapabilities{
					allowTODO:        true,
					allowAnalyze:     generates,
					allowCodeActions: generates,
					allowRunConfig:   generates,
				})
				if !generates {
					return
				}
				a.commitOptionHeading(i18n.Shared(lang, "desktop.commit.optionsAI"))
				ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
					label := i18n.Shared(lang, "desktop.commit.instructions")
					ui.Text(label).Shrink(0)
					a.commitOptionHelp(i18n.Shared(lang, "desktop.commit.instructionsHelp"))
					ui.Spacer()
					if ui.Button(i18n.Shared(lang, "desktop.commit.openSettings")).Ghost().Shrink(0).Clicked() {
						ui.After(func() {
							cs.optionsOpen = false
							a.openSettingsPage(surfaceButton, settingsAI)
						})
					}
				})
				field := ui.TextArea(a.instructionsDraft(), i18n.Shared(lang, "desktop.commit.instructions"), i18n.Shared(lang, "desktop.commit.instructionsPlaceholder")).
					FillWidth().Height(88)
				// Typing delivers no click, and After runs only after a paint that does, so the
				// edit is stored in this paint.
				if field.Changed() {
					a.storeInstructionsDraft()
				}
			})
		})
	})
}

// commitOptionHeading declares the heading of one group of the commit options.
func (a *App) commitOptionHeading(title string) {
	ui.Text(title).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(a.colors.Subtle)
}

// commitOptionHelp declares the ⓘ that explains a commit option.
func (a *App) commitOptionHelp(help string) {
	ui.Button(i18n.Shared(a.language(), "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).Tooltip(help)
}

// drawCommitResults declares how each repository of the last run in the checkout of target
// ended, and the buttons that forget the results or continue the run.
func (a *App) drawCommitResults(p *project, target commitTarget) {
	cs, t := target.state, a.text.Commit
	session := cs.attempt
	ui.Column().FillWidth().Shrink(0).Gap(2).Children(func() {
		for _, id := range session.OrderedIDs {
			result := session.Results[id]
			tint := a.colors.Warning
			if result.Status == core.CommitCommittedAndPushed || result.Status == core.CommitCommitted && !session.Push {
				tint = a.colors.Success
			}
			ui.Key(id)
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Icon(icons.CircleAlert).Size(14, 14).Color(tint)
				ui.Text(t.Result(target.repositoryName(id), a.commitStatusLabel(result.Status))).Color(tint).Ellipsis().Grow(1)
			})
			if result.Detail != "" {
				ui.Paragraph(result.Detail, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
		}
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			if ui.Button(t.Dismiss).Ghost().Disabled(cs.busy).Clicked() && !cs.busy {
				ui.After(func() { a.dismissResults(cs) })
			}
			if cs.retryable() && ui.Button(t.Retry).Outline().Disabled(cs.busy).Clicked() {
				ui.After(func() { a.retryCommit(p, target) })
			}
		})
	})
}

// commitStatusLabel is how a repository's place in a run is shown; a status this client does
// not know is shown as the kernel wrote it.
func (a *App) commitStatusLabel(status core.WorkspaceCommitStatus) string {
	t := a.text.Commit
	switch status {
	case core.CommitPending:
		return t.Pending
	case core.CommitNotIncluded:
		return t.NotIncluded
	case core.CommitCommitted:
		return t.Committed
	case core.CommitPushPending:
		return t.CommittedPushPending
	case core.CommitCommittedAndPushed:
		return t.CommittedAndPushed
	case core.CommitFailed:
		return t.CommitFailed
	case core.CommitHeadAdvanced:
		return t.HeadAdvanced
	case core.CommitOutcomeUnknown:
		return t.OutcomeUnknown
	case core.CommitPushFailed:
		return t.PushFailed
	case core.CommitReviewRequired:
		return t.ReviewRequired
	case core.CommitWaitingForSubmodule:
		return t.WaitingForSubmodule
	}
	return string(status)
}

// drawCommitReviews declares the review that is open, of the project's repository or of a
// linked worktree, over the workbench wherever the commit was started.
func (a *App) drawCommitReviews(p *project) {
	if p.commit.review != nil || p.commit.checks != nil {
		ui.Key("commit-review")
		a.drawCommitReview(p, p.projectCommit())
		return
	}
	// One review is shown at a time, the worktrees' in the order of their paths; the next
	// opens when it closes.
	first := ""
	for path, cs := range p.worktrees.commits {
		if (cs.review != nil || cs.checks != nil) && (first == "" || path < first) {
			first = path
		}
	}
	if first != "" {
		ui.Key("commit-review/" + first)
		a.drawCommitReview(p, p.worktreeCommit(first))
	}
}

// drawCommitReview declares the review of a plan in the checkout of target: the message, then
// each repository in the order the plan runs them with where it commits, what it pushes and
// the files it takes.
func (a *App) drawCommitReview(p *project, target commitTarget) {
	cs, t := target.state, a.text.Commit
	if cs.checks != nil {
		a.drawCommitChecks(p, target)
		return
	}
	r := cs.review
	session := r.prep.Session
	title := t.ReviewTitle
	switch {
	case session.IsRetry:
		title = t.ReviewRetry
	case session.Push:
		title = t.ReviewPushTitle
	}
	questions := map[string]int{}
	for i, q := range r.prep.PushTargetQuestions {
		questions[q.RepositoryID] = i
	}
	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Description: t.Order, Width: 520, NoClose: cs.busy}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Paragraph(t.MessageLine(firstLine(session.Message)), 2)
			if session.Amend {
				ui.Text(t.AmendNote).Color(a.colors.Warning)
			}
			if session.Author != "" {
				ui.Paragraph(t.AuthorLine(session.Author), 2)
			}
			if session.SignOff {
				ui.Text(t.SignOffNote)
			}
			ui.Scroll().Scrollbars().FillWidth().MaxHeight(commitReviewHeight).Children(func() {
				ui.Column().FillWidth().Gap(10).Children(func() {
					for n, id := range session.OrderedIDs {
						index, asked := questions[id]
						var question *core.PushTargetQuestion
						if asked {
							question = &r.prep.PushTargetQuestions[index]
						}
						a.drawCommitReviewStep(target, n, id, question, cs.busy)
					}
				})
			})
		})
	}, func() {
		if ui.Button(t.Cancel).Outline().Disabled(cs.busy).Clicked() && !cs.busy {
			ui.After(func() { a.cancelReview(cs) })
		}
		confirm := t.Continue
		if session.Push {
			confirm = t.CommitAndPush
		}
		if ui.Button(confirm).Primary().Disabled(cs.busy || !r.answered()).Clicked() {
			ui.After(func() { a.confirmReview(p, target) })
		}
	})
	if closed && !cs.busy {
		ui.After(func() { a.cancelReview(cs) })
	}
}

// drawCommitReviewStep declares one repository of a review in the checkout of target.
// question is the push of it the user is asked about, nil when there is none.
func (a *App) drawCommitReviewStep(target commitTarget, n int, id string, question *core.PushTargetQuestion, busy bool) {
	r, t := target.state.review, a.text.Commit
	session := r.prep.Session
	state := session.States[id]
	action := t.StepCommit
	switch {
	case session.Results[id].Status == core.CommitCommitted || session.Results[id].Status == core.CommitPushPending:
		action = t.StepPushOnly
	case session.Push:
		action = t.StepPush
	}
	branch := strings.TrimPrefix(state.Branch, "refs/heads/")
	if branch == "" {
		branch = t.DetachedHead
	}
	head := t.NoCommits
	if state.Head != "" {
		head = state.Head[:min(len(state.Head), 10)]
	}
	ui.Key(id)
	ui.Column().FillWidth().Gap(4).Children(func() {
		ui.Text(t.Step(n+1, action, target.repositoryName(id))).Weight(gfx.WeightMedium).Ellipsis()
		ui.Text(t.Where(branch, head)).Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
		if question != nil {
			a.drawCommitTarget(r, *question, busy)
		}
		for _, staged := range state.StagedPaths {
			ui.Key(staged)
			ui.Row().FillWidth().Items(ui.Center).Gap(6).PadX(8).Children(func() {
				ui.Icon(fileicons.ForFile(path.Base(staged), a.colors.Dark)).Size(14, 14).Color(a.colors.Subtle)
				ui.Text(staged).FontSize(a.theme.Metrics.FontSizeS).Ellipsis().Grow(1)
			})
		}
	})
}

// drawCommitTarget declares the question of a push whose branch tracks one with another
// name: publish the branch under its own name, or push to the branch it tracks.
func (a *App) drawCommitTarget(r *commitReview, q core.PushTargetQuestion, busy bool) {
	t := a.text.Commit
	choice, picked := r.choices[q.RepositoryID]
	ui.Paragraph(t.TracksDifferent(q.LocalBranch, q.Upstream), 3).Color(a.colors.Warning)
	ui.Row().FillWidth().Gap(6).Children(func() {
		ui.Part("publish")
		publish := ui.Button(t.PublishTo(q.Remote, q.LocalBranch)).Primary().Disabled(busy)
		ui.Part("upstream")
		upstream := ui.Button(t.PushTo(q.Upstream)).Primary().Disabled(busy)
		if !picked || choice != core.PushTargetPublish {
			publish.Outline()
		}
		if !picked || choice != core.PushTargetUpstream {
			upstream.Outline()
		}
		if !busy && publish.Clicked() {
			r.choices[q.RepositoryID] = core.PushTargetPublish
		}
		if !busy && upstream.Clicked() {
			r.choices[q.RepositoryID] = core.PushTargetUpstream
		}
	})
}

// firstLine is the subject of a commit message.
func firstLine(message string) string {
	if i := strings.IndexByte(message, '\n'); i >= 0 {
		return message[:i]
	}
	return message
}
