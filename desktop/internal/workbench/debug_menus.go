package workbench

import (
	"path/filepath"
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// The context menus of the Debug tool window, with the items the earlier client's debugger
// had: a stack frame copies its method name, its instruction address and its source location,
// shows its disassembly, and copies, resumes or pauses its thread; an instruction of
// the disassembly takes or loses a breakpoint, has the memory at its address read and copies
// its address or its text; a variable is given
// a new value, watched or copied; a watch is evaluated again, copied or removed; a line
// breakpoint is edited, enabled or disabled, shown in its file or removed, alone or with the
// others. Each item acts
// through the action the panel's own controls run.

// copyDebugText puts one value the debugger shows on the clipboard.
func (a *App) copyDebugText(action, text string) {
	a.performed(action, surfaceContextMenu)
	_ = app.SetClipboardText(text)
}

// debugThreadItems are the selected thread's items at the end of a stack frame's menu: the
// picker above the stack fills its row, so the thread is reached through its frames. They copy
// the thread's name and, when the adapter supports it, resume or pause that thread alone.
func (a *App) debugThreadItems(menu *ui.MenuItems, p *project) {
	thread := threadIndexOf(p.debug.threads, p.debug.selectedThread)
	if thread >= len(p.debug.threads) {
		return
	}
	lang := a.language()
	name, id := p.debug.threads[thread].Name, p.debug.threads[thread].ID
	menu.Separator()
	if menu.Item(i18n.Shared(lang, "native.copyThreadName")).Disabled(name == "").Clicked() {
		ui.After(func() { a.copyDebugText("debug.thread.copyName", name) })
	}
	if command, enabled := canExecuteDebugThread(&p.debug, id); command != "" {
		label := i18n.Shared(lang, "native.resumeThread")
		if command == "pause" {
			label = i18n.Shared(lang, "native.pauseThread")
		}
		if menu.Item(label).Disabled(!enabled).Clicked() {
			ui.After(func() {
				a.performed("debug.thread."+command, surfaceContextMenu)
				a.executeDebugThread(p, id)
			})
		}
	}
}

// debugFrameMenu is the menu of the stack frame at index, followed by its thread's items.
func (a *App) debugFrameMenu(row ui.Box, p *project, index int) {
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		d := &p.debug
		if index >= len(d.frames) {
			return
		}
		lang := a.language()
		frame := d.frames[index]
		menu.WidthRange(180, 260)
		if menu.Item(i18n.Shared(lang, "native.copyMethodName")).Clicked() {
			ui.After(func() { a.copyDebugText("debug.frame.copyName", frame.Name) })
		}
		if address := frame.InstructionPointerReference; address != "" {
			if menu.Item(i18n.Shared(lang, "debugger.disassembly.copyAddress")).Clicked() {
				ui.After(func() { a.copyDebugText("debug.frame.copyAddress", address) })
			}
			if d.capabilities != nil && d.capabilities.SupportsDisassembleRequest &&
				menu.Item(i18n.Shared(lang, "debugger.disassembly.showDisassembly")).Disabled(d.state != "paused").Clicked() {
				ui.After(func() { a.showFrameDisassembly(p, index) })
			}
		}
		if frame.SourcePath != "" {
			line, column := strconv.FormatInt(frame.Line, 10), strconv.FormatInt(frame.Column, 10)
			menu.Separator()
			if menu.Item(i18n.Shared(lang, "native.copySourceLocation")).Clicked() {
				location := frame.SourcePath + ":" + line + ":" + column
				ui.After(func() { a.copyDebugText("debug.frame.copyLocation", location) })
			}
			if menu.Item(i18n.Shared(lang, "native.copyRelativeLocation")).Clicked() {
				location := filepath.Base(frame.SourcePath) + ":" + line + ":" + column
				ui.After(func() { a.copyDebugText("debug.frame.copyRelativeLocation", location) })
			}
		}
		a.debugThreadItems(menu, p)
	})
}

// showFrameDisassembly makes the frame at index current and shows the Disassembly section,
// which loads the code around that frame's instruction pointer.
func (a *App) showFrameDisassembly(p *project, index int) {
	a.performed("debug.frame.showDisassembly", surfaceContextMenu)
	if index != p.debug.vars.frame {
		a.selectDebugFrame(p, index)
	}
	p.debug.section = debugSectionDisassembly
}

// debugInstructionMenu is the menu of one instruction of the disassembly.
func (a *App) debugInstructionMenu(row ui.Box, p *project, instruction core.DebugInstruction) {
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		d := &p.debug
		lang := a.language()
		menu.WidthRange(200, 280)
		address := instruction.Address
		if d.capabilities != nil && d.capabilities.SupportsInstructionBreakpoints {
			label := i18n.Shared(lang, "debugger.disassembly.setBreakpoint")
			if slices.ContainsFunc(d.instructionBreakpoints, func(b core.DebugInstructionBreakpoint) bool { return b.InstructionReference == address }) {
				label = i18n.Shared(lang, "debugger.disassembly.removeBreakpoint")
			}
			if menu.Item(label).Clicked() {
				ui.After(func() {
					a.performed("debug.instruction.toggleBreakpoint", surfaceContextMenu)
					a.toggleInstructionBreakpoint(p, address)
				})
			}
			menu.Separator()
		}
		if d.capabilities != nil && d.capabilities.SupportsReadMemoryRequest &&
			menu.Item(i18n.Shared(lang, "debugger.disassembly.readMemoryAtAddress")).Disabled(d.state != "paused" || d.memory.loading).Clicked() {
			ui.After(func() {
				a.performed("debug.instruction.readMemory", surfaceContextMenu)
				a.readDebugMemoryAt(p, address)
			})
		}
		if menu.Item(i18n.Shared(lang, "debugger.disassembly.copyAddress")).Clicked() {
			ui.After(func() { a.copyDebugText("debug.instruction.copyAddress", address) })
		}
		if menu.Item(i18n.Shared(lang, "debugger.disassembly.copyInstruction")).Clicked() {
			text := instruction.Instruction
			ui.After(func() { a.copyDebugText("debug.instruction.copyInstruction", text) })
		}
	})
}

// debugVariableMenu is the menu of one variable, opened from its name or anywhere on its row:
// Set Value selects the row, which shows the field that gives it a new value; Break on Field
// Access watches it; Add to Watches evaluates its expression at each stop.
func (a *App) debugVariableMenu(name ui.Box, p *project, node *debugVarNode) {
	d := &p.debug
	v := &d.vars
	ui.ContextMenu(name, func(menu *ui.MenuItems) {
		lang := a.language()
		menu.WidthRange(180, 260)
		edits := !node.writing && canEditDebugVariable(d, node)
		if edits && menu.Item(i18n.Shared(lang, "native.setValue")).Clicked() {
			ui.After(func() {
				a.performed("debug.variable.setValue", surfaceContextMenu)
				if a.project != p || node.writing || !canEditDebugVariable(d, node) {
					return
				}
				v.json, v.selected = false, node
				v.edit = debugVariableEdit{node: node, focus: true}
				v.edit.field.SetText(node.value)
				v.edit.field.Select(0, len([]rune(node.value)))
			})
		}
		// Only Core's indexed assignment is offered as an expression. The
		// user chooses it; the host never infers it from a type name.
		if edits && node.editSuggestion[0] != "" && menu.Item(i18n.Shared(lang, "native.setValueAsExpression")).Clicked() {
			ui.After(func() {
				a.performed("debug.variable.setValueAsExpression", surfaceContextMenu)
				if a.project != p || node.writing || !canEditDebugVariable(d, node) {
					return
				}
				v.json, v.selected = false, node
				if v.edit.node == node {
					// Keep what the user typed, for example after Set Value was refused.
					v.edit.expression, v.edit.focus, v.edit.failure = true, true, ""
					return
				}
				v.edit = debugVariableEdit{node: node, focus: true, expression: true}
				v.edit.field.SetText(node.value)
				v.edit.field.Select(0, len([]rune(node.value)))
			})
		}
		if !node.scope && node.parentRef > 0 && d.state == "paused" && d.capabilities != nil && d.capabilities.SupportsDataBreakpoints &&
			menu.Item(i18n.Shared(lang, "native.breakOnFieldAccess")).Clicked() {
			name, parent := node.name, node.parentRef
			ui.After(func() {
				a.performed("debug.variable.breakOnAccess", surfaceContextMenu)
				a.requestDataBreakpoint(p, name, parent)
			})
		}
		if !node.scope {
			menu.Separator()
			if menu.Item(i18n.Shared(lang, "native.copyValue")).Clicked() {
				value := node.value
				ui.After(func() { a.copyDebugText("debug.variable.copyValue", value) })
			}
			expression := node.evaluateName
			if expression == "" {
				expression = node.name
			}
			if menu.Item(i18n.Shared(lang, "native.copyExpression")).Clicked() {
				ui.After(func() { a.copyDebugText("debug.variable.copyExpression", expression) })
			}
		}
		if menu.Item(i18n.Shared(lang, "native.copyName")).Clicked() {
			name := node.name
			ui.After(func() { a.copyDebugText("debug.variable.copyName", name) })
		}
		if watched := node.evaluateName; !node.scope && watched != "" {
			menu.Separator()
			if menu.Item(i18n.Shared(lang, "native.addToWatches")).Disabled(d.state != "paused").Clicked() {
				ui.After(func() {
					if a.project != p || d.activeSession() == nil || d.state != "paused" {
						return
					}
					a.performed("debug.variable.addWatch", surfaceContextMenu)
					a.appendDebugWatch(p, watched)
				})
			}
		}
	})
}

// debugWatchMenu is the menu of the watch at index.
func (a *App) debugWatchMenu(row ui.Box, p *project, index int) {
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		t, w := a.text.Debug, &p.debug.watch
		if index >= len(w.entries) {
			return
		}
		lang := a.language()
		entry := w.entries[index]
		menu.WidthRange(160, 240)
		if menu.Item(i18n.Shared(lang, "native.refreshWatches")).Clicked() {
			ui.After(func() {
				a.performed("debug.watch.refresh", surfaceContextMenu)
				a.refreshDebugWatches(p)
			})
		}
		if menu.Item(i18n.Shared(lang, "native.editWatch")).Clicked() {
			ui.After(func() {
				a.performed("debug.watch.edit", surfaceContextMenu)
				w.beginEdit(index)
			})
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "native.copyValue")).Disabled(entry.value == "").Clicked() {
			ui.After(func() { a.copyDebugText("debug.watch.copyValue", entry.value) })
		}
		if menu.Item(i18n.Shared(lang, "native.copyExpression")).Clicked() {
			ui.After(func() { a.copyDebugText("debug.watch.copyExpression", entry.expression) })
		}
		menu.Separator()
		if menu.Item(t.RemoveWatch).Clicked() {
			ui.After(func() {
				a.performed("debug.watch.remove", surfaceContextMenu)
				a.removeDebugWatch(p, index)
			})
		}
	})
}

// debugBreakpointMenu is the menu of the line breakpoint in path at line.
func (a *App) debugBreakpointMenu(row ui.Box, p *project, path string, line int64, disabled bool) {
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		t := a.text.Debug
		lang := a.language()
		menu.WidthRange(160, 240)
		if menu.Item(t.Breakpoint.Edit).Clicked() {
			ui.After(func() { a.openBreakpointEdit(p, path, line) })
		}
		toggle, action := i18n.Shared(lang, "debugger.disableBreakpoint"), "debug.breakpoint.disable"
		if disabled {
			toggle, action = i18n.Shared(lang, "debugger.enableBreakpoint"), "debug.breakpoint.enable"
		}
		if menu.Item(toggle).Clicked() {
			ui.After(func() {
				a.performed(action, surfaceContextMenu)
				a.setBreakpointEnabled(p, path, line, disabled)
			})
		}
		if menu.Item(i18n.Shared(lang, "git.jumpToSource")).Clicked() {
			ui.After(func() {
				a.performed("debug.breakpoint.jumpToSource", surfaceContextMenu)
				a.openFileAtPosition(p, path, int(max(line-1, 0)), 0)
			})
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "debugger.removeBreakpoint")).Clicked() {
			ui.After(func() {
				a.performed("debug.breakpoint.remove", surfaceContextMenu)
				a.removeBreakpoint(p, path, line)
			})
		}
		if menu.Item(i18n.Shared(lang, "native.removeAll")).Clicked() {
			ui.After(func() {
				a.performed("debug.breakpoint.removeAll", surfaceContextMenu)
				a.removeAllBreakpoints(p)
			})
		}
	})
}

// removeAllBreakpoints drops every stored line breakpoint and tells the active adapter, file by
// file, that those files have none left.
func (a *App) removeAllBreakpoints(p *project) {
	paths := make([]string, 0, len(p.debug.breakpoints))
	for path := range p.debug.breakpoints {
		paths = append(paths, path)
	}
	for _, path := range paths {
		delete(p.debug.breakpoints, path)
		if p.debug.activeSession() != nil {
			a.sendDebugBreakpoints(p, path)
		}
	}
}
