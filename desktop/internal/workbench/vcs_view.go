package workbench

import (
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the tool window of a plugin version control provider: the working copy it
// shows and where it is, the toolbar of the provider's actions, and either the local changes over
// the commit area or the revisions. What Core found decides which working copies exist, and what
// the provider negotiated decides which actions show. State and actions are in vcs.go.

const (
	// vcsListHeight is the first height of the revisions over the details of one, and vcsListMin
	// the least either keeps. The changes over the commit area share the Commit window's sizes.
	vcsListHeight = 240
	vcsListMin    = 80
	// vcsRollbackShown is how many paths the rollback dialog names before it only counts them.
	vcsRollbackShown = 8
)

// vcsView declares the window of the provider of it in project p.
func (a *App) vcsView(p *project, it item) {
	window, s, lang := it.vcs, &p.vcs, a.language()
	// A project in safe mode runs no provider (errVcsSafeMode), so the window offers trust in
	// place of working copies it could neither list nor change.
	if p.safeMode() {
		ui.Column().Fill().Background(a.colors.Editor).Children(func() {
			a.safeModePanel(p, i18n.Shared(lang, "desktop.trust.vcsSafeMode"))
		})
		return
	}
	// The first paint of the window starts the detection, as the Run window starts its own:
	// After only runs in the paint of a click, and nothing has to be clicked here.
	if !s.detected && !s.detecting {
		a.detectVcsRoots(p)
	}
	ui.Column().Fill().Background(a.colors.Editor).Children(func() {
		if reason := s.rejection(window.PluginID); reason != "" {
			a.panelMessage(reason, a.theme.Danger)
			return
		}
		switch {
		case !s.detected:
			a.gitEmpty(i18n.Shared(lang, "native.detectingWorkingCopies"))
			return
		case s.failure != "":
			a.vcsDetectAgain(p, s.failure, a.theme.Danger)
			return
		}
		a.drawVcsAmbiguous(p, window)
		if s.detection.Truncated {
			a.vcsWarning(i18n.Shared(lang, "native.theWorkspaceIsTooLargeToSearchCompletelySomeWorkingCopiesMayBeMissing"))
		}
		t, ok := p.vcsTarget(it.id, window)
		if !ok {
			message := i18n.SharedFormat(lang, "native.noArg1WorkingCopyWasDetectedInThisWorkspace", map[string]string{"arg1": window.DisplayName})
			a.vcsDetectAgain(p, message, a.colors.Subtle)
			return
		}
		a.syncVcsChangeListSettings(t.view, t.state)
		a.drawVcsHeader(p, t)
		ui.Divider()
		if t.view.tab == vcsTabConsole {
			a.drawVcsConsole(p, t)
			return
		}
		a.drawVcsToolbar(p, t)
		ui.Divider()
		if t.view.tab == vcsTabHistory && t.showsHistory() {
			a.drawVcsHistory(p, t)
		} else {
			a.drawVcsChanges(p, t)
		}
	})
	if t, ok := p.vcsTarget(it.id, window); ok {
		switch {
		case t.view.checks != nil:
			a.drawVcsCommitChecks(p, t)
		case t.view.rollback != nil:
			a.drawVcsRollbackDialog(p, t)
		case t.view.deleteModal != nil:
			a.drawVcsDeleteDialog(p, t)
		case t.state.lists.dialog != changeListNoDialog:
			a.drawVcsChangeListDialog(p, t)
		}
	}
}

// vcsWarning declares a line that says what the window may not show.
func (a *App) vcsWarning(message string) {
	ui.Row().FillWidth().Shrink(0).PadX(8).PadY(4).Children(func() {
		ui.Paragraph(message, 3).Grow(1).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
	})
}

// vcsDetectAgain declares a message in place of the working copies, with the button that has
// Core look for them again.
func (a *App) vcsDetectAgain(p *project, message string, color gfx.Color) {
	ui.Column().Fill().Center().Gap(8).PadX(shellContentPad).Children(func() {
		ui.Paragraph(message, 4).FillWidth().TextCenter().Color(color)
		if ui.Button(i18n.Shared(a.language(), "native.detectAgain2")).Outline().Disabled(p.vcs.detecting).Clicked() {
			ui.After(func() {
				a.performed("vcs.detect", surfaceButton)
				a.detectVcsRoots(p)
			})
		}
	})
}

// vcsRootLabel names a working copy or an ambiguous directory by its place in the workspace.
func (a *App) vcsRootLabel(id string) string {
	if id == "" {
		return i18n.Shared(a.language(), "native.theWorkspace")
	}
	return id
}

// drawVcsAmbiguous declares, for each directory holding the metadata of the window's VCS among
// others, the question of which one manages it, with a button for each candidate.
func (a *App) drawVcsAmbiguous(p *project, window *vcsWindow) {
	s, lang := &p.vcs, a.language()
	for _, directory := range s.ambiguous(window.Vcs) {
		ui.Key("ambiguous:" + directory.ID)
		ui.Column().FillWidth().Shrink(0).Gap(6).PadX(8).PadY(6).Children(func() {
			ui.Paragraph(i18n.SharedFormat(lang, "native.arg1HoldsTheMetadataOfSeveralVersionControlSystemsChooseTheOneThatManagesIt",
				map[string]string{"arg1": a.vcsRootLabel(directory.ID)}), 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
			ui.Row().FillWidth().Gap(6).Children(func() {
				for _, vcs := range directory.Vcs {
					name := vcs
					if descriptor := s.detection.Provider(vcs); descriptor != nil && descriptor.DisplayName != "" {
						name = descriptor.DisplayName
					}
					ui.Key(vcs)
					if ui.Button(name).Outline().Small().Disabled(s.detecting).Clicked() {
						id, chosen := directory.ID, vcs
						ui.After(func() {
							a.performed("vcs.mapRoot", surfaceButton)
							a.mapVcsRoot(p, id, chosen)
						})
					}
				}
			})
		})
		ui.Divider()
	}
}

// showsHistory reports whether the History tab and pane are shown for t: either repository
// history is negotiated, or single-file history is active (awaiting capability negotiation,
// supported by fileHistory, or holding a failure to show and dismiss).
func (t vcsTarget) showsHistory() bool {
	if t.view == nil || t.state == nil {
		return false
	}
	return t.view.can(core.VcsCapabilityHistory) ||
		(t.state.historyPath != "" && (len(t.view.capabilities) == 0 || t.view.can(core.VcsCapabilityFileHistory) || t.state.historyFailure != ""))
}

// drawVcsHeader declares the working copy the window shows, a picker when Core found several,
// where it is in the repository, and the tabs of the changes and the revisions.
func (a *App) drawVcsHeader(p *project, t vcsTarget) {
	lang := a.language()
	roots := p.vcs.roots(t.window.Vcs)
	ui.Row().Height(panelHeaderHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(8).Children(func() {
		if len(roots) > 1 {
			ids := make([]string, len(roots))
			for index, root := range roots {
				ids[index] = root.ID
			}
			selected := t.view.root
			ui.Part("vcs-root")
			ui.Select(&selected, ids, a.vcsRootLabel).
				Label(i18n.Shared(lang, "native.workingCopy")).Shrink(1).MinWidth(0).MaxWidth(240)
			if selected != t.view.root {
				ui.After(func() {
					t.view.selectRoot(selected)
				})
			}
		} else {
			ui.Text(a.vcsRootLabel(t.root.ID)).Weight(gfx.WeightMedium).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		}
		if _, ok := a.kernel.(vcsOwnerKernel); ok {
			d := p.selectedDocument(p.docs.group)
			disabled := t.view.locating || t.view.isBusy() || t.view.checks != nil || d == nil || d.virtual || d.scratch || p.vcs.detecting
			ui.Part("locateOwner")
			if a.gitIconButton(i18n.Shared(lang, "desktop.vcsOwner.locate"), icons.Locate, false, disabled) {
				ui.After(func() { a.locateVcsOwner(p, t) })
			}
		}
		if head := vcsHeadLine(t.state.status); head != "" {
			ui.Text(head).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
		}
		ui.Spacer()
		showHistory := t.showsHistory()
		tabs := []vcsTab{vcsTabChanges}
		if showHistory {
			tabs = append(tabs, vcsTabHistory)
		}
		tabs = append(tabs, vcsTabConsole)
		activeTab := t.view.tab
		if activeTab == vcsTabHistory && !showHistory {
			activeTab = vcsTabChanges
		}
		previousTab := activeTab
		ui.Part("vcs-tabs")
		ui.Tabs(&activeTab, tabs, func(tab vcsTab) string {
			switch tab {
			case vcsTabHistory:
				return i18n.Shared(lang, "native.history")
			case vcsTabConsole:
				return i18n.Shared(lang, "git.console.title")
			default:
				return i18n.Shared(lang, "native.changes")
			}
		}).Shrink(0)
		if activeTab != previousTab {
			t.view.tab = activeTab
			a.invalidator.Invalidate()
		}
	})
}

// vcsHeadLine is where the working copy is: its revision, branch and remote location, as the
// provider names them.
func vcsHeadLine(status *core.VcsStatusReply) string {
	if status == nil {
		return ""
	}
	var parts []string
	if label := status.Head.Revision.Label(); label != "" {
		parts = append(parts, label)
	}
	for _, part := range []*string{status.Head.Branch, status.Head.Location} {
		if part != nil && *part != "" {
			parts = append(parts, *part)
		}
	}
	return strings.Join(parts, " · ")
}

// drawVcsToolbar declares the provider's actions on the working copy and the selected change:
// read the changes again, update the working copy, roll back or show the diff of the selected
// change, mark its conflict resolved, clean up the working copy, and look for working copies
// again. An action shows only when the provider negotiated it.
func (a *App) drawVcsToolbar(p *project, t vcsTarget) {
	lang, view, state := a.language(), t.view, t.state
	busy := view.isBusy()
	change := state.change(state.selected)
	ui.Row().Height(logToolbarHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(4).PadX(6).Children(func() {
		if a.gitIconButton(i18n.Shared(lang, "desktop.gitReview.refresh"), icons.RefreshCw, false, state.loading) {
			ui.After(func() {
				a.performed("vcs.refresh", surfaceButton)
				a.refreshVcsStatus(p, t)
				if state.historyLoaded {
					a.loadVcsHistory(p, t, false)
				}
			})
		}
		if view.can(core.VcsCapabilityUpdate) && a.gitIconButton(i18n.Shared(lang, "native.updateProject"), icons.ArrowDownToLine, false, busy) {
			ui.After(func() { a.updateVcs(p, t) })
		}
		if a.gitIconButton(i18n.Shared(lang, "git.showDiff"), icons.Eye, false, change == nil) {
			selected := *change
			ui.After(func() { a.showVcsDiff(p, t, selected) })
		}
		if a.gitIconButton(i18n.Shared(lang, "native.rollBack.variant2"), icons.Undo2, false, busy || change == nil || !vcsVersioned(change)) {
			paths := vcsPaths(change)
			ui.After(func() { view.rollback = paths })
		}
		if view.can(core.VcsCapabilityFileHistory) && a.gitIconButton(i18n.Shared(lang, "desktop.files.showHistory"), icons.History, false, change == nil || !vcsVersioned(change)) {
			selected := *change
			ui.After(func() { a.showVcsFileHistory(p, t, selected.Path, surfaceButton) })
		}
		if view.can(core.VcsCapabilityAnnotate) && a.gitIconButton(i18n.Shared(lang, "git.blame.annotate"), icons.FileText, false, change == nil || !vcsVersioned(change)) {
			selected := *change
			ui.After(func() { a.openVcsBlame(p, t, selected.Path, surfaceButton) })
		}
		if view.can(core.VcsCapabilityConflicts) && a.gitIconButton(i18n.Shared(lang, "native.markAsResolved"), icons.CircleCheck, false,
			busy || change == nil || vcsSection(change) != vcsSectionConflicts) {
			paths := []string{change.Path}
			ui.After(func() { a.resolveVcs(p, t, paths) })
		}
		if view.can(core.VcsCapabilityCleanup) && a.gitIconButton(i18n.Shared(lang, "native.cleanUpWorkingCopy"), icons.Eraser, false, busy) {
			ui.After(func() { a.cleanupVcs(p, t) })
		}
		ui.Spacer()
		if a.gitIconButton(i18n.Shared(lang, "native.detectAgain2"), icons.Locate, false, p.vcs.detecting) {
			ui.After(func() {
				a.performed("vcs.detect", surfaceButton)
				a.detectVcsRoots(p)
			})
		}
	})
}

// drawVcsChanges declares the changes of the working copy over the commit area, and the result
// of the last action.
func (a *App) drawVcsChanges(p *project, t vcsTarget) {
	lang, view, state := a.language(), t.view, t.state
	if state.statusDirty && !state.loading {
		a.refreshVcsStatusAuto(p, t)
	} else if state.status == nil && !state.loading && state.failure == "" {
		a.refreshVcsStatus(p, t)
	}
	view.commit.begin()
	if state.status != nil {
		if !state.lists.read && !state.lists.running && state.lists.failed == nil {
			a.queueVcsChangeLists(p, t, changeListJob{})
		}
		if state.status.Truncated {
			a.vcsWarning(i18n.Shared(lang, "native.thereAreTooManyChangesToListSomeAreNotShown"))
		}
		a.drawVcsChangeListBar(p, t)
	}
	// The commit area keeps its height and the changes take the rest, as in the Commit window,
	// so a short tool window still shows the message and the Commit button.
	a.drawCommitBody(&view.commit, "vcs.commit.area", func() ui.Box { return a.drawVcsChangeList(p, t) },
		func() ui.Box { return a.drawVcsCommitArea(p, t) })
	for _, line := range []struct {
		text  string
		color gfx.Color
	}{{view.notice, a.colors.Success}, {view.failure, a.theme.Danger}} {
		if line.text != "" {
			ui.Row().FillWidth().Shrink(0).PadX(8).PadY(4).Children(func() {
				ui.Paragraph(line.text, 3).Grow(1).FontSize(a.theme.Metrics.FontSizeS).Color(line.color)
			})
		}
	}
}

// drawVcsChangeList declares the changes of the working copy by section, or why there are none.
func (a *App) drawVcsChangeList(p *project, t vcsTarget) ui.Box {
	lang, state := a.language(), t.state
	ui.Part("vcs-changes")
	return ui.Column().FillWidth().Clip().Children(func() {
		switch {
		case state.failure != "":
			a.panelMessage(state.failure, a.theme.Danger)
		case state.status == nil:
			a.gitEmpty(i18n.Shared(lang, "native.readingChanges"))
		case len(state.rows) == 0:
			a.gitEmpty(i18n.Shared(lang, "native.noLocalChanges"))
		default:
			var rowKeys rowkey.Keys
			ui.List(&state.list, len(state.rows), func(item ui.ListRow) {
				item.Element.Height(logItemHeight).FillWidth().Children(func() {
					if state.rows[item.Index].change < 0 {
						a.drawVcsSection(p, t, item.Index, &rowKeys)
						return
					}
					a.drawVcsChangeRow(p, t, item.Index, &rowKeys)
				})
			}).Scrollbars().Label(i18n.Shared(lang, "native.changes")).Grow(1).FillWidth().PadY(4)
		}
	})
}

// Refreshing status or regrouping files can leave the header and counts
// unchanged. A deferred click only applies to the rows that were painted.
func (a *App) vcsIncludeClick(p *project, t vcsTarget, index int, next bool) func() {
	state := t.state
	version := state.rowsVersion
	return func() {
		if !a.currentVcsTarget(p, t) || a.vcsChangeListsBusy(t) || state.rowsVersion != version {
			return
		}
		row := state.rows[index]
		if row.change >= 0 {
			state.setIncluded(index, next)
			return
		}
		for i := index + 1; i <= index+row.count; i++ {
			state.setIncluded(i, next)
		}
	}
}

// drawVcsSection declares the title of a section of the changes, with how many it holds
// and, for Conflicts when supported, the entry to open the conflict resolution dialog.
func (a *App) drawVcsSection(p *project, t vcsTarget, index int, rowKeys *rowkey.Keys) {
	lang, row := a.language(), t.state.rows[index]
	if row.section == vcsSectionChangeList {
		list, ok := t.state.lists.list(row.listID)
		if !ok {
			list = core.ChangeList{ID: row.listID}
		}
		title := a.changeListName(list)
		if row.listID == t.state.lists.activeID() {
			title += i18n.Shared(lang, "git.changelists.activeSuffix")
		}
		all := row.count > 0 && row.included == row.count
		next := !all
		busy := a.vcsChangeListsBusy(t) || row.count == 0
		ui.Key(rowKeys.Next("changelist:" + row.listID))
		ui.Row().Height(logItemHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(6).PadX(8).Children(func() {
			if a.treeCheckbox(&all, title).Disabled(busy).Clicked() {
				ui.After(a.vcsIncludeClick(p, t, index, next))
			}
			ui.Text(title).Weight(gfx.WeightMedium).Ellipsis().Shrink(1)
			ui.Text(strconv.Itoa(row.count)).Muted().Shrink(0)
		})
		return
	}
	title := i18n.Shared(lang, "native.changes")
	switch row.section {
	case vcsSectionConflicts:
		title = i18n.Shared(lang, "native.conflicts")
	case vcsSectionUnversioned:
		title = i18n.Shared(lang, "native.unversionedFiles")
	}
	count := row.count
	ui.Key(rowKeys.Next("section:" + strconv.Itoa(row.section)))
	ui.Row().MinHeight(logItemHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(6).PadX(8).Children(func() {
		ui.Text(title).Weight(gfx.WeightMedium).Ellipsis().Shrink(1)
		ui.Text(strconv.Itoa(count)).Muted().Shrink(0)
		if row.section == vcsSectionConflicts && t.view.can(core.VcsCapabilityConflicts) && count > 0 {
			ui.Spacer()
			ui.Part("resolveConflicts")
			if ui.Button(i18n.Shared(lang, "desktop.gitConflicts.resolve")).Small().Outline().Shrink(0).Disabled(t.view.isBusy()).Clicked() {
				ui.After(func() { a.showVcsConflicts(p, t, "", surfaceButton) })
			}
		}
	})
}

// drawVcsChangeRow declares the row of one change: whether it is in the commit, its name and
// folder in the color of its status, what else the provider says of it, and its status. A click
// selects it, a double click opens its diff, and its context menu has the actions on it.
func (a *App) drawVcsChangeRow(p *project, t vcsTarget, index int, rowKeys *rowkey.Keys) {
	lang, view, state := a.language(), t.view, t.state
	change := &state.status.Changes[state.rows[index].change]
	busy := view.isBusy()
	selected := change.Path == state.selected || state.lists.marked[change.Path]
	section := vcsSection(change)
	dir, name := path.Split(change.Path)
	ui.Key(rowKeys.Next(change.Path))
	row := ui.Row().Height(logItemHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(6).
		PadSides(0, 8, 0, float32(8+logIndent)).Hover(ui.Look{}.Background(a.colors.Hover)).
		HitWith(ui.ID(), change.Path, gfx.HitOptions{Cursor: gfx.PointerCursorHand})
	if selected {
		row = row.Background(a.colors.Selection)
	}
	current := *change
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		menu.WidthRange(180, 260)
		if menu.Item(i18n.Shared(lang, "git.showDiff")).Clicked() {
			ui.After(func() { a.showVcsDiff(p, t, current) })
		}
		if vcsVersioned(&current) {
			if view.can(core.VcsCapabilityAnnotate) {
				if menu.Item(i18n.Shared(lang, "git.blame.annotate")).Clicked() {
					ui.After(func() { a.openVcsBlame(p, t, current.Path, surfaceContextMenu) })
				}
			}
			if view.can(core.VcsCapabilityFileHistory) {
				if menu.Item(i18n.Shared(lang, "desktop.files.showHistory")).Icon(a.actionIcon(actionicons.History)).Clicked() {
					ui.After(func() { a.showVcsFileHistory(p, t, current.Path, surfaceContextMenu) })
				}
			}
		}
		if current.Status == "unversioned" && view.can(core.VcsCapabilityFileOperations) {
			menu.Separator()
			if menu.Item(i18n.Shared(lang, "vcs.commitFiles.addToVcs")).Icon(a.actionIcon(actionicons.Add)).Disabled(busy).Clicked() {
				ui.After(func() { a.addVcsPaths(p, t, []string{current.Path}, surfaceContextMenu) })
			}
		}
		if section == vcsSectionConflicts && view.can(core.VcsCapabilityConflicts) {
			if menu.Item(i18n.Shared(lang, "desktop.gitConflicts.resolve")).Icon(a.actionIcon(actionicons.Diff)).Disabled(busy).Clicked() {
				ui.After(func() { a.showVcsConflicts(p, t, current.Path, surfaceContextMenu) })
			}
			if menu.Item(i18n.Shared(lang, "native.markAsResolved")).Disabled(busy).Clicked() {
				ui.After(func() { a.resolveVcs(p, t, []string{current.Path}) })
			}
		}
		if section != vcsSectionConflicts {
			a.vcsChangeListMenuItems(p, t, current, menu)
		}
		if vcsVersioned(&current) {
			menu.Separator()
			if menu.Item(i18n.Shared(lang, "native.rollBack.variant2")).Destructive().Disabled(busy).Clicked() {
				ui.After(func() { view.rollback = vcsPaths(&current) })
			}
			if current.Status != "deleted" && current.Status != "missing" && view.can(core.VcsCapabilityFileOperations) {
				if menu.Item(i18n.Shared(lang, "vcs.commitFiles.deleteAction")).Icon(a.actionIcon(actionicons.Delete)).Destructive().Disabled(busy).Clicked() {
					ui.After(func() { a.openVcsDeleteDialog(p, t, []string{current.Path}, true) })
				}
			}
		} else if current.Status != "deleted" && current.Status != "missing" {
			menu.Separator()
			if menu.Item(i18n.Shared(lang, "vcs.commitFiles.deleteAction")).Icon(a.actionIcon(actionicons.Delete)).Destructive().Disabled(busy).Clicked() {
				ui.After(func() { a.openVcsDeleteDialog(p, t, []string{current.Path}, false) })
			}
		}
	})
	row.Children(func() {
		included := state.included(change)
		next := !included
		if ui.Checkbox(&included, "").Label(i18n.Shared(lang, "native.includeInCommit")).
			Disabled(a.vcsChangeListsBusy(t) || section == vcsSectionConflicts).Clicked() {
			ui.After(a.vcsIncludeClick(p, t, index, next))
		}
		ui.Icon(fileicons.ForFile(name, a.colors.Dark)).Size(14, 14).Color(a.colors.Subtle)
		ui.Text(name).Color(a.vcsStatusColor(change)).Ellipsis().Shrink(0).MaxWidth(320)
		ui.Text(strings.TrimSuffix(dir, "/")).Muted().Ellipsis().Grow(1)
		if detail := a.vcsChangeDetail(change); detail != "" {
			ui.Text(detail).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
		}
		ui.Text(a.vcsStatusTitle(change.Status)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
	})
	if row.Clicked() {
		info, _ := ui.Canvas().ClickInfo()
		mods := info.Modifiers
		ui.After(func() { a.clickVcsChangeRow(p, t, current, mods) })
	}
	if row.DoubleClicked() {
		ui.After(func() { a.showVcsDiff(p, t, current) })
	}
}

// vcsStatusColor is the color of a change's name by its status.
func (a *App) vcsStatusColor(change *core.VcsChange) gfx.Color {
	switch {
	case vcsSection(change) == vcsSectionConflicts, change.Status == "unversioned":
		return a.colors.Warning
	case change.Status == "added" || change.Status == "copied":
		return a.colors.Success
	case change.Status == "deleted" || change.Status == "missing":
		return a.colors.Deleted
	case change.Status == "ignored":
		return a.colors.Subtle
	}
	return a.colors.Accent
}

// vcsStatusTitle names a status of the contract.
func (a *App) vcsStatusTitle(status string) string {
	lang := a.language()
	switch status {
	case "added":
		return i18n.Shared(lang, "native.added")
	case "copied":
		return i18n.Shared(lang, "native.copied")
	case "deleted":
		return i18n.Shared(lang, "native.deleted")
	case "missing":
		return i18n.Shared(lang, "native.missing")
	case "renamed":
		return i18n.Shared(lang, "native.renamed")
	case "replaced":
		return i18n.Shared(lang, "native.replaced")
	case "typeChanged":
		return i18n.Shared(lang, "native.typeChanged")
	case "unversioned":
		return i18n.Shared(lang, "native.unversioned")
	case "ignored":
		return i18n.Shared(lang, "native.ignored")
	case "conflicted":
		return i18n.Shared(lang, "native.conflicted")
	case "switched":
		return i18n.Shared(lang, "native.switched")
	}
	return i18n.Shared(lang, "native.modified")
}

// vcsChangeDetail is what the provider says of a change beyond its status: where it moved from,
// a tree conflict, a lock, and changed properties.
func (a *App) vcsChangeDetail(change *core.VcsChange) string {
	lang := a.language()
	var details []string
	if change.OldPath != nil && *change.OldPath != change.Path {
		details = append(details, i18n.SharedFormat(lang, "native.movedFromArg1", map[string]string{"arg1": *change.OldPath}))
	}
	for _, flag := range change.Flags {
		switch flag {
		case "treeConflict":
			details = append(details, i18n.Shared(lang, "native.treeConflict"))
		case "locked":
			details = append(details, i18n.Shared(lang, "native.lockedInThisWorkingCopy"))
		case "lockedByOther":
			details = append(details, i18n.Shared(lang, "native.lockedByAnotherUser"))
		case "propertiesModified":
			details = append(details, i18n.Shared(lang, "native.propertiesModified"))
		}
	}
	return strings.Join(details, " · ")
}

// drawVcsCommitArea declares the commit message, the button that commits the included changes,
// how many are included, and, for a VCS without a separate push, that a commit goes to the
// repository right away.
func (a *App) drawVcsCommitArea(p *project, t vcsTarget) ui.Box {
	view, state, text, lang := t.view, t.state, a.text.Commit, a.language()
	busy := view.isBusy()
	ready := !a.vcsChangeListsBusy(t) && state.activeIncluded > 0 && strings.TrimSpace(view.message.Text()) != ""
	return ui.Column().FillWidth().Clip().Pad(8).Gap(6).Children(func() {
		message := ui.TextArea(&view.message, text.MessageLabel, text.MessagePlaceholder).FillWidth().Grow(1).Disabled(busy)
		if message.Shortcut(ui.Primary, "enter") && ready {
			ui.After(func() { a.commitVcs(p, t, surfaceShortcut) })
		}
		if !view.can(core.VcsCapabilityPush) {
			ui.Paragraph(i18n.Shared(lang, "desktop.vcs.commitDirectly"), 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		}
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
			label := text.Commit
			if view.checking {
				label = i18n.Shared(lang, "desktop.commitChecks.checking")
			} else if view.busy == core.VcsCheckin {
				label = text.Committing
			}
			if ui.Button(label).Primary().Disabled(!ready).Clicked() {
				ui.After(func() { a.commitVcs(p, t, surfaceButton) })
			}
			ui.Spacer()
			count := state.activeIncluded
			ui.Text(i18n.SharedFormat(lang, "native.arg1FilesSelected", map[string]string{"arg1": strconv.Itoa(count)})).
				FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
			a.drawVcsCommitOptions(p, view)
		})
	})
}

func (a *App) drawVcsCommitOptions(p *project, view *vcsView) {
	t := a.text.Commit
	button, clicked := a.gitToolButton(t.Options, icons.Settings, view.optionsOpen, false)
	if clicked {
		view.optionsOpen = !view.optionsOpen
		if view.optionsOpen && p != nil && len(p.runConfigs.list) == 0 && !p.runConfigs.loading {
			ui.After(func() { a.refreshRunConfigurations(p) })
		}
	}
	spec := ui.PopoverSpec{Side: components.PopoverRight, Align: ui.End, Width: 360}
	ui.Popover(button, &view.optionsOpen, spec, func() {
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(520).Children(func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				a.drawCommitCheckOptions(p, func() bool { return view.isBusy() }, preCommitCheckCapabilities{
					allowAnalyze:     true,
					allowCodeActions: true,
					allowRunConfig:   true,
				})
			})
		})
	})
}

func (a *App) drawVcsCommitChecks(p *project, t vcsTarget) {
	view := t.view
	a.drawCommitChecksModal(p, view.checks, t.root.Path, view.isBusy(),
		func() { a.cancelVcsCommitChecks(view) },
		func() { a.commitVcsAnyway(p, t) },
	)
}

// drawVcsHistory declares the revisions of the working copy, newest first, over the selected
// one's message and changed paths, with the button that reads older revisions.
func (a *App) drawVcsHistory(p *project, t vcsTarget) {
	lang, view, state := a.language(), t.view, t.state
	if state.historyPending && !state.historyLoading {
		a.loadVcsHistoryWith(p, t, false, true)
	} else if !state.historyLoaded && !state.historyLoading && state.historyFailure == "" {
		a.loadVcsHistory(p, t, false)
	}
	if state.historyPath != "" {
		clearLabel := i18n.Shared(lang, "desktop.vcs.closeFileHistory")
		if view.can(core.VcsCapabilityHistory) {
			clearLabel = i18n.Shared(lang, "desktop.vcs.showAllHistory")
		}
		ui.Part("vcs-file-history-bar")
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).PadX(8).PadY(4).Background(a.colors.Hover).Children(func() {
			ui.Icon(icons.History).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
			ui.Text(i18n.SharedFormat(lang, "desktop.vcs.fileHistoryScope", map[string]string{"path": state.historyPath})).
				FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis().Grow(1).MinWidth(0)
			if ui.Button(clearLabel).Outline().Small().Clicked() {
				ui.After(func() { a.clearVcsFileHistory(p, t) })
			}
		})
		ui.Divider()
	}
	switch {
	case state.historyFailure != "" && len(state.history) == 0:
		a.panelMessage(state.historyFailure, a.theme.Danger)
		return
	case !state.historyLoaded:
		a.gitEmpty(a.text.Git.Loading)
		return
	case len(state.history) == 0:
		a.gitEmpty(i18n.Shared(lang, "native.noRevisions"))
		return
	}
	a.split("vcs.history.list", &view.split, vcsListHeight)
	if !view.revisions.Changed() && view.revisions.Selected() != state.revision {
		view.revisions.Select(state.revision)
	}
	ui.Part("vcs-history")
	ui.Column().FillWidth().Height(view.split.Pos).Shrink(0).Clip().Children(func() {
		ui.List(&view.revisions, len(state.history), func(row ui.ListRow) {
			a.drawVcsRevisionRow(row, &state.history[row.Index], row.Index == state.revision)
		}).Scrollbars().Label(i18n.Shared(lang, "native.history")).Grow(1).FillWidth()
		if view.revisions.Changed() {
			if index := view.revisions.Selected(); index >= 0 && index < len(state.history) {
				ui.After(func() { state.revision = index })
			}
		}
		if state.cursor != nil || state.historyFailure != "" {
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(8).PadY(4).Children(func() {
				if ui.Button(i18n.Shared(lang, "native.loadMore")).Outline().Small().Disabled(state.historyLoading || state.cursor == nil).Clicked() {
					ui.After(func() {
						a.performed("vcs.history.loadMore", surfaceButton)
						a.loadVcsHistory(p, t, true)
					})
				}
				if state.historyFailure != "" {
					ui.Text(state.historyFailure).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Ellipsis().Grow(1)
				}
			})
		}
	})
	ui.Splitter(&view.split).Mins(vcsListMin, vcsListMin).Label(a.text.Panel.Resize)
	ui.Part("vcs-revision")
	ui.Scroll().Scrollbars().Grow(1).FillWidth().Children(func() {
		if state.revision < 0 || state.revision >= len(state.history) {
			return
		}
		entry := &state.history[state.revision]
		ui.Column().FillWidth().Pad(8).Gap(4).Children(func() {
			ui.Wrap(entry.Message).Color(a.colors.Text)
			for index := range entry.Changes {
				change := &entry.Changes[index]
				ui.Key(change.Path)
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(vcsStatusLetter(change.Status)).Color(a.vcsStatusColor(change)).Shrink(0)
					ui.Text(change.Path).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
					if detail := a.vcsChangeDetail(change); detail != "" {
						ui.Text(detail).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					}
				})
			}
			if entry.ChangesTruncated {
				ui.Text(i18n.Shared(lang, "native.thereAreTooManyChangesToListSomeAreNotShown")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning)
			}
		})
	})
}

// drawVcsRevisionRow declares the row of one revision: its name, the first line of its message,
// its author and its local date.
func (a *App) drawVcsRevisionRow(row ui.ListRow, entry *core.VcsHistoryEntry, selected bool) {
	box := row.Element.Height(logItemHeight).Items(ui.Center).Gap(6).PadX(8).Radius(a.theme.Metrics.RadiusItem())
	if selected {
		box = box.Background(a.colors.Selection)
	} else {
		box = box.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	summary, _, _ := strings.Cut(entry.Message, "\n")
	box.Children(func() {
		ui.Text(entry.Revision.Label()).Weight(gfx.WeightMedium).Color(a.colors.Text).Shrink(0)
		ui.Text(summary).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		ui.Spacer()
		if entry.Author != nil {
			ui.Text(*entry.Author).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MaxWidth(160)
		}
		if entry.Date != nil {
			ui.Text(vcsDate(*entry.Date)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		}
	})
}

// vcsDate is a revision's date in local time, or as the provider wrote it when it is not a
// timestamp of the contract.
func vcsDate(date string) string {
	if at, err := time.Parse(time.RFC3339, date); err == nil {
		return at.Local().Format(logDateFormat)
	}
	return date
}

// drawVcsRollbackDialog declares the dialog that confirms discarding the local edits of the
// paths it names, which cannot be undone.
func (a *App) drawVcsRollbackDialog(p *project, t vcsTarget) {
	lang, view := a.language(), t.view
	paths := view.rollback
	open, confirmed := true, false
	spec := ui.ModalSpec{Width: 440, Description: i18n.Shared(lang, "native.localEditsToTheseFilesAreLost")}
	closed := ui.Modal(&open, i18n.Shared(lang, "native.rollBackTheSelectedChanges"), spec, func() {
		ui.Column().FillWidth().Gap(4).Children(func() {
			for index, path := range paths {
				if index == vcsRollbackShown {
					ui.Text(i18n.SharedFormat(lang, "native.arg1FilesSelected", map[string]string{"arg1": strconv.Itoa(len(paths))})).Muted()
					break
				}
				ui.Text(path).Color(a.colors.Text).Ellipsis()
			}
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
			open = false
		}
		if ui.Button(i18n.Shared(lang, "native.rollBack")).Danger().Disabled(view.isBusy()).Clicked() {
			confirmed = true
		}
	})
	switch {
	case confirmed && !view.isBusy():
		ui.After(func() {
			view.rollback = nil
			a.rollbackVcs(p, t, paths)
		})
	case closed || !open:
		ui.After(func() { view.rollback = nil })
	}
}
