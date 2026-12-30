package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

const (
	// runTreeRatio is the share of the Run window's body the execution tree takes until the
	// divider is dragged; runTreeMinWidth and runConsoleMinWidth keep both panes usable.
	runTreeRatio       = 0.32
	runTreeMinWidth    = 180
	runConsoleMinWidth = 240
	// runStartedLayout is how the tree writes when an execution started, as IntelliJ IDEA's
	// Run window does; the words around it are translated (RunMessages.StartedAt).
	runStartedLayout = "2006/01/02 15:04"
	// runTreeIcon is the side of the status icon in the tree, runToolIcon that of the
	// Run, Tests, and Performance toolbar icons, and runTreeChevron the width of the disclosure toggle slot.
	runTreeIcon    = 16
	runToolIcon    = 16
	runTreeChevron = 16
)

// runView declares the Run tool window as IntelliJ IDEA lays it out. Its header holds one tab
// per plugin group or standalone/detached execution (runSessionTabs); the body shows the active
// tab's execution tree beside the selected execution's console, with rerun and stop on the left
// and the console's own actions on its right. While the Output tab is selected the body shows the
// plugins' output channels instead (pluginOutputView).
func (a *App) runView(p *project) {
	body := ui.Column().Fill().Background(a.colors.Editor)
	if p.runShowsOutput() {
		body.Children(func() {
			ui.Part("pluginOutput")
			a.pluginOutputView(p)
		})
		return
	}
	tab, run, ok := p.activeRunTab()
	if !ok || run == nil {
		body.Children(func() { a.panelMessage(a.text.Run.Empty, a.colors.Subtle) })
		return
	}
	body.Children(func() {
		ui.Row().Fill().Clip().Children(func() {
			a.runToolbar(p, run)
			ui.Divider()
			ui.Key(tab.key)
			a.runPanes(p, tab, run)
		})
	})
}

// runSessionTabs declares the header's tabs: one aggregated tab per plugin group and one tab per
// standalone or user-detached execution, oldest first. A click selects the tab; a finished tab's
// × closes its sessions; tabs can be dragged to reorder or merge back into their plugin group.
func (a *App) runSessionTabs(p *project) {
	tabs, shown := p.runTabs(), p.activeRun()
	outputs, outputOn := p.workflow.outputTab(), p.runShowsOutput()
	count := len(tabs)
	if outputs {
		count++
	}
	places := &a.dnd.runPlaces
	places.beginTabs()
	ui.Row().Grow(1).Shrink(1).MinWidth(0).FillHeight().Items(ui.Center).Gap(2).Clip().
		Draw(func(d *ui.DrawContext) {
			places.tabBar = d.Rect
		}).
		Children(func() {
			for index, tab := range tabs {
				tab := tab
				ui.Key(tab.key)
				on := !outputOn && shown != nil && tab.contains(shown.id)
				running := tab.anyRunning()
				remote := tab.anyRemote()
				portRun := tab.firstRunningWithPorts()
				tooltip := tab.label
				if remote {
					tooltip += "\n" + i18n.Shared(a.language(), "desktop.run.remote.badgeHelp")
				}
				chipID := ui.ID()
				firstID := ""
				if len(tab.entries) > 0 {
					firstID = tab.entries[0].id
				}
				places.recordSource(chipID, runDragSource{
					isTreeRow: false,
					sessionID: firstID,
					tabKey:    tab.key,
					groupID:   tab.groupID,
					detached:  tab.detached,
					label:     tab.label,
				})
				placeIdx := places.addTab(runTabPlace{
					key:            tab.key,
					groupID:        tab.groupID,
					detached:       tab.detached,
					firstSessionID: firstID,
				})
				chip := ui.Row().Height(rowHeight).Shrink(1).MinWidth(0).Items(ui.Center).Gap(6).PadX(toolTabPad).
					Radius(a.theme.Metrics.RadiusItem()).
					HitWith(chipID, tab.label, gfx.HitOptions{
						Role: gfx.RoleTab, Cursor: gfx.PointerCursorHand, Selected: on,
						PosInSet: int32(index + 1), SetSize: int32(count),
					}).
					Tooltip(tooltip).
					Pressed(ui.Look{}.Background(a.colors.Active)).
					DragSource(&a.dnd.run).
					Draw(func(d *ui.DrawContext) {
						if placeIdx < len(places.tabs) {
							places.tabs[placeIdx].rect = d.Rect
						}
					})
				if a.dnd.run.Dragging() && a.dnd.run.Source() == chipID {
					chip = chip.Opacity(chromeDragDim)
				}
				if on {
					chip = chip.Background(a.colors.TabIdle).Stroke(1, a.colors.TabIdleBorder).Radius(6)
				} else {
					chip = chip.Hover(ui.Look{}.Background(a.colors.Hover))
				}
				if !running {
					// The × sits where the padding would end the tab.
					chip = chip.PadSides(0, 2, 0, toolTabPad)
				}
				var closeButton ui.Box
				chip.Children(func() {
					a.runTabStatusMark(tab, terminalChipIcon)
					text := ui.Text(tab.label).Ellipsis().Shrink(1)
					if on {
						text.Color(a.colors.Text)
					} else {
						text.Color(a.colors.Subtle).StateFrom(chip).Hover(ui.Look{}.Color(a.colors.Text))
					}
					if remote {
						ui.Part("host")
						a.runTabBadge(i18n.Shared(a.language(), "desktop.run.remote.badge"), on)
					}
					if portRun != nil {
						ui.Part("ports")
						a.runTabPortBadge(portRun, on)
					}
					if running {
						return
					}
					ui.Part("close")
					closeButton = ui.ButtonBase(a.text.Run.CloseSession).
						Size(terminalCloseSize, terminalCloseSize).Shrink(0).
						Radius(a.theme.Metrics.RadiusItem()).
						Hover(ui.Look{}.Background(a.colors.Hover)).
						Pressed(ui.Look{}.Background(a.colors.Active)).
						Focus(ui.Look{}.Ring(2, a.theme.Ring))
					closeButton.Children(func() {
						ui.Icon(icons.X).Size(terminalCloseIcon, terminalCloseIcon).Color(a.colors.Subtle).
							StateFrom(closeButton).Hover(ui.Look{}.Color(a.colors.Text))
					})
				})
				if tab.detached && tab.groupID != "" {
					ui.ContextMenu(chip, func(menu *ui.MenuItems) {
						if menu.Item(a.text.Run.MergeIntoGroup).Clicked() {
							ui.After(func() {
								if a.project == p {
									p.mergeRunSessions(firstID)
								}
							})
						}
						if !running && menu.Item(a.text.Run.CloseSession).Clicked() {
							ui.After(func() {
								if a.project == p {
									p.closeRunTab(tab)
								}
							})
						}
					})
				}
				switch {
				case !running && closeButton.Clicked():
					ui.After(func() {
						if a.project == p {
							p.closeRunTab(tab)
						}
					})
				case chip.Clicked():
					ui.After(func() {
						if a.project == p {
							p.selectRunTab(tab)
						}
					})
				}
			}
			if outputs {
				ui.Part("pluginOutput")
				a.runOutputTab(p, outputOn, count)
			}
			ui.Spacer()
		})
}

// runShowsOutput reports whether the Run window shows the plugins' output channels in place of
// an execution: while its Output tab is selected, or while there is no execution to show.
func (p *project) runShowsOutput() bool {
	return p.workflow.outputTab() && (p.workflow.shown || p.activeRun() == nil)
}

// runOutputTab declares the Output tab after the executions' tabs, which a plugin's output
// channel brings, drawn as their tabs are: a click shows the channels in the body
// (pluginOutputView), selecting an execution's tab shows that execution again
// (project.selectRun), and its × puts the tab away until a plugin creates or shows a channel
// again; the channels stay. It is the last of count tabs.
func (a *App) runOutputTab(p *project, on bool, count int) {
	label := a.text.Tools.Output
	chip := ui.Row().Height(rowHeight).Shrink(1).MinWidth(0).Items(ui.Center).Gap(6).PadSides(0, 2, 0, toolTabPad).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), label, gfx.HitOptions{
			Role: gfx.RoleTab, Cursor: gfx.PointerCursorHand, Selected: on,
			PosInSet: int32(count), SetSize: int32(count),
		}).
		Pressed(ui.Look{}.Background(a.colors.Active))
	if on {
		chip = chip.Background(a.colors.TabIdle).Stroke(1, a.colors.TabIdleBorder).Radius(6)
	} else {
		chip = chip.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	var closeButton ui.Box
	chip.Children(func() {
		ui.Icon(icons.FileText).Size(terminalChipIcon, terminalChipIcon).Shrink(0).Color(a.colors.Subtle)
		text := ui.Text(label).Ellipsis().Shrink(1)
		if on {
			text.Color(a.colors.Text)
		} else {
			text.Color(a.colors.Subtle).StateFrom(chip).Hover(ui.Look{}.Color(a.colors.Text))
		}
		ui.Part("close")
		closeButton = ui.ButtonBase(a.text.Editor.CloseTab).
			Size(terminalCloseSize, terminalCloseSize).Shrink(0).
			Radius(a.theme.Metrics.RadiusItem()).
			Hover(ui.Look{}.Background(a.colors.Hover)).
			Pressed(ui.Look{}.Background(a.colors.Active)).
			Focus(ui.Look{}.Ring(2, a.theme.Ring))
		closeButton.Children(func() {
			ui.Icon(icons.X).Size(terminalCloseIcon, terminalCloseIcon).Color(a.colors.Subtle).
				StateFrom(closeButton).Hover(ui.Look{}.Color(a.colors.Text))
		})
	})
	switch {
	case closeButton.Clicked():
		ui.After(func() {
			if a.project != p {
				return
			}
			a.performed("run.output.hide", surfaceButton)
			p.workflow.shown, p.workflow.hidden = false, true
		})
	case chip.Clicked():
		ui.After(func() {
			if a.project != p {
				return
			}
			a.performed("run.output.show", surfaceButton)
			p.workflow.shown = true
		})
	}
}

// runToolbar declares the column of the selected execution's actions left of its tree, as IDEA
// puts them: rerun, in green, which starts an ended execution again, and stop, in red, while it
// runs. A host's execution reruns only while no other one runs, since the window runs one at a
// time; a stop asked of a host's execution already stopping forces it.
func (a *App) runToolbar(p *project, run *runEntry) {
	ui.Column().FillHeight().Shrink(0).Gap(2).Pad(4).Children(func() {
		ui.Part("rerun")
		if a.runToolButton(a.text.Run.Rerun, icons.RotateCcw, a.colors.Success, run.running || !p.runRerunnable(run)) {
			ui.After(func() {
				if a.project == p && !run.running && p.runRerunnable(run) {
					a.rerunRun(p, run)
				}
			})
		}
		ui.Part("stop")
		if a.runToolButton(a.runStopLabel(run), icons.Square, a.theme.Danger, !run.running) {
			ui.After(func() {
				if a.project == p && run.running {
					a.stopRun(p, run)
				}
			})
		}
	})
}

// runRerunnable reports whether an ended execution can start again: a task only while the
// Build window runs no other, and a run at any time, replacing a run of the same key (startRun).
func (p *project) runRerunnable(run *runEntry) bool {
	return run.restart != nil && (run.operation == nil || run.operation.key != "" || p.build.operation == nil) || run.restart == nil && run.rerun != nil
}

// runStopLabel names stopping run: Stop, or Force Stop once a stop asked of a host's execution
// is under way.
func (a *App) runStopLabel(run *runEntry) string {
	if run.operation != nil && run.operation.cancelled {
		return i18n.Shared(a.language(), "desktop.process.forceStop")
	}
	return a.text.Build.Stop
}

// runToolButton declares an action of the Run window's toolbars: its icon in tint, as IDEA tints
// rerun and stop, dimmed and inert while disabled, and naming the action when the pointer rests
// on it. It reports a click. Viva's icon buttons draw their icon in the text color, so the
// toolbars draw their own on top of ui.ButtonBase.
func (a *App) runToolButton(label string, icon gfx.Icon, tint gfx.Color, disabled bool) bool {
	button := ui.ButtonBase(label).
		Size(shellHideSize, shellHideSize).Shrink(0).
		Radius(a.theme.Metrics.RadiusItem()).
		Disabled(disabled).
		Tooltip(label).
		Focus(ui.Look{}.Ring(2, a.theme.Ring))
	if !disabled {
		button = button.Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
	}
	button.Children(func() {
		mark := ui.Icon(icon).Size(runToolIcon, runToolIcon)
		if disabled {
			mark.Color(a.colors.Subtle).Opacity(0.5)
		} else {
			mark.Color(tint)
		}
	})
	return !disabled && button.Clicked()
}

// runToolSwitch declares a tinted switch of the Run and Tests toolbars on top of Viva's native
// ui.SwitchBase, keeping the active background while on and exact button hit bounds.
func (a *App) runToolSwitch(label string, icon gfx.Icon, tint gfx.Color, on bool) bool {
	state := on
	button := ui.SwitchBase(&state, label).
		Size(shellHideSize, shellHideSize).Shrink(0).HitOutset(0, 0, 0, 0).
		Radius(a.theme.Metrics.RadiusItem()).
		Tooltip(label).
		Pressed(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(2, a.theme.Ring))
	if on {
		button = button.Background(a.colors.Active)
	} else {
		button = button.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	button.Children(func() {
		ui.Icon(icon).Size(runToolIcon, runToolIcon).Color(tint)
	})
	return button.Changed()
}

// runToolToggle declares a switch of the Run window's toolbars, which keeps the background the
// Git console's switches take while it is on. It reports a click.
func (a *App) runToolToggle(label string, icon gfx.Icon, on bool) bool {
	return a.runToolSwitch(label, icon, a.colors.Text, on)
}

// runPanes declares the execution tree beside the selected execution's console, with the divider
// between them.
func (a *App) runPanes(p *project, tab runTab, run *runEntry) {
	split := &p.panels.runSplit
	a.splitRatio("run.tree", split, runTreeRatio)
	var tree, console ui.Box
	ui.Row().Fill().Clip().Children(func() {
		ui.Part("tree")
		tree = ui.Column().Children(func() { a.runTree(p, tab, run) })
		ui.Splitter(split).Mins(runTreeMinWidth, runConsoleMinWidth).Label(a.text.Panel.Resize)
		ui.Part("console")
		console = ui.Row().Children(func() {
			ui.Key(run.id)
			a.runConsole(p, run)
		})
	})
	tree.FillHeight().MinWidth(runTreeMinWidth).Shrink(1)
	console.Fill().MinWidth(runConsoleMinWidth)
	if a.elementShortcut(console, "editor.find") {
		focused := ui.Canvas().Focused()
		ui.After(func() {
			if a.project == p {
				a.openOutputFind(&run.find, &run.console, focused, surfaceShortcut)
			}
		})
	}
}

// runTree declares the scrollable execution tree of the active Run tab. When a plugin group tab
// aggregates several executions, each appears as a selectable collapsible node; clicking a node
// switches the console on the right, clicking its chevron expands or collapses its detail rows,
// and dragging a grouped node up to the tab bar detaches it into its own tab.
func (a *App) runTree(p *project, tab runTab, shown *runEntry) {
	places := &a.dnd.runPlaces
	multi := len(tab.entries) > 1
	ui.Part("scroll")
	ui.Scroll().Scrollbars().Grow(1).FillWidth().PadY(4).
		Draw(func(d *ui.DrawContext) {
			places.treePane = d.Rect
		}).
		Children(func() {
			// Each node is a container keyed by its session, so the parts inside it (its row,
			// its port pills) are named within that node: two services of one group that both
			// listen would otherwise give their pills the same names side by side.
			for _, entry := range tab.entries {
				ui.Key(entry.id)
				ui.Column().FillWidth().Shrink(0).Children(func() {
					a.runTreeNode(p, entry, entry == shown, multi)
				})
			}
		})
}

func (a *App) runTreeNode(p *project, run *runEntry, selected, multi bool) {
	status := a.runStatusText(run)
	duration := ""
	if !run.running {
		duration = a.text.Run.Duration(int(run.ended.Sub(run.started).Milliseconds()))
	}
	detail := runDetail(p, run)
	hasPorts := run.running && len(run.ports) > 0
	hasChildren := detail != "" || hasPorts
	expanded := hasChildren && p.runNodeExpanded(run)

	ui.Part("root")
	rowID := ui.ID()
	label := run.label + ", " + status
	if duration != "" {
		label += ", " + duration
	}
	draggable := run.groupID != "" && !run.detached
	if draggable {
		a.dnd.runPlaces.recordSource(rowID, runDragSource{
			isTreeRow: true,
			sessionID: run.id,
			groupID:   run.groupID,
			detached:  run.detached,
			label:     run.label,
		})
	}
	rowOpts := gfx.HitOptions{Role: gfx.RoleStatus, SkipFocus: true}
	if multi || draggable {
		rowOpts.Cursor = gfx.PointerCursorHand
		rowOpts.Selected = selected
	}
	row := ui.Row().FillWidth().Height(buildRowHeight).Shrink(0).Items(ui.Center).Gap(4).PadSides(0, 6, 0, 4).
		HitWith(rowID, label, rowOpts).Tooltip(status)
	if multi && selected {
		row = row.Background(a.colors.Selection).Radius(a.theme.Metrics.RadiusItem())
	} else if multi {
		row = row.Hover(ui.Look{}.Background(a.colors.Hover)).Radius(a.theme.Metrics.RadiusItem())
	}
	if draggable {
		row = row.DragSource(&a.dnd.run)
		if a.dnd.run.Dragging() && a.dnd.run.Source() == rowID {
			row = row.Opacity(chromeDragDim)
		}
	}

	var toggleButton, closeButton ui.Box
	row.Children(func() {
		if hasChildren {
			ui.Part("toggle")
			chevron := icons.ChevronRight
			toggleLabel := a.text.Run.ExpandDetails
			if expanded {
				chevron = icons.ChevronDown
				toggleLabel = a.text.Run.CollapseDetails
			}
			isExpanded := expanded
			toggleButton = ui.DisclosureBase(&isExpanded, toggleLabel).
				Size(runTreeChevron, runTreeChevron).Shrink(0).
				Radius(a.theme.Metrics.RadiusItem()).
				Tooltip(toggleLabel).
				Hover(ui.Look{}.Background(a.colors.Hover)).
				Pressed(ui.Look{}.Background(a.colors.Active)).
				Focus(ui.Look{}.Ring(2, a.theme.Ring))
			toggleButton.Children(func() {
				ui.Icon(chevron).Size(12, 12).Color(a.colors.Subtle).
					StateFrom(toggleButton).Hover(ui.Look{}.Color(a.colors.Text))
			})
		} else {
			ui.Part("indent")
			ui.Row().Size(runTreeChevron, runTreeChevron).Shrink(0)
		}

		a.runStatusMark(run, runTreeIcon)
		// The start follows the name with no gap, since its words begin with the separator.
		ui.Row().Shrink(1).MinWidth(0).Items(ui.Center).Children(func() {
			name := ui.Text(run.label).Color(a.colors.Text).Ellipsis().Shrink(1)
			if selected || !multi {
				name.Weight(gfx.WeightBold)
			}
			ui.Text(a.text.Run.StartedAt(run.started.Format(runStartedLayout))).Color(a.colors.Subtle).
				Ellipsis().Shrink(buildDetailShrink)
		})
		ui.Spacer()
		if duration != "" {
			ui.Text(duration).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		}
		if multi && !run.running {
			ui.Part("close")
			closeButton = ui.ButtonBase(a.text.Run.CloseSession).
				Size(terminalCloseSize, terminalCloseSize).Shrink(0).
				Radius(a.theme.Metrics.RadiusItem()).
				Hover(ui.Look{}.Background(a.colors.Hover)).
				Pressed(ui.Look{}.Background(a.colors.Active)).
				Focus(ui.Look{}.Ring(2, a.theme.Ring))
			closeButton.Children(func() {
				ui.Icon(icons.X).Size(terminalCloseIcon, terminalCloseIcon).Color(a.colors.Subtle).
					StateFrom(closeButton).Hover(ui.Look{}.Color(a.colors.Text))
			})
		}
	})

	if draggable || (multi && !run.running) {
		ui.ContextMenu(row, func(menu *ui.MenuItems) {
			if draggable && menu.Item(a.text.Run.DetachTab).Clicked() {
				ui.After(func() {
					if a.project == p {
						p.detachRunSession(run.id, -1)
					}
				})
			}
			if !run.running && menu.Item(a.text.Run.CloseSession).Clicked() {
				ui.After(func() {
					if a.project == p {
						p.closeRunSession(run.id)
					}
				})
			}
		})
	}

	switch {
	case hasChildren && toggleButton.Changed():
		ui.After(func() {
			if a.project == p {
				p.toggleRunNodeExpanded(run)
			}
		})
	case multi && !run.running && closeButton.Clicked():
		ui.After(func() {
			if a.project == p {
				p.closeRunSession(run.id)
			}
		})
	case row.Clicked():
		if multi && !selected {
			ui.After(func() {
				if a.project == p {
					p.selectRun(run.id)
				}
			})
		} else if hasChildren && !multi {
			ui.After(func() {
				if a.project == p {
					p.toggleRunNodeExpanded(run)
				}
			})
		}
	}

	if !expanded {
		return
	}
	childIndent := float32(4 + runTreeChevron + 4 + runTreeIcon + 4)
	if hasPorts {
		ui.Part("ports")
		a.runPortsRow(run, childIndent)
	}
	if detail != "" {
		ui.Part("detail")
		ui.Row().FillWidth().Height(buildRowHeight).Shrink(0).Items(ui.Center).
			PadSides(0, 8, 0, childIndent).
			Children(func() {
				ui.Text(detail).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1)
			})
	}
}

// runDetail is the line under an execution in the tree: how it ended, else, while the host's
// execution runs, the Build window's status of it, and while a model loads, the last line the
// load printed; empty for a plugin's run still going.
func runDetail(p *project, run *runEntry) string {
	if run.summary != "" {
		return run.summary
	}
	if run.sync != nil && run.running {
		return run.sync.latest
	}
	if run.operation != nil && p.build.owns(run.operation) {
		return run.operation.status
	}
	return ""
}

// runTabPortBadge declares the badge of a Run tab whose process listens: its first port, and how
// many more it has.
func (a *App) runTabPortBadge(run *runEntry, selected bool) {
	badge := run.ports[0].Label
	if len(run.ports) > 1 {
		badge += " " + a.text.Run.Ports.More(len(run.ports)-1)
	}
	a.runTabBadge(badge, selected)
}

// runTabBadge declares a small label after a Run tab's name, such as the host a remote
// workspace's program runs on or the ports it listens on.
func (a *App) runTabBadge(badge string, selected bool) {
	fill := a.colors.Hover
	if selected {
		fill = a.colors.Active
	}
	ui.Row().Shrink(0).Height(18).Items(ui.Center).PadX(5).Radius(4).
		Background(fill).Stroke(1, a.colors.TabIdleBorder).
		Children(func() {
			ui.Text(badge).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Accent).Shrink(0)
		})
}

func (a *App) runPortsRow(run *runEntry, leftIndent float32) {
	const pillHeight = buildRowHeight - 4
	ui.Column().FillWidth().Shrink(0).PadSides(2, 8, 2, leftIndent).Children(func() {
		ui.Flow().FillWidth().Gap(6).Children(func() {
			ui.Part("label")
			ui.Row().Height(pillHeight).Shrink(0).Items(ui.Center).Children(func() {
				ui.Text(a.text.Run.Ports.Label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
			})
			for index, port := range run.ports {
				port := port
				ui.Key("port" + strconv.Itoa(index))
				pill := ui.Row().Height(pillHeight).Shrink(0).Items(ui.Center).Gap(4).PadX(6).
					Radius(a.theme.Metrics.RadiusItem()).
					Background(a.colors.Hover).Stroke(1, a.colors.TabIdleBorder).
					Hover(ui.Look{}.Background(a.colors.Active)).
					Pressed(ui.Look{}.Background(a.colors.Active)).
					HitWith(ui.ID(), port.URL, gfx.HitOptions{Role: gfx.RoleLink, Cursor: gfx.PointerCursorHand}).
					Tooltip(port.URL)
				pill.Children(func() {
					ui.Icon(icons.ExternalLink).Size(12, 12).Color(a.colors.Accent).Shrink(0)
					ui.Text(port.Label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Accent).Shrink(0)
				})
				if pill.Clicked() {
					ui.After(func() { a.openRunPort(port, surfaceButton) })
				}
				ui.ContextMenu(pill, func(menu *ui.MenuItems) {
					if menu.Item(a.text.Run.Ports.Open).Clicked() {
						ui.After(func() { a.openRunPort(port, surfaceContextMenu) })
					}
					if menu.Item(a.text.Run.Ports.Copy).Clicked() {
						ui.After(func() { a.copyRunPortURL(port) })
					}
				})
			}
			if run.portsTruncated {
				ui.Part("truncated")
				ui.Row().Height(pillHeight).Shrink(0).Items(ui.Center).Children(func() {
					ui.Text("...").FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
				})
			}
		})
	})
}

// runStatusMark declares the icon of where an execution stands, size pixels square, as IDEA marks
// one: a spinner while it is being prepared or a model loads, a green run mark once its process
// runs, a green check once it succeeded, a red cross once it failed, and a grey slash once the
// user stopped it. A service runs until it is stopped, so a spinner for as long as it runs would
// never say it started.
func (a *App) runStatusMark(run *runEntry, size float32) {
	a.runOutcomeMark(run.running, run.processRunning, run.outcome, size)
}

func (a *App) runTabStatusMark(tab runTab, size float32) {
	running, processRunning, outcome := tab.aggregateStatus()
	a.runOutcomeMark(running, processRunning, outcome, size)
}

func (a *App) runOutcomeMark(running, processRunning bool, outcome runOutcome, size float32) {
	if running && processRunning {
		ui.Icon(icons.Play).Size(size, size).Shrink(0).Color(a.colors.Success)
		return
	}
	if running {
		ui.Spinner().Size(size, size).Shrink(0)
		return
	}
	icon, tint := icons.CircleCheck, a.colors.Success
	switch outcome {
	case runFailed:
		icon, tint = icons.CircleX, a.theme.Danger
	case runStopped:
		icon, tint = icons.CircleSlash, a.colors.Subtle
	}
	ui.Icon(icon).Size(size, size).Shrink(0).Color(tint)
}

// runStatusText names where an execution stands, the words its status icon stands for.
func (a *App) runStatusText(run *runEntry) string {
	t := a.text.Run
	switch {
	case run.running:
		return t.Running
	case run.outcome == runFailed:
		return t.Failed
	case run.outcome == runStopped:
		return t.Stopped
	default:
		return t.Succeeded
	}
}

// runConsole declares the selected execution's console: the CPU and memory of a plugin's run
// above its output, which shows the colors and links it printed and keeps to its end while
// lines arrive, then the console's own actions on its right: scroll to the end and clear. A
// clear drops the lines the console holds, as trimming does, so a reader of the IDE API that
// asks past them is told of the gap.
func (a *App) runConsole(p *project, run *runEntry) {
	a.runConsoleView(p, run, &run.runConsoleState, "runconsole/", &p.build.focusConsole)
}

func (a *App) runConsoleView(p *project, run *runEntry, view *runConsoleState, key string, focus *bool) {
	if view.find.refocus {
		if !view.find.returnFocus.IsZero() {
			ui.Canvas().RequestFocus(view.find.returnFocus)
		}
		view.find.refocus = false
	}
	clearConsole := func() {
		run.output.clear()
		run.find.invalidate()
		if services := &p.panels.services; services.logID == run.id {
			services.log.find.invalidate()
		}
	}
	ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Clip().Children(func() {
		a.runPerformanceChart(p, run)
		if view.find.open {
			ui.Part("find")
			a.outputFindBar(p, &view.find, &run.output, &view.console)
		}
		if run.output.empty() {
			ui.Part("empty-output")
			emptyID := ui.ID()
			empty := ui.Row().FillWidth().Grow(1).Items(ui.Center).PadX(shellContentPad).
				HitWith(emptyID, a.text.Build.Output, gfx.HitOptions{Role: gfx.RoleGroup})
			view.emptyFocusID = emptyID
			if focus != nil && *focus {
				empty.RequestFocus()
				*focus = false
			}
			empty.Children(func() {
				ui.Text(a.text.Build.EmptyOutput).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
			})
			return
		}
		menu := &outputMenu{
			key:        key + run.id,
			all:        run.output.all,
			clear:      clearConsole,
			wrap:       a.runWrap,
			toggleWrap: a.toggleRunWrapFromMenu,
			extra: func(menu *ui.MenuItems) {
				if menu.Item(a.text.Run.Rerun).Disabled(run.running || !p.runRerunnable(run)).Clicked() {
					ui.After(func() {
						if a.project == p && !run.running && p.runRerunnable(run) {
							a.rerunRun(p, run)
						}
					})
				}
				if menu.Item(a.runStopLabel(run)).Icon(a.actionIcon(actionicons.Stop)).Disabled(!run.running).Clicked() {
					ui.After(func() {
						if a.project == p && run.running {
							a.stopRun(p, run)
						}
					})
				}
				menu.Separator()
				if menu.Item(a.text.Run.Snapshot.Menu).Clicked() {
					ui.After(func() {
						if a.project == p {
							a.snapshotRunOutput(p, run)
						}
					})
				}
			},
		}
		consoleBox := a.outputListWithScroll(p, &view.console, outputScopeRun, a.text.Build.Output, &run.output, 0, a.runWrap, &view.scrollToEnd, &view.find, menu).Grow(1)
		transferFocus := !view.emptyFocusID.IsZero() && ui.Canvas() != nil && ui.Canvas().Focused() == view.emptyFocusID
		view.emptyFocusID = gfx.ID{}
		if (focus != nil && *focus) || transferFocus {
			consoleBox.RequestFocus()
			if focus != nil {
				*focus = false
			}
		}
	})
	ui.Divider()
	a.runConsoleActions(p, run.output.empty(), &view.find, &view.console, func() {
		if run.output.empty() {
			return
		}
		view.console.ScrollToEnd()
		view.scrollToEnd = true
	}, func() {
		if run.output.empty() {
			return
		}
		clearConsole()
	})
}

// runConsoleActions declares the column of a Run window console's actions on its right, which
// an execution's console, a plugin's output channel and the Debug window's console share: find,
// soft-wrap, scroll to the end and clear, off while the console is empty.
func (a *App) runConsoleActions(p *project, empty bool, find *outputFind, view *textview.View, scrollToEnd, clear func()) {
	lang := a.language()
	ui.Column().FillHeight().Shrink(0).Gap(2).Pad(4).Children(func() {
		ui.Part("find")
		if a.runToolToggle(i18n.Shared(lang, "desktop.editorFind.find"), icons.Search, find.open) {
			if find.open {
				ui.After(func() {
					if a.project == p {
						a.closeOutputFind(find, surfaceButton)
					}
				})
			} else {
				focused := ui.Canvas().Focused()
				ui.After(func() {
					if a.project == p {
						a.openOutputFind(find, view, focused, surfaceButton)
					}
				})
			}
		}
		ui.Part("wrap")
		if a.runToolToggle(i18n.Shared(lang, "git.console.wrap"), icons.WrapText, a.runWrap) {
			ui.After(func() {
				if a.project == p {
					a.toggleRunWrap()
				}
			})
		}
		ui.Part("end")
		if a.runToolButton(i18n.Shared(lang, "git.console.scrollToEnd"), icons.ArrowDownToLine, a.colors.Text, empty) {
			ui.After(func() {
				if a.project == p {
					scrollToEnd()
				}
			})
		}
		ui.Part("clear")
		if a.runToolButton(i18n.Shared(lang, "git.console.clear"), icons.Trash2, a.colors.Text, empty) {
			ui.After(func() {
				if a.project == p {
					clear()
				}
			})
		}
	})
}

// toggleRunWrap switches the Run window's consoles between breaking long lines and ending them in
// an ellipsis.
func (a *App) toggleRunWrap() {
	a.performed("run.console.wrap", surfaceButton)
	a.runWrap = !a.runWrap
}

// toggleRunWrapFromMenu is toggleRunWrap from a console's context menu.
func (a *App) toggleRunWrapFromMenu() {
	a.performed("run.console.wrap", surfaceContextMenu)
	a.runWrap = !a.runWrap
}

// showBuildConsole brings the Run window forward, for an action of the Build window that prints
// there, on the host's execution that runs; a run a plugin starts selects its own tab when it
// starts.
func (a *App) showBuildConsole(p *project) {
	if operation := p.build.latest(); operation != nil && operation.session != nil {
		p.build.view, p.workflow.shown = operation.session.id, false
	}
	a.openToolWindow(itemRun)
}
