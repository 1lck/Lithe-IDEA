package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// shellMain declares the column between the stripes: the top row, which holds the editor and
// the columns of tool windows at its sides, and under it the bottom area when a bottom tool
// window is open. The columns and the panels have fixed sizes and the editor and the top
// row fill what is left; each splitter is declared right after the pane its Pos measures and
// before the next one, as Viva wants.
func (a *App) shellMain(plan shellPlan, open [slotCount]int, hidden *slot) {
	if a.layout.mainHook == nil {
		a.layout.mainHook = func(d *ui.DrawContext) { a.layout.mainRect = d.Rect }
	}
	ui.Column().Fill().Draw(a.layout.mainHook).Children(func() {
		ui.Row().Fill().Children(func() {
			if plan.left() {
				a.shellColumn(open, hidden, slotLeftTop, slotLeftBottom, shellSplitLeftColumn, plan.leftUpperH).Width(plan.leftW).Shrink(0)
				a.shellSplitter(shellSplitLeft).Mins(shellPanelMin, shellEditorMin)
			}
			a.editorArea()
			if plan.right() {
				a.shellSplitter(shellSplitRight).Mins(shellEditorMin, shellPanelMin)
				a.shellColumn(open, hidden, slotRightTop, slotRightBottom, shellSplitRightColumn, plan.rightUpperH).Width(plan.rightW).Shrink(0)
			}
		})
		if !plan.bottom() {
			return
		}
		a.shellSplitter(shellSplitBottom).Mins(plan.topMin, shellPanelHeightMin)
		ui.Row().Height(plan.bottomH).Children(func() {
			switch {
			case plan.bottomLeft && plan.bottomRight:
				a.shellPanel(slotBottomLeft, open[slotBottomLeft], hidden).Width(plan.bottomLeftW).Shrink(0)
				a.shellSplitter(shellSplitMid).Mins(shellPanelMin, shellPanelMin)
				a.shellPanel(slotBottomRight, open[slotBottomRight], hidden).Fill()
			case plan.bottomLeft:
				a.shellPanel(slotBottomLeft, open[slotBottomLeft], hidden).Fill()
			default:
				a.shellPanel(slotBottomRight, open[slotBottomRight], hidden).Fill()
			}
		})
	})
}

// shellColumn declares a column of tool windows beside the editor, which is the left or the
// right one depending on its slots. A column with one tool window open shows it over the
// whole height; with both open it shows the upper one (the top slot) over the lower one (the
// bottom slot), the upper one upperH high and the lower one filling, with the column's
// splitter between them. The caller gives the column its width. The splitter is declared
// right after the upper tool window, the pane its Pos measures.
func (a *App) shellColumn(open [slotCount]int, hidden *slot, top, bottom slot, which shellSplit, upperH float32) ui.Box {
	return ui.Column().Children(func() {
		switch {
		case open[top] >= 0 && open[bottom] >= 0:
			a.shellPanel(top, open[top], hidden).Height(upperH).Shrink(0)
			a.shellSplitter(which).Mins(shellPanelHeightMin, shellPanelHeightMin)
			a.shellPanel(bottom, open[bottom], hidden).Fill()
		case open[top] >= 0:
			a.shellPanel(top, open[top], hidden).Fill()
		default:
			a.shellPanel(bottom, open[bottom], hidden).Fill()
		}
	})
}

// shellSplitter declares one of the workbench's splitters. Its accessibility label is set
// because Viva's own is an English word that would ignore the chosen language.
func (a *App) shellSplitter(which shellSplit) ui.Box {
	// A shell splitter is the gap between rounded islands, not a line: Viva's
	// Splitter paints its theme border in the strip and thickens it on hover and
	// press, which framed the editor and panels like cards. Opacity 0 fades the
	// painted line and those highlights while the strip keeps its layout, hit
	// target, cursor and keyboard routing.
	return ui.Splitter(&a.layout.split[which]).Label(a.text.Panel.Resize).Opacity(0)
}

// tooltipSide is where the full text of a value the tool window in slot s cuts short with an
// ellipsis opens: toward the editor, on the inner side of the window's edge the slot lies
// along, as the tooltips of the stripe buttons open. A path the Commit tool window cuts short
// shows in full over the editor rather than over the rows below it, and the bottom area, along
// the window's bottom edge, opens it above the text on every row instead of below it on the
// upper rows and flipping above only on the rows near the edge.
func (s slot) tooltipSide() ui.TooltipSide {
	switch s {
	case slotLeftTop, slotLeftBottom:
		return ui.TooltipRight
	case slotRightTop, slotRightBottom:
		return ui.TooltipLeft
	}
	return ui.TooltipTop
}

// shellPanel declares the tool window open in slot s, the catalog item index: a header with
// its name and a button that hides it, over a body. Most tool windows have no contents yet,
// so their body says so, in the middle. The Git tool window has more in its header, the tabs
// its views will be shown under, and a body of its own on the log tab; the Terminal tool
// window of an open project holds that project's terminals, one tab each in its header, and
// the body shows the selected one.
func (a *App) shellPanel(s slot, index int, hidden *slot) ui.Box {
	tool := a.chrome.catalog[index]
	p := a.project
	tabbed := tool.id == itemGit
	m := a.chromeMetrics()
	header := m.headerHeight
	if tabbed || tool.id == itemTerminal || tool.id == itemCommit || tool.id == itemRun || tool.id == itemReferences || tool.id == itemProblems {
		header = min(header, panelHeaderHeight)
	}
	if tool.id == itemFind && p != nil {
		header = min(header, 39)
	}
	if tool.id == itemAgents {
		header = min(header, 40)
		if a.chat.WideHeader() {
			header = m.headerHeight + (agentchat.TabHeaderHeight - toolTitleHeight)
		}
	}
	ui.KeyInt(int(s))
	return ui.Column().Background(a.colors.Panel).Radius(workbenchPanelRadius).Clip().
		EllipsisTooltipOn(s.tooltipSide()).Children(func() {
		// A process that supplies the header gets the full panel. Declare the host controls
		// last, over its top right corner, without covering the rest of its input surface.
		custom := p != nil && p.remote == nil && tool.tool != nil && tool.tool.ProcessView != nil && tool.tool.Header == "plugin"
		if custom {
			a.toolBody(tool, p)
		}
		title := tool.label(a.text)
		ui.Part("header")
		headerRow := ui.Row().Height(header).Shrink(0).Items(ui.Center)
		if custom {
			headerRow = headerRow.Absolute().Top(0).Right(0).Width(m.headerButton+m.headerRight).PadSides(0, m.headerRight, 0, 0)
		} else {
			headerRow = headerRow.FillWidth().Gap(m.headerGap).PadSides(0, m.headerRight, 0, m.headerLeft)
		}
		headerRow = headerRow.HitWith(ui.ID(), i18n.Shared(a.language(), "desktop.panel.header"), gfx.HitOptions{Value: title, SkipFocus: true})
		headerRow.Children(func() {
			if custom {
				a.panelHideButton(m, s, hidden)
				return
			}
			// The Commit tool window's first tab carries its name, so a project's Commit tool
			// window shows its tabs without the title, which would only repeat it.
			// The Agent tool window shows the switcher of its conversations in place of its name
			// while one is shown.
			if tool.id == itemCommit && p != nil {
				a.commitTabs()
			} else if tool.id != itemAgents || !a.chat.SwitcherShown(p.chatProject()) {
				ui.Text(tool.label(a.text)).Color(a.colors.Text).Weight(gfx.WeightBold).Ellipsis()
			}
			if tabbed {
				a.gitTabs()
			}
			switch {
			case tool.id == itemTerminal && p != nil:
				// The tabs of the open project's terminals take the room a spacer would.
				a.terminalTabs()
			case tool.id == itemRun && p != nil:
				// So do the tabs of the Run window's executions.
				a.runSessionTabs(p)
			case tool.id == itemReferences && p != nil:
				// And the tab of the usages the References window shows.
				a.referencesSearchTab(p)
			case tool.id == itemProblems && p != nil:
				// The Problems window's File and Project tabs come before the spacer.
				a.problemsScopeTabs()
				ui.Spacer()
			case tool.id == itemAgents && a.chat.SwitcherShown(p.chatProject()):
				ui.Part("switcher")
				a.chat.Switcher(p.chatProject(), a.chat.SidebarConversation())
				ui.Spacer()
			default:
				ui.Spacer()
			}
			if tool.id == itemProject && p != nil {
				a.projectTreeActions(p)
			}
			if tool.id == itemStructure && p != nil {
				a.outlineActions(p)
			}
			if tool.id == itemBuild && p != nil {
				a.buildToolActions(p)
			}
			if tool.id == itemAgents && a.chat.HeaderShown(p.chatProject()) {
				a.chat.Actions(p.chatProject())
			}
			if tool.id == itemNotifications {
				a.notificationClearButton()
			}
			if tool.id == itemPorts && p != nil {
				a.remotePortsActions(p)
			}
			if tabbed && p != nil {
				a.drawGitActions(p)
			}
			if tool.id == itemTerminal && p != nil {
				label := i18n.Shared(a.language(), "desktop.settings.terminal.wordWrap")
				ui.Part("terminal-word-wrap")
				wrap := ui.Button(label).Icon(icons.WrapText).IconOnly().Ghost().Size(m.headerButton, m.headerButton).Shrink(0).Tooltip(label)
				if a.settings.TerminalBehavior.DisableWordWrap {
					wrap = wrap.Background(a.colors.Active)
				}
				if wrap.Clicked() {
					ui.After(func() {
						a.toggleTerminalWordWrap()
						if t := a.project.terms.selected(toolGroup); t != nil {
							a.focusTerminal(t.id)
						}
					})
				}
			}
			a.panelHideButton(m, s, hidden)
		})
		ui.ContextMenu(headerRow, func(menu *ui.MenuItems) {
			menu.WidthRange(180, 280)
			if menu.Item(i18n.SharedFormat(a.language(), "native.hideToolWindow", map[string]string{"arg1": title})).Clicked() {
				ui.After(func() {
					a.performed("workbench.toolWindow.hide", surfaceContextMenu)
					a.hidePanel(s)
				})
			}
		})
		if !custom {
			a.toolBody(tool, p)
		}
	})
}

func (a *App) panelHideButton(m chromeMetrics, s slot, hidden *slot) {
	hide := ui.Button(a.text.Panel.Hide).Icon(icons.Minus).IconOnly().Ghost().Size(m.headerButton, m.headerButton).Shrink(0).
		Tooltip(a.text.Panel.Hide)
	if hide.Clicked() {
		*hidden = s
	}
}

// remoteToolWindow reports whether the tool window id works in a remote workspace: the project
// listing, search and terminals run on the host, and so do Git's log and commit once the
// workspace is trusted (in safe mode they say so, as in a local project), and so does Run, for the
// built-in process runs; Ports exists only there.
func remoteToolWindow(id string) bool {
	switch id {
	case itemProject, itemNotifications, itemTerminal, itemFind, itemGit, itemCommit, itemRun, itemPorts:
		return true
	}
	return false
}

// toolBody declares the body of a tool window under its header: the component of the tool,
// or the placeholder of a tool that has no contents yet.
func (a *App) toolBody(tool item, p *project) {
	body := ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0)
	if p == nil {
		body.Children(func() { a.toolPlaceholder() })
		return
	}
	if p.remote != nil && !remoteToolWindow(tool.id) {
		// The tool window reads or runs the project on this computer, so it says it does not work
		// in a remote workspace yet.
		body.Children(func() { a.remoteLocalOnlyPanel() })
		return
	}
	body.Clip().Children(func() {
		switch tool.id {
		case itemGit:
			switch a.layout.gitTab {
			case gitTabLog:
				a.logPageView()
			case gitTabWorktrees:
				a.worktreePageView()
			default:
				a.consolePageView()
			}
		case itemTerminal:
			a.terminalToolBody(p)
		case itemCommit:
			switch a.layout.commitTab {
			case commitTabStash:
				a.stashPageView(p)
			case commitTabShelf:
				a.shelfPageView(p)
			default:
				a.commitPageView()
			}
		case historySlot, conversationSlot:
			a.drawConversation(p, tool.id)
		case itemProject:
			a.projectTree(p)
		case itemFind:
			a.searchPanel()
		case itemReferences:
			a.referencesPanel(p)
		case itemStructure:
			a.outlinePanel(p)
		case itemProblems:
			a.problemsPanel(p)
		case itemBuild:
			a.buildToolView(p)
		case itemAgents:
			a.chat.Panel(p.chatProject())
		case itemRun:
			a.runView(p)
		case itemTests:
			a.testsView(p)
		case itemDebug:
			a.debugView(p)
		case itemNotifications:
			ui.Part("notificationHistory")
			a.notificationsToolBody()
		case itemPorts:
			a.remotePortsView(p)
		default:
			switch {
			case tool.tool != nil && (tool.tool.View != "" || tool.tool.NativeView != nil):
				a.pluginViewBody(p, tool.tool)
			case tool.tool != nil && tool.tool.ProcessView != nil:
				a.processViewBody(p, tool.tool)
			case tool.tool != nil && tool.tool.Web != "":
				a.pluginWebBody(tool, p)
			case tool.tool != nil:
				a.pluginTextBody(tool.tool)
			case tool.vcs != nil:
				a.vcsView(p, tool)
			default:
				a.toolPlaceholder()
			}
		}
	})
}

func (a *App) toolPlaceholder() {
	ui.Row().Fill().Items(ui.Center).PadX(shellContentPad).Children(func() {
		ui.Paragraph(a.text.Panel.Placeholder, 3).Grow(1).TextCenter().Color(a.colors.Subtle)
	})
}

// toolIconButton declares an icon button of a tool window and reports a click on it. on
// shows it pressed, for the buttons that toggle a view; a disabled one is dimmed and takes no
// click. It returns the button, for a menu or a popover to hang from.
func (a *App) toolIconButton(label string, icon gfx.Icon, on, disabled bool) (ui.Box, bool) {
	return a.gitToolButton(label, icon, on, disabled)
}

// toolIconButtonWithShortcut is toolIconButton whose hover hint appends the active keymap
// binding for shortcutID when one is bound.
func (a *App) toolIconButtonWithShortcut(label, shortcutID string, icon gfx.Icon, on, disabled bool) (ui.Box, bool) {
	return a.iconButtonWithTooltip(label, a.actionTooltip(label, shortcutID), icon, on, disabled)
}

// gitTabs declares the tabs of the Git tool window's header and takes a click on one as the
// new selection. The tabs may give up width, with the Log tab's branch cut, before they push
// the hide button out of a narrow panel.
func (a *App) gitTabs() {
	labels := [3]string{a.text.Git.Log, a.text.Git.Worktrees, a.text.Git.Console}
	if p := a.project; p != nil && p.log.reference != "" {
		labels[0] = a.text.Git.LogTab(p.log.referenceLabel)
	}
	ui.Key("git-tabs")
	a.toolTabs(&a.layout.gitTab, labels[:])
}

// The tabs of the Git tool window, in their order on its header.
const (
	gitTabLog = iota
	gitTabWorktrees
	gitTabConsole
	gitTabCount
)

// commitTabs declares the tabs of the Commit tool window's header: the local changes, the
// stashes and the shelves.
func (a *App) commitTabs() {
	lang := a.language()
	labels := [3]string{i18n.Shared(lang, "workbench.commit"), i18n.Shared(lang, "native.stash"), i18n.Shared(lang, "git.saved.tab")}
	ui.Key("commit-tabs")
	a.toolTabs(&a.layout.commitTab, labels[:])
}

// The tabs of the Commit tool window, in their order on its header.
const (
	commitTabChanges = iota
	commitTabStash
	commitTabShelf
	commitTabCount
)

// toolTabs declares the tabs of a tool window's header, as the macOS tool windows draw them
// and as the Terminal's tabs are drawn: each as wide as its label, the selected one on the
// active background and the others lit while the pointer is on them. selected is the index
// of the selected tab, and a click selects another. The row may shrink, the labels cut, in a
// narrow panel.
func (a *App) toolTabs(selected *int, labels []string) {
	a.toolTabsWith(*selected, labels, func(index int) { *selected = index })
}

// toolTabsWith is toolTabs for a selection the caller keeps its own way: selected is the
// index of the selected tab, and choose takes the index of a clicked one after the frame.
func (a *App) toolTabsWith(selected int, labels []string, choose func(int)) {
	ui.Row().Shrink(1).MinWidth(0).Height(min(panelHeaderHeight, a.chromeMetrics().headerHeight)).Items(ui.Center).Gap(2).Clip().Children(func() {
		for i, label := range labels {
			ui.KeyInt(i)
			on := i == selected
			chip := ui.Row().Height(rowHeight).Shrink(1).MinWidth(0).Items(ui.Center).PadX(toolTabPad).
				Radius(a.theme.Metrics.RadiusItem()).
				HitWith(ui.ID(), label, gfx.HitOptions{
					Role: gfx.RoleTab, Cursor: gfx.PointerCursorHand, Selected: on,
					PosInSet: int32(i + 1), SetSize: int32(len(labels)),
				}).
				Pressed(ui.Look{}.Background(a.colors.Active))
			if on {
				chip = chip.Background(a.colors.TabIdle).Stroke(1, a.colors.TabIdleBorder).Radius(6)
			} else {
				chip = chip.Hover(ui.Look{}.Background(a.colors.Hover))
			}
			chip.Children(func() {
				text := ui.Text(label).Ellipsis().Shrink(1)
				if on {
					text.Color(a.colors.Text)
				} else {
					text.Color(a.colors.Subtle).StateFrom(chip).Hover(ui.Look{}.Color(a.colors.Text))
				}
			})
			if chip.Clicked() {
				index := i
				ui.After(func() { choose(index) })
			}
		}
	})
}

// emptyEditorHint is a command an empty editor shows with its shortcuts.
type emptyEditorHint struct {
	label string
	// command is the keymap command whose fixed gesture and bindings are shown.
	command string
}

// editorArea declares the editor area. Once a terminal has been dragged into it, or a file
// opened, it is the groups of tabs those are in (see editorGroups). Until then there is no
// editor, so it shows what an empty one shows: the commands that open something and where to
// drop files, which is also where a dragged tab opens the first group. The shortcuts are key
// symbols, not words, and so are not translated. They come from the keymap, so each platform
// shows its own defaults and a user's changes, the same as the menus.
func (a *App) editorArea() {
	if a.editorGroups() {
		return
	}
	if a.documentOnly {
		ui.Column().Fill().Center().Background(a.colors.Editor).Children(func() {
			ui.Text(i18n.Shared(a.language(), "desktop.singleFile.help")).Color(a.colors.Subtle)
			if ui.Button(i18n.Shared(a.language(), "desktop.singleFile.openFile")).Outline().Clicked() {
				ui.After(a.chooseStandaloneFile)
			}
		})
		return
	}
	hints := [...]emptyEditorHint{
		{a.text.Editor.SearchEverywhere, "search.everywhere"},
		{a.text.Editor.FindInFiles, "search.files"},
	}
	if p := a.project; p != nil && p.remote != nil {
		// The notice that says what works in a remote workspace, or that it is in safe mode, stands
		// over its empty editor.
		ui.Part("remote")
		ui.Column().Fill().Children(func() {
			ui.Part("safeMode")
			a.safeModeNotice(p)
			a.emptyEditorHints(hints[:])
		})
		return
	}
	a.emptyEditorHints(hints[:])
}

// emptyEditorHints declares an empty editor: the commands that find something to open, with
// their shortcuts.
func (a *App) emptyEditorHints(hints []emptyEditorHint) {
	editor := ui.Column().Fill().Clip().Center().Pad(shellContentPad).Background(a.colors.Editor).Radius(workbenchPanelRadius).Children(func() {
		ui.Column().FillWidth().MaxWidth(shellHintWidth).Children(func() {
			// Labels end and shortcuts start at one line down the middle, so the two read as
			// columns however long the words are.
			for _, hint := range hints {
				keys := a.shortcutHint(hint.command).withGesture
				ui.Row().Height(rowHeight).Items(ui.Center).Gap(12).Children(func() {
					ui.Text(hint.label).Color(a.colors.Subtle).TextEnd().Ellipsis().FillWidth()
					ui.Text(keys).Color(a.colors.Text).FillWidth()
				})
			}
		})
	})
	a.term.emptyHook(editor)
}
