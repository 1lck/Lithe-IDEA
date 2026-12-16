package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the popovers of the log tab: the menu of its actions, and the four
// filters the chips of the filter bar open.

// toggleLogPopover opens a popover of the log tab, or closes it when it is open.
func (a *App) toggleLogPopover(p *project, which logPopover) {
	l, v := &p.log, &a.logView
	if l.popover == which {
		l.popover = logPopoverNone
		return
	}
	l.popover = which
	switch which {
	case logPopoverUser:
		v.userSearch.SetText("")
		v.focus = logUserSearchID
	case logPopoverPath:
		v.pathField.SetText(l.path)
		v.focus = logPathID
	}
}

// drawLogPopover declares the filter popover which, when it is the open one, hangs off its
// chip. A press outside it, or Escape, closes it.
func (a *App) drawLogPopover(p *project, which logPopover, anchor ui.Box) {
	l := &p.log
	if l.popover != which {
		return
	}
	width := float32(logPopoverWidth)
	if which == logPopoverPath || which == logPopoverRoots {
		width = logPathWidth
	}
	open := true
	spec := ui.PopoverSpec{Align: ui.Start, Offset: 4, Width: width, ConsumeOutsidePress: true}
	ui.Popover(anchor, &open, spec, func() {
		switch l.popover {
		case logPopoverBranch:
			a.drawLogBranchFilter(p)
		case logPopoverUser:
			a.drawLogUserFilter(p)
		case logPopoverDate:
			a.drawLogDateFilter(p)
		case logPopoverPath:
			a.drawLogPathFilter(p)
		case logPopoverRoots:
			a.drawLogRoots(p)
		}
	})
	if !open {
		l.popover = logPopoverNone
	}
}

// drawLogMenu declares the menu of the Git actions under its button in the Git tool window's
// header, while it is open.
func (a *App) drawLogMenu(p *project, button ui.Box) {
	l, g := &p.log, a.text.Git
	if l.popover != logPopoverMenu {
		return
	}
	open := true
	ui.Menu(button, &open, func(menu *ui.MenuItems) {
		if menu.Item(g.FetchAll).Disabled(l.sync.busy).Clicked() {
			ui.After(func() { a.fetchAll(p, surfaceMenu) })
		}
		if menu.Item(g.FetchOptions).Disabled(l.sync.busy).Clicked() {
			ui.After(func() { a.openFetchOptions(p) })
		}
		if menu.Item(g.UpdateBranch).Disabled(currentUpdateBranchName(p) == "" || l.sync.busy).Clicked() {
			ui.After(func() { a.updateCurrentBranch(p, surfaceMenu) })
		}
		if menu.Item(a.text.Sync.Pull.MenuItem).Disabled(l.sync.busy).Clicked() {
			ui.After(func() { a.openPullDialog(p) })
		}
		if menu.Item(g.RefreshLog).Clicked() {
			ui.After(func() { a.runLogView(p, logViewRefresh) })
		}
		if menu.Item(i18n.Shared(a.language(), "desktop.github.pullRequests")).Clicked() {
			ui.After(func() { a.openPullRequests(p) })
		}
		if a.canManageGitTracking(p) && menu.Item(i18n.Shared(a.language(), "desktop.git.branchTracking")).Clicked() {
			ui.After(func() { a.openGitTracking(p, surfaceMenu, "") })
		}
		if a.canOpenGitReflog(p) && menu.Item(i18n.Shared(a.language(), "desktop.git.reflog")).Clicked() {
			ui.After(func() { a.openGitReflog(p, surfaceMenu) })
		}
		menu.Separator()
		if menu.Item(g.ShowChanges).Clicked() {
			ui.After(func() {
				a.performed("git.showChanges", surfaceMenu)
				a.showChanges()
			})
		}
	})
	if !open {
		l.popover = logPopoverNone
	}
}

// drawBranchSettingsMenu declares the menu of the reference pane's settings under its button,
// while it is open. The macOS menu also shows the repositories of the linked worktrees in the
// pane; the pane lists one repository's references, so that choice has nothing to act on yet.
func (a *App) drawBranchSettingsMenu(p *project, button ui.Box) {
	l, g := &p.log, a.text.Git
	if l.popover != logPopoverBranchSettings {
		return
	}
	lang := a.language()
	root := p.logRepositoryRoot()
	grouped := a.branchGroupByPrefix(p, root)
	groupDisabled := a.branch.busy || l.loading || l.sync.busy || p.historyBusy()
	open := true
	ui.Menu(button, &open, func(menu *ui.MenuItems) {
		if menu.Item(i18n.Shared(lang, "desktop.branch.groupByPrefix")).Checked(grouped).Disabled(groupDisabled).Clicked() {
			ui.After(func() { a.toggleBranchGroupByPrefix(p, root, surfaceMenu) })
		}
		if menu.Item(i18n.Shared(lang, "desktop.branch.favoritesOnly")).Checked(l.favoritesOnly).Clicked() {
			ui.After(func() { a.toggleLogFavoritesOnly(p, surfaceMenu) })
		}
		menu.Separator()
		if menu.Item(g.FetchOptions).Disabled(l.sync.busy).Clicked() {
			ui.After(func() { a.openFetchOptions(p) })
		}
	})
	if !open {
		l.popover = logPopoverNone
	}
}

// drawLogBranchFilter declares the references the log can walk.
func (a *App) drawLogBranchFilter(p *project) {
	l := &p.log
	ui.Scroll().Scrollbars().FillWidth().MaxHeight(logListMaxHeight).Children(func() {
		if a.logMenuItem("all", a.text.Git.AllReferences, l.reference == "", false) {
			ui.After(func() {
				l.popover, l.refSelected = logPopoverNone, ""
				a.setLogReference(p, "", "")
			})
		}
		for _, s := range l.sections[:2] {
			if len(s.refs) == 0 {
				continue
			}
			ui.Divider().PadY(4)
			for _, r := range s.refs {
				if a.logMenuItem(r.FullName, r.ShortName, l.reference == r.FullName, false) {
					ui.After(func() {
						l.popover, l.refSelected = logPopoverNone, r.FullName
						a.setLogReference(p, r.FullName, r.ShortName)
					})
				}
			}
		}
	})
}

// drawLogUserFilter declares the user filter: a search over the authors of the loaded
// commits.
func (a *App) drawLogUserFilter(p *project) {
	l, v, g := &p.log, &a.logView, a.text.Git
	query := strings.ToLower(strings.TrimSpace(v.userSearch.Text()))
	ui.Row().PadY(4).PadX(4).Children(func() {
		ui.TextField(&v.userSearch, g.SearchUsers, g.SearchUsers, ui.WithID(logUserSearchID)).Grow(1)
	})
	ui.Scroll().Scrollbars().FillWidth().MaxHeight(logListMaxHeight).Children(func() {
		if l.user != "" {
			if a.logMenuItem("clear", g.ClearFilter, false, false) {
				ui.After(func() { a.setLogUser(p, "") })
			}
		}
		shown := 0
		for _, user := range l.logUsers() {
			if query != "" && !strings.Contains(strings.ToLower(user), query) {
				continue
			}
			shown++
			if a.logMenuItem("user/"+user, user, l.user == user, false) {
				ui.After(func() { a.setLogUser(p, user) })
			}
		}
		if shown == 0 {
			ui.Text(g.NoMatchingUsers).Muted().TextCenter().FillWidth().PadY(12)
		}
	})
}

func (a *App) setLogUser(p *project, user string) {
	l := &p.log
	l.popover = logPopoverNone
	if l.user == user {
		return
	}
	l.user = user
	if !l.loading {
		a.reproject(p, 0)
	}
}

// drawLogDateFilter declares the date presets.
func (a *App) drawLogDateFilter(p *project) {
	l, g := &p.log, a.text.Git
	labels := [logDateCount]string{g.AnyTime, g.Today, g.Yesterday, g.Last7Days, g.Last30Days}
	for d := logAnyTime; d < logDateCount; d++ {
		if a.logMenuItem("date/"+labels[d], labels[d], l.date == d, false) {
			ui.After(func() {
				l.popover = logPopoverNone
				if l.date != d {
					l.date = d
					if !l.loading {
						a.reproject(p, 0)
					}
				}
			})
		}
	}
	if l.hasMore {
		ui.Divider()
		ui.Paragraph(g.OlderOutside, 3).Muted().FontSize(a.theme.Metrics.FontSizeS).PadX(8).PadY(4)
	}
}

// drawLogPathFilter declares the path filter: a field and the buttons that apply it. The popover
// already keeps its content off its edges, so the field and the roots take no padding of their
// own, as the other filters' rows do not.
func (a *App) drawLogPathFilter(p *project) {
	l, v, g := &p.log, &a.logView, a.text.Git
	apply := func(value string) {
		l.popover = logPopoverNone
		value = strings.TrimSpace(value)
		if l.path == value && l.fileHistoryRoot == "" {
			return
		}
		l.path, l.fileHistoryRoot = value, ""
		if !l.loading {
			a.reproject(p, 0)
		}
	}
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Text(g.PathTitle).Weight(gfx.WeightMedium)
		if ui.TextField(&v.pathField, g.PathTitle, g.PathPlaceholder, ui.WithID(logPathID)).FillWidth().Submitted() {
			ui.After(func() { apply(v.pathField.Text()) })
		}
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Part("clear")
			if ui.Button(g.Clear).Ghost().Clicked() {
				ui.After(func() {
					v.pathField.SetText("")
					apply("")
				})
			}
			ui.Spacer()
			ui.Part("cancel")
			if ui.Button(g.Cancel).Secondary().Clicked() {
				ui.After(func() { l.popover = logPopoverNone })
			}
			ui.Part("apply")
			if ui.Button(g.Apply).Primary().Clicked() {
				ui.After(func() { apply(v.pathField.Text()) })
			}
		})
	})
	if p.workspaceMode() {
		ui.Divider()
		a.drawLogRoots(p)
	}
}

// drawLogRoots declares the repositories of the project folder, as IDEA's root filter lists the
// roots of a project with several: each in its color, with its box checked while the log walks it.
// A box adds its repository to the ones the log walks, or takes it out, and the log lists the
// commits of every checked repository in one list by date; a click on a name walks that repository
// alone. Select All checks every box.
func (a *App) drawLogRoots(p *project) {
	l := &p.log
	lang := a.language()
	repos := p.workspaceRepositories()
	all := true
	for _, repo := range repos {
		all = all && p.logChosen(repo.id)
	}
	ui.Column().FillWidth().Gap(2).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(8).PadX(8).Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.nested.roots")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Grow(1)
			ui.Part("roots-all")
			if ui.Button(i18n.Shared(lang, "desktop.nested.rootsAll")).Ghost().Disabled(all).Clicked() {
				ids := make([]string, len(repos))
				for i, repo := range repos {
					ids[i] = repo.id
				}
				ui.After(func() { a.chooseLogRepos(p, ids) })
			}
		})
		for _, repo := range repos {
			ui.Key("root/" + repo.id)
			checked := p.logChosen(repo.id)
			item := ui.Row().Height(logItemHeight+2).FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(8).
				Radius(a.theme.Metrics.RadiusItem()).
				HitWith(ui.ID(), repo.name, gfx.HitOptions{Role: gfx.RoleMenuItem, Selected: checked}).
				Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
			toggled := false
			item.Children(func() {
				on := checked
				label := i18n.SharedFormat(lang, "desktop.nested.rootToggle", map[string]string{"name": repo.name})
				toggled = ui.Checkbox(&on, "").Label(label).Clicked()
				a.drawRepositorySwatch(p, repo.id)
				ui.Text(repo.name).Color(a.colors.Text).Ellipsis().Grow(1)
			})
			id := repo.id
			switch {
			case toggled:
				ui.After(func() { a.toggleLogRoot(p, id) })
			case item.Clicked():
				ui.After(func() {
					l.popover = logPopoverNone
					a.chooseLogRepos(p, []string{id})
				})
			}
		}
	})
}

// logMenuItem declares one item of a popover, named key among its siblings, with a check mark
// when it is chosen, and reports a click on it.
func (a *App) logMenuItem(key, label string, checked, disabled bool) bool {
	ui.Key(key)
	item := ui.Row().Height(logItemHeight+2).FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(8).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleMenuItem}).Disabled(disabled)
	if !disabled {
		item = item.Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
	}
	item.Children(func() {
		if checked {
			ui.Icon(icons.Check).Size(14, 14).Color(a.colors.Accent)
		} else {
			ui.Row().Size(14, 14).Shrink(0)
		}
		color := a.colors.Text
		if disabled {
			color = a.colors.Subtle
		}
		ui.Text(label).Color(color).Ellipsis().Grow(1)
	})
	return !disabled && item.Clicked()
}
