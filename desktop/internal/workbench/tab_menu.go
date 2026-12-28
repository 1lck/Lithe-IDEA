package workbench

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/ui"
)

// The context menu of an editor tab, as the IDE's: close this tab, the others or all of them,
// with the rarer ways of closing (those on either side, the unmodified ones, all but the pinned
// ones) in a submenu; pin a file's tab; split the group, moving the tab into the new group; and
// for a file, its paths, Open In, select it in the Project tool window, its local history and
// its Git submenu. Pinned file tabs sit first in their group and survive Close Others, Close
// All but Pinned and the tab limit.

// tabMenuItems declares the menu of tab t in group, whose tabs are tabs.
func (a *App) tabMenuItems(group string, t shownTab, tabs []shownTab) func(*ui.MenuItems) {
	return func(menu *ui.MenuItems) {
		own := a.ownTabMenuItems(group, t, tabs)
		if d := t.doc; a.project != nil && d != nil && !d.virtual && d.path != "" {
			a.withFileMenus(a.project, pluginservice.FileMenuEditorTab, d.path, menu, own)
			return
		}
		own(menu)
	}
}

// ownTabMenuItems declares the window's entries of the menu of tab t.
func (a *App) ownTabMenuItems(group string, t shownTab, tabs []shownTab) func(*ui.MenuItems) {
	return func(menu *ui.MenuItems) {
		p := a.project
		if p == nil {
			return
		}
		language := a.language()
		menu.WidthRange(220, 300)
		at := slices.IndexFunc(tabs, func(s shownTab) bool { return s.member() == t.member() })
		closeAll := func(action string, keep func(i int, s shownTab) bool) {
			// The members are taken now: closing a tab changes the group the slice came from.
			var members []string
			for i, s := range tabs {
				if !keep(i, s) {
					members = append(members, s.member())
				}
			}
			ui.After(func() {
				a.performed(action, surfaceContextMenu)
				a.closeMembers(p, members)
			})
		}
		if a.withCommandKeys(menu.Item(i18n.Shared(language, "desktop.tab.close")), shortcuts.CloseTab).Icon(a.actionIcon(actionicons.Close)).Clicked() {
			ui.After(func() { a.closeTab(t) })
		}
		tabPinned := func(s shownTab) bool { return p.terms.bench.Group(group).IsPinned(s.member()) }
		if menu.Item(i18n.Shared(language, "native.closeOtherTabs")).Disabled(len(tabs) < 2).Clicked() {
			closeAll("editor.tabs.closeOthers", func(i int, s shownTab) bool { return i == at || tabPinned(s) })
		}
		if menu.Item(i18n.Shared(language, "native.closeAllTabs")).Clicked() {
			closeAll("editor.tabs.closeAll", func(int, shownTab) bool { return false })
		}
		menu.Sub(i18n.Shared(language, "desktop.contextMenu.moreClose"), func(sub *ui.MenuItems) {
			if sub.Item(i18n.Shared(language, "native.closeTabsToTheLeft")).Disabled(at <= 0).Clicked() {
				closeAll("editor.tabs.closeLeft", func(i int, s shownTab) bool { return i >= at || tabPinned(s) })
			}
			if sub.Item(i18n.Shared(language, "native.closeTabsToTheRight")).Disabled(at < 0 || at >= len(tabs)-1).Clicked() {
				closeAll("editor.tabs.closeRight", func(i int, s shownTab) bool { return i <= at || tabPinned(s) })
			}
			if sub.Item(i18n.Shared(language, "native.closeUnmodifiedTabs")).Clicked() {
				closeAll("editor.tabs.closeUnmodified", func(_ int, s shownTab) bool {
					return tabPinned(s) || s.doc == nil || s.doc.dirty()
				})
			}
			if slices.ContainsFunc(tabs, tabPinned) {
				sub.Separator()
				if sub.Item(i18n.Shared(language, "desktop.tab.closeAllButPinned")).Clicked() {
					closeAll("editor.tabs.closeAllButPinned", func(_ int, s shownTab) bool { return tabPinned(s) })
				}
			}
		})
		menu.Separator()
		d := t.doc
		file := d != nil && !d.virtual && d.path != ""
		if file {
			pinned := tabPinned(t)
			pin := i18n.Shared(language, "desktop.tab.pin")
			if pinned {
				pin = i18n.Shared(language, "desktop.tab.unpin")
			}
			if menu.Item(pin).Icon(a.actionIcon(actionicons.Pin)).Clicked() {
				ui.After(func() { a.setTabPinned(p, group, d, !pinned) })
			}
		}
		a.tabSplitMenu(p, menu, group, t, len(tabs))
		if !file {
			return
		}
		menu.Separator()
		path := d.path
		_, inside := projectRelative(p.root, path)
		// A file outside the project has no path relative to it.
		a.copyPathMenuWith(menu, path, inside, "editor.tabs", func(paths *ui.MenuItems) {
			paths.Separator()
			if paths.Item(i18n.Shared(language, "native.copySourceLocation")).Clicked() {
				ui.After(func() { a.copyReferenceLocation(p, d) })
			}
		})
		a.openInMenu(p, menu, path, false)
		if !p.standalone && inside && menu.Item(i18n.Shared(language, "desktop.tab.selectInProject")).Icon(a.actionIcon(actionicons.Locate)).Clicked() {
			ui.After(func() {
				a.performed("editor.tabs.selectInProject", surfaceContextMenu)
				a.selectDocument(p, d.id)
				a.reduceChrome(core.SetChromeOpen(itemProject, true))
				a.revealActiveFile(p)
			})
		}
		if !p.standalone && inside {
			a.localHistoryMenu(p, menu, path, false)
		}
		if !a.fileVcsMenu(p, menu, path, nil) {
			a.fileGitMenu(p, menu, path, nil)
		}
	}
}

// tabSplitMenu declares the Split submenu of tab t in group, whose tab count is count: it splits
// the group to the right or below and moves the tab into the new group, as dragging the tab to
// that edge does, or moves the tab into an existing group immediately to the right. A group's
// only tab, and a tab of the docked group, cannot split it; only a group with a right neighbor
// can move a tab to the right group.
func (a *App) tabSplitMenu(p *project, menu *ui.MenuItems, group string, t shownTab, count int) {
	language := a.language()
	docked := slices.Contains(dockedGroups, group)
	splitDisabled := count < 2 || docked
	rightGroup := ""
	if !docked {
		rightGroup = rightEditorGroup(p.terms.layout, group)
	}
	member := t.member()
	split := func(action string, side edge) {
		ui.After(func() {
			a.performed(action, surfaceContextMenu)
			a.dropTab(member, dropTarget{kind: dropSplit, group: group, edge: side})
		})
	}
	menu.Sub(i18n.Shared(language, "desktop.contextMenu.split"), func(sub *ui.MenuItems) {
		if sub.Item(i18n.Shared(language, "desktop.contextMenu.splitMoveRight")).Disabled(splitDisabled).Clicked() {
			split("editor.tabs.splitRight", edgeRight)
		}
		if sub.Item(i18n.Shared(language, "desktop.contextMenu.splitMoveDown")).Disabled(splitDisabled).Clicked() {
			split("editor.tabs.splitDown", edgeBottom)
		}
		sub.Separator()
		if sub.Item(i18n.Shared(language, "desktop.contextMenu.moveToRightGroup")).Disabled(rightGroup == "").Clicked() {
			ui.After(func() { a.moveTabToRightGroup(p, group, member) })
		}
	})
}

// moveTabToRightGroup moves member out of group into the existing group immediately to its right
// without duplicating it or opening a new split.
func (a *App) moveTabToRightGroup(p *project, group, member string) {
	if a.project != p || p == nil || slices.Contains(dockedGroups, group) {
		return
	}
	cur := p.terms.bench.GroupOf(member)
	if cur == nil || cur.ID != group {
		return
	}
	target := rightEditorGroup(p.terms.layout, group)
	if target == "" || target == group {
		return
	}
	dest := p.terms.bench.Group(target)
	if dest == nil {
		return
	}
	a.performed("editor.tabs.moveToRightGroup", surfaceContextMenu)
	a.dropTab(member, dropTarget{kind: dropJoin, group: target, index: len(dest.Members)})
}

// documentPinned reports whether a group pins document d's tab.
func (p *project) documentPinned(d *document) bool {
	member := documentMember(d.id)
	return p.terms.bench.GroupOf(member).IsPinned(member)
}

// closeMembers closes the tabs of the given group members, one after another.
func (a *App) closeMembers(p *project, members []string) {
	for _, member := range members {
		if a.project != p {
			return
		}
		g := p.terms.bench.GroupOf(member)
		if g == nil {
			continue
		}
		tabs, _ := a.groupTabs(g.ID)
		if i := slices.IndexFunc(tabs, func(s shownTab) bool { return s.member() == member }); i >= 0 {
			a.closeTab(tabs[i])
		}
	}
}

// setTabPinned pins or unpins the tab of document d in group; Core keeps the pin. A pinned
// tab moves to the end of the pinned tabs at the front of the group; an unpinned one to just
// after them.
func (a *App) setTabPinned(p *project, group string, d *document, pinned bool) {
	action := "editor.tabs.unpin"
	if pinned {
		action = "editor.tabs.pin"
	}
	a.performed(action, surfaceContextMenu)
	member := documentMember(d.id)
	if !a.reduceTerminals(p, p.terms.bench, core.PinEditor(group, member, pinned)) {
		return
	}
	g := p.terms.bench.Group(group)
	if g == nil {
		return
	}
	front := 0
	for _, m := range g.Members {
		if m != member && g.IsPinned(m) {
			front++
		}
	}
	a.reduceTerminals(p, p.terms.bench, core.DropEditorTab(core.EditorDrop{
		Member: member, Target: core.JoinEditorGroup(group, front), Docked: dockedGroups, Dockable: dockable(member),
	}))
}
