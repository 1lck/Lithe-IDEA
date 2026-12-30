package workbench

import (
	"sort"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	debugRowHeight = 24
	// debugDisabledOpacity is the opacity of a disabled breakpoint's row, the fade the earlier
	// client gave it.
	debugDisabledOpacity = 0.55
	// debugAdapterPickerWidth fits an adapter's display name such as "Go (Delve)" without
	// taking the toolbar's free space.
	debugAdapterPickerWidth = 160
	// debugGutterDot is the side of an instruction breakpoint's dot, the editor gutter's
	// breakpoint size; debugGutterRing is the outline of a muted one and debugGutterHintAlpha
	// how strongly the dot a click would set shows under the pointer.
	debugGutterDot       = 12
	debugGutterRing      = 1.5
	debugGutterHintAlpha = 0.35
)

// debugView declares the Debug tool window the way IntelliJ IDEA lays it out: one row of icon
// actions for the session that ends with the adapter picker, then the
// tabs of the shown session (see debugSections): its threads and variables, its console, and
// the disassembly and memory where the adapter serves them.
func (a *App) debugView(p *project) {
	t, d := a.text.Debug, &p.debug
	if !d.loaded && !d.loading {
		a.loadDebugAdapters(p)
	}
	ui.Column().Fill().Background(a.colors.Editor).Children(func() {
		a.debugToolbar(p)
		ui.Divider()
		waiting := p.waitingForDebug()
		if d.activeSession() == nil && len(d.adapters) > 0 && debugAttachOnly(d.adapters[d.selectedAdapter]) {
			a.debugAttachForm(p)
		}
		a.debugRemotePrompt(p)
		// The breakpoint editor is declared after the breakpoints dialog it opens from, so it
		// stacks above that dialog.
		a.debugBreakpointsDialog(p)
		a.debugBreakpointEditor(p)
		if d.failure != "" {
			ui.Column().FillWidth().Shrink(0).PadX(shellContentPad).PadY(6).Children(func() {
				ui.Paragraph(d.failure, 3).Color(a.theme.Danger)
			})
		}
		if waiting {
			if d.focus {
				d.focus = false
			}
			a.debugPreparationView(p)
			return
		}
		if len(d.adapters) == 0 && !d.loading {
			if d.focus {
				d.focus = false
			}
			a.panelMessage(t.NoAdapters, a.colors.Subtle)
			return
		}
		a.debugSections(p)
	})
}

// debugToolbar declares the Debug window's actions as IntelliJ IDEA groups them: rerun and
// stop the session; resume, pause and the steps of the paused thread; the breakpoints dialog
// and the switch that mutes every breakpoint; then the More menu. Start stands in for Stop
// while no session runs. Each icon names its action when the pointer rests on it, followed by
// its active shortcut when bound. The status of the shown session and the compact adapter
// picker close the row.
func (a *App) debugToolbar(p *project) {
	t, d := a.text.Debug, &p.debug
	lang := a.language()
	session := d.activeSession()
	pending := p.pendingDebugOperation()
	ui.Row().FillWidth().Height(panelHeaderHeight).Shrink(0).Items(ui.Center).Gap(2).PadX(6).Children(func() {
		ui.Part("rerun")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "native.rerun"), icons.RotateCcw, false, d.rerun == nil || p.waitingForDebug() || d.remote != nil); clicked {
			ui.After(func() { a.rerunDebug(p) })
		}
		if session == nil && pending == nil {
			disabled := len(d.adapters) == 0 || p.waitingForDebug() || d.remote != nil
			ui.Part("start")
			btn, clicked := a.toolIconButtonWithShortcut(t.Start, "debug.start", icons.Bug, false, disabled)
			if d.focus && d.section != debugSectionConsole && !disabled {
				btn.RequestFocus()
				d.focus = false
			}
			if clicked {
				ui.After(func() {
					a.performed("debug.start", surfaceButton)
					a.startDebug(p)
				})
			}
		} else {
			disabled := pending != nil && pending.cancelled
			ui.Part("stop")
			btn, clicked := a.toolIconButtonWithShortcut(t.Stop, shortcuts.Stop, icons.Square, false, disabled)
			if d.focus && d.section != debugSectionConsole && !disabled {
				btn.RequestFocus()
				d.focus = false
			}
			if clicked {
				ui.After(func() {
					if a.project == p && p.debug.activeSession() == session && p.pendingDebugOperation() == pending {
						a.stopDebugByUser(p)
					}
				})
			}
		}
		a.debugToolbarDivider()
		paused := session != nil && d.state == "paused"
		ui.Part("continue")
		if _, clicked := a.toolIconButtonWithShortcut(t.Continue, shortcuts.Continue, icons.Play, false, !paused); clicked {
			ui.After(func() { a.continueDebug(p) })
		}
		ui.Part("pause")
		if _, clicked := a.toolIconButtonWithShortcut(t.Pause, shortcuts.Pause, icons.Pause, false, session == nil || d.state != "running"); clicked {
			ui.After(func() { a.pauseDebug(p) })
		}
		// Steps need a stopped debuggee and a stopped thread to step; the adapter decides
		// which commands it serves and Core rejects the rest with a visible failure.
		stepDisabled := !paused || (d.pausedThread != nil && d.resumedThreads[*d.pausedThread])
		granularity := debugStepGranularity(d)
		ui.Part("step-over")
		if _, clicked := a.toolIconButtonWithShortcut(t.StepOver, shortcuts.StepOver, icons.RedoDot, false, stepDisabled); clicked {
			ui.After(func() { a.executeDebugWithGranularity(p, "next", granularity) })
		}
		ui.Part("step-into")
		if _, clicked := a.toolIconButtonWithShortcut(t.StepInto, shortcuts.StepInto, icons.ArrowDownToDot, false, stepDisabled); clicked {
			ui.After(func() { a.executeDebugWithGranularity(p, "stepIn", granularity) })
		}
		ui.Part("step-out")
		if _, clicked := a.toolIconButtonWithShortcut(t.StepOut, shortcuts.StepOut, icons.ArrowUpFromDot, false, stepDisabled); clicked {
			ui.After(func() { a.executeDebugWithGranularity(p, "stepOut", granularity) })
		}
		a.debugToolbarDivider()
		ui.Part("view-breakpoints")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "native.viewBreakpoints"), icons.CircleDot, p.panels.breakpointsOpen, false); clicked {
			ui.After(func() {
				a.performed("debug.viewBreakpoints", surfaceButton)
				p.panels.breakpointsOpen = true
			})
		}
		mute := i18n.Shared(lang, "native.muteBreakpoints")
		if d.muted {
			mute = i18n.Shared(lang, "desktop.debug.unmuteBreakpoints")
		}
		ui.Part("mute")
		if _, clicked := a.toolIconButton(mute, icons.CircleSlash, d.muted, false); clicked {
			ui.After(func() { a.toggleMuteBreakpoints(p) })
		}
		ui.Part("more")
		more, clicked := a.toolIconButton(i18n.Shared(lang, "native.moreActions"), icons.EllipsisVertical, p.panels.debugMoreOpen, false)
		if clicked {
			ui.After(func() { p.panels.debugMoreOpen = !p.panels.debugMoreOpen })
		}
		if p.panels.debugMoreOpen {
			a.debugMoreMenu(more, p)
		}
		ui.Spacer()
		if d.status != "" && !p.waitingForDebug() {
			status := d.status
			// The picker names the session's adapter while it shows that adapter; a child
			// session, or a session whose adapter the user switched away from, is named here.
			if session != nil && !d.pickerShows(session) {
				status = a.debugSessionLabel(session) + " · " + status
			}
			ui.Text(status).Shrink(1).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
		}
		a.debugAdapterPicker(p)
	})
}

// pickerShows reports whether the toolbar's adapter picker shows the adapter session runs: a
// session the user started from it, not one another session started.
func (d *debugState) pickerShows(session *debugSession) bool {
	if session.parent != nil || len(d.adapters) == 0 {
		return false
	}
	picked := d.adapters[d.selectedAdapter]
	return picked.PluginID == session.adapter.PluginID && picked.Declaration.ID == session.adapter.Declaration.ID
}

// debugStepGranularity is the unit the toolbar's steps take: one instruction while the
// Disassembly tab is shown and the adapter accepts a granularity, as IntelliJ IDEA steps in its
// disassembly view, and the adapter's own unit otherwise. Core forwards the granularity only
// when the adapter advertised it.
func debugStepGranularity(d *debugState) string {
	if d.section == debugSectionDisassembly && d.capabilities != nil && d.capabilities.SupportsSteppingGranularity {
		return "instruction"
	}
	return ""
}

// debugToolbarDivider is the thin rule between two groups of the toolbar's actions.
func (a *App) debugToolbarDivider() {
	ui.Row().Height(16).Shrink(0).PadX(4).Children(func() {
		ui.Column().Width(1).FillHeight().Background(a.colors.Line)
	})
}

// debugMoreMenu declares the Debug toolbar's More menu: how the variables are shown, whether
// the stack folds the frames the stepping filters match, and, while the Disassembly tab is
// shown, the way back to the current instruction.
func (a *App) debugMoreMenu(anchor ui.Box, p *project) {
	t, d := a.text.Debug, &p.debug
	open := true
	ui.Menu(anchor, &open, func(menu *ui.MenuItems) {
		if menu.Item(t.ViewTree).Chosen(!d.vars.json).Clicked() {
			ui.After(func() { d.vars.json = false })
		}
		if menu.Item(t.ViewJSON).Chosen(d.vars.json).Clicked() {
			ui.After(func() { d.vars.json = true })
		}
		menu.Separator()
		if menu.Item(i18n.Shared(a.language(), "native.collapseFilteredFrames")).Checked(d.hideFiltered).Clicked() {
			ui.After(func() {
				a.performed("debug.collapseFilteredFrames", surfaceMenu)
				d.hideFiltered, d.framesExpanded = !d.hideFiltered, false
			})
		}
		if d.section == debugSectionDisassembly {
			menu.Separator()
			if menu.Item(t.Reload).Disabled(!canDisassemble(d) || d.disassembly.loading).Clicked() {
				ui.After(func() {
					a.performed("debug.disassembly.currentInstruction", surfaceMenu)
					a.loadDisassembly(p)
				})
			}
		}
	})
	if !open {
		p.panels.debugMoreOpen = false
	}
}

// debugAdapterPicker declares the compact adapter picker at the end of the toolbar. It stays
// switchable while a session runs, as IntelliJ IDEA's run configuration does: a running
// session keeps its adapter, and the choice is the one Start and the next session use.
func (a *App) debugAdapterPicker(p *project) {
	d := &p.debug
	if len(d.adapters) == 0 {
		return
	}
	indexes := make([]int, len(d.adapters))
	for index := range indexes {
		indexes[index] = index
	}
	busy := d.preparing || d.remote != nil
	selected := d.selectedAdapter
	ui.Part("adapter")
	if ui.Select(&selected, indexes, func(index int) string {
		return d.adapters[index].Declaration.DisplayName
	}).Label(i18n.Shared(a.language(), "desktop.debug.adapter")).Width(debugAdapterPickerWidth).Height(24).Shrink(1).Disabled(busy).Changed() && !busy {
		d.selectedAdapter = selected
		if canvas := ui.Canvas(); canvas != nil {
			canvas.RequestFrame()
		}
	}
}

// debugAttachOnly is true for an adapter that has no launch: the target is a
// running debuggee whose host and port the user names.
func debugAttachOnly(adapter debugAdapter) bool {
	return !adapter.Declaration.Serves("launch") && adapter.Declaration.AcceptsConnection
}

// debugAttachForm declares the host and port of the debuggee to attach to. An
// empty host means this machine.
func (a *App) debugAttachForm(p *project) {
	t, d := a.text.Debug, &p.debug
	busy := d.preparing || d.remote != nil
	ui.Row().FillWidth().Height(panelHeaderHeight).Shrink(0).Items(ui.Center).Gap(6).PadX(8).Children(func() {
		ui.TextField(&a.debugAttach.host, t.AttachHost, t.AttachHost).Grow(2).Disabled(busy)
		ui.TextField(&a.debugAttach.port, t.AttachPort, t.AttachPort).Grow(1).Disabled(busy)
	})
}

// debugRemotePrompt asks before attaching to an endpoint Core could not prove
// local. The answer is for this start only; closing the dialog is a refusal.
func (a *App) debugRemotePrompt(p *project) {
	t, d := a.text.Debug, &p.debug
	open := &p.panels.remoteOpen
	*open = d.remote != nil
	if !*open {
		return
	}
	endpoint := d.remote.endpoint
	closed := ui.Modal(open, t.RemoteTitle, ui.ModalSpec{}, func() {
		ui.Paragraph(t.RemotePrompt(endpoint), 4).Color(a.colors.Warning)
	}, func() {
		if ui.Button(t.RemoteCancel).Outline().Clicked() {
			*open = false
		}
		if ui.Button(t.RemoteAttach).Primary().Clicked() {
			ui.After(func() {
				a.performed("debug.remote.attach", surfaceButton)
				a.confirmRemoteDebug(p)
			})
		}
	})
	if closed || !*open {
		d.remote = nil
	}
}

// debugBreakpointRow is one stored breakpoint line.
type debugBreakpointRow struct {
	path       string
	breakpoint debugBreakpoint
}

// debugBreakpointList lists the stored breakpoints by file and line.
func debugBreakpointList(d *debugState) []debugBreakpointRow {
	paths := make([]string, 0, len(d.breakpoints))
	for path := range d.breakpoints {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var rows []debugBreakpointRow
	for _, path := range paths {
		for _, breakpoint := range d.breakpoints[path] {
			rows = append(rows, debugBreakpointRow{path: path, breakpoint: breakpoint})
		}
	}
	return rows
}

// debugBreakpointsHeight is the height of the breakpoints dialog's list of lines.
const debugBreakpointsHeight = 220

// debugBreakpointsDialog declares the dialog the toolbar's View Breakpoints opens, IntelliJ
// IDEA's Breakpoints dialog: the action that toggles a breakpoint on the caret's line, the
// method breakpoints, the line breakpoints and the exception filters the adapter offers.
func (a *App) debugBreakpointsDialog(p *project) {
	open := &p.panels.breakpointsOpen
	if !*open {
		return
	}
	t := a.text.Debug
	ui.Part("breakpoints-dialog")
	closed := ui.Modal(open, t.Breakpoints, ui.ModalSpec{Width: 560}, func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			a.debugBreakpoints(p)
			a.debugExceptionsView(p)
		})
	}, func() {
		if ui.Button(i18n.Shared(a.language(), "ui.done")).Primary().Clicked() {
			*open = false
		}
	})
	if closed {
		*open = false
	}
}

// debugBreakpoints declares the toggle action and the stored breakpoints: the method names,
// then the lines. A line row removes that breakpoint when clicked.
func (a *App) debugBreakpoints(p *project) {
	t, d := a.text.Debug, &p.debug
	ui.Row().FillWidth().Height(panelHeaderHeight).Shrink(0).Items(ui.Center).Gap(6).Children(func() {
		ui.Text(i18n.Shared(a.language(), "native.lineBreakpoints")).Color(a.colors.Text).Weight(gfx.WeightMedium).Shrink(0)
		ui.Spacer()
		if ui.Button(t.ToggleBreakpoint).Outline().Clicked() {
			ui.After(func() {
				a.performed("debug.toggleBreakpoint", surfaceButton)
				a.toggleBreakpoint(p)
			})
		}
	})
	rows := debugBreakpointList(d)
	ui.Column().FillWidth().Height(debugBreakpointsHeight).Shrink(0).Border(1, a.colors.Line).Clip().Children(func() {
		if len(rows) == 0 {
			a.panelMessage(t.NoBreakpoints, a.colors.Subtle)
			return
		}
		list := &p.panels.breakpoints
		list.Label = func(i int) string {
			return debugFileName(rows[i].path) + ":" + strconv.FormatInt(rows[i].breakpoint.line, 10)
		}
		ui.List(list, len(rows), func(row ui.ListRow) {
			spec := rows[row.Index]
			row.Element.Height(debugRowHeight).PadX(10).Items(ui.Center).Gap(6).Tooltip(t.RemoveBreakpoint).
				Hover(ui.Look{}.Background(a.colors.Hover))
			// A disabled breakpoint is shown faded, as the earlier client's list showed it, and
			// so is every breakpoint while they are muted.
			if spec.breakpoint.disabled || d.muted {
				row.Element.Opacity(debugDisabledOpacity)
			}
			ui.Icon(icons.CircleX).Size(12, 12).Shrink(0).Color(a.theme.Danger)
			ui.Text(debugFileName(spec.path)).Shrink(1).FontSize(12.5).Color(a.colors.Text).Ellipsis()
			ui.Text(":" + strconv.FormatInt(spec.breakpoint.line, 10)).Shrink(0).FontSize(11.5).Color(a.colors.Subtle)
			if marker := breakpointMarker(spec.breakpoint, t.Breakpoint.Conditional, t.Breakpoint.LogPoint); marker != "" {
				ui.Text(marker).Shrink(0).FontSize(11.5).Color(a.colors.Accent).Ellipsis()
			}
			a.debugBreakpointMenu(row.Element, p, spec.path, spec.breakpoint.line, spec.breakpoint.disabled)
			if row.Element.Clicked() {
				ui.After(func() { a.removeBreakpoint(p, spec.path, spec.breakpoint.line) })
			}
		}).Scrollbars().Label(t.Breakpoints).Fill()
	})
	ui.Text(t.Breakpoint.FunctionName).Color(a.colors.Text).Weight(gfx.WeightMedium)
	a.debugFunctionBreakpoints(p)
}

// removeBreakpoint drops one stored line and tells the active adapter.
func (a *App) removeBreakpoint(p *project, path string, line int64) {
	lines := p.debug.breakpoints[path]
	index, found := breakpointIndex(lines, line)
	if !found {
		return
	}
	lines = append(lines[:index], lines[index+1:]...)
	if len(lines) == 0 {
		delete(p.debug.breakpoints, path)
	} else {
		p.debug.breakpoints[path] = lines
	}
	if p.debug.activeSession() != nil {
		a.sendDebugBreakpoints(p, path)
	}
}

// debugFrames declares the left pane of Threads & Variables: the thread picker and the paused
// thread's call stack, each frame written "name (file:line)" as IntelliJ IDEA writes it and
// faded when the stepping filters match it. A click selects the frame and opens its source.
func (a *App) debugFrames(p *project) {
	t, d := a.text.Debug, &p.debug
	a.debugThreadPicker(p)
	if len(d.frames) == 0 {
		message := i18n.Shared(a.language(), "debugger.stackEmpty")
		if d.activeSession() != nil {
			message = t.NoFrames
		}
		a.panelMessage(message, a.colors.Subtle)
		return
	}
	list := &p.panels.frames
	rows := debugFrameRows(d.frameRows[:0], d.frames, d.hideFiltered && !d.framesExpanded, d.vars.frame)
	d.frameRows = rows
	language := a.language()
	hiddenLabel := func(n int) string {
		return i18n.SharedFormat(language, "desktop.debug.filteredFrames", map[string]string{"count": strconv.Itoa(n)})
	}
	list.Label = func(i int) string {
		if r := rows[i]; r.hidden > 0 {
			return hiddenLabel(r.hidden)
		}
		return d.frames[rows[i].frame].Name
	}
	ui.List(list, len(rows), func(row ui.ListRow) {
		r := rows[row.Index]
		element := row.Element.Height(debugRowHeight).PadX(10).Items(ui.Center).Gap(4).Hover(ui.Look{}.Background(a.colors.Hover))
		if r.hidden > 0 {
			// A run of frames the stepping filters match: a click shows them all again.
			ui.Text(hiddenLabel(r.hidden)).Grow(1).Shrink(1).FontSize(12).Color(a.colors.Subtle).Ellipsis()
			if element.Clicked() {
				ui.After(func() { p.debug.framesExpanded = true })
			}
			return
		}
		frame := d.frames[r.frame]
		index := r.frame
		if index == d.vars.frame {
			element.Background(a.colors.Active)
		}
		color, place := a.colors.Text, a.colors.Subtle
		if frame.IsFiltered {
			color = a.colors.Subtle
		}
		ui.Text(frame.Name).Shrink(1).FontSize(12.5).Color(color).Ellipsis()
		if frame.SourcePath != "" {
			position := "(" + debugFileName(frame.SourcePath) + ":" + strconv.FormatInt(frame.Line, 10) + ")"
			ui.Text(position).Shrink(0).FontSize(12.5).Color(place)
		}
		ui.Spacer()
		a.debugFrameMenu(element, p, index)
		if element.Clicked() && index != d.vars.frame {
			// The selected frame decides which scopes and variables are shown.
			ui.After(func() { a.selectDebugFrame(p, index) })
		}
		if !debugFrameHasSource(frame) {
			return
		}
		element.Tooltip(t.OpenFrame)
		if element.Clicked() {
			ui.After(func() {
				// An explicit click can still open a file whose source line is unknown.
				clicked := frame
				if clicked.Line < 1 {
					clicked.Line, clicked.Column = 1, 1
				}
				if path, line, col, ok := debugFrameLocation(p, clicked); ok {
					a.openFileAtPosition(p, path, line, col)
				}
			})
		}
	}).Scrollbars().Label(t.Frames).Fill()
}

// debugConsole declares the Console tab: the output the shown session printed, in its colors
// and with its links, which keeps to its end while lines arrive, beside the actions a run's
// console has on its right: find, soft-wrap, scroll to the end and clear.
func (a *App) debugConsole(p *project) {
	label := i18n.Shared(a.language(), "debugger.console")
	c := p.debug.console
	if c == nil {
		ui.Part("console-empty")
		empty := ui.Row().Fill().Center().HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleGroup})
		if p.debug.focus {
			empty.RequestFocus()
			p.debug.focus = false
		}
		empty.Children(func() {
			a.panelMessage(i18n.Shared(a.language(), "desktop.debug.consoleEmpty"), a.colors.Subtle)
		})
		return
	}
	if c.find.refocus {
		if !c.find.returnFocus.IsZero() {
			ui.Canvas().RequestFocus(c.find.returnFocus)
		}
		c.find.refocus = false
	}
	console := ui.Row().Fill().Clip().Children(func() {
		ui.Key(c.key)
		ui.Part("console-region")
		region := ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Clip().
			HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleGroup, SkipTab: true})
		if p.debug.focus {
			region.RequestFocus()
			p.debug.focus = false
		}
		region.Children(func() {
			if c.find.open {
				ui.Part("find")
				a.outputFindBar(p, &c.find, &c.output, &c.view)
			}
			if c.output.empty() {
				ui.Part("console-empty")
				empty := ui.Row().Fill().Center().HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleGroup})
				empty.Children(func() {
					a.panelMessage(i18n.Shared(a.language(), "desktop.debug.consoleEmpty"), a.colors.Subtle)
				})
				return
			}
			menu := &outputMenu{
				key:        c.key + "/lines",
				all:        c.output.all,
				clear:      c.clear,
				wrap:       a.runWrap,
				toggleWrap: a.toggleRunWrapFromMenu,
			}
			ui.Part("lines")
			a.outputListWithScroll(p, &c.view, outputScopeRun, label, &c.output, 0, a.runWrap, &c.scrollToEnd, &c.find, menu).Grow(1)
		})
		ui.Divider()
		a.runConsoleActions(p, c.output.empty(), &c.find, &c.view, func() {
			if c.output.empty() {
				return
			}
			c.view.ScrollToEnd()
			c.scrollToEnd = true
		}, func() {
			if c.output.empty() {
				return
			}
			c.clear()
		})
	})
	if a.elementShortcut(console, "editor.find") {
		focused := ui.Canvas().Focused()
		ui.After(func() {
			if a.project == p {
				a.openOutputFind(&c.find, &c.view, focused, surfaceShortcut)
			}
		})
	}
}
