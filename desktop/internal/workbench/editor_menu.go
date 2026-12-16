package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The editor's context menu, laid out as the IDE's: the context actions first, the clipboard,
// then finding and navigating, editing code, running the file, and the file's places and
// history. The top level keeps what is used most; the rest sits in submenus by kind (Select,
// Find, Go To, Folding, Code, More Run/Debug, Open In, Git). A secondary press on the gutter
// opens the gutter's menu instead: the line's breakpoint and Git change, and the Git markers.
// Each item does what its chord or button does, through the same functions, so the two never
// differ; an item shows the chord the user's keymap gives its action. c is the page's C, and
// the actions run after the paint, when the menu has closed.

// gutterMenuPress is a secondary press on the gutter of a document: the menu it opens is the
// gutter's menu of the zero-based line.
type gutterMenuPress struct {
	line int
	// inBlame is true when the secondary press landed inside the Git Blame annotation column.
	inBlame bool
	// menuShown says the menu the press opened has been painted.
	menuShown bool
}

// gutterMenuPainted follows the editor menu of d in the paint that declared it: the gutter press
// is kept while the menu it opened shows and dropped once that menu has closed.
func (a *App) gutterMenuPainted(d *document, shown bool) {
	press := d.gutterMenu
	if press == nil {
		return
	}
	switch {
	case shown:
		press.menuShown = true
	case press.menuShown:
		d.gutterMenu = nil
	}
}

// editorMenuItems declares the editor's context menu for document d.
func (a *App) editorMenuItems(p *project, d *document) func(*ui.MenuItems) {
	language := a.language()
	primary := primaryModifier()
	return func(menu *ui.MenuItems) {
		menu.WidthRange(240, 300)
		if press := d.gutterMenu; press != nil {
			if press.inBlame {
				a.blameGutterMenuItems(p, d, menu, press.line)
			} else {
				a.gutterMenuItems(p, d, menu, press.line)
			}
			return
		}
		readOnly := d.view.ReadOnly()
		if !p.standalone {
			_, codeActions := a.editorServer(d, featureCodeActions)
			if menu.Item(i18n.Shared(language, "desktop.editorMenu.codeActions")).Icon(a.actionIcon(actionicons.IntentionBulb)).Keys(gfx.ModifierAlt, "enter").Disabled(readOnly || !codeActions).Clicked() {
				ui.After(func() { a.startPluginCodeActions(p, d, nil, surfaceContextMenu) })
			}
			menu.Separator()
		}
		a.editorClipboardItems(p, d, menu, readOnly)
		menu.Separator()
		if !p.standalone {
			// A right click outside the selection has put the caret on the word clicked, so the
			// usages are of that word.
			if a.withCommandKeys(menu.Item(i18n.Shared(language, "desktop.editorMenu.findUsages")), shortcuts.References).Clicked() {
				ui.After(func() {
					line, column := d.view.CaretUTF16()
					a.startPluginReferences(p, d, line, column)
				})
			}
		}
		a.editorFindMenu(p, d, menu, readOnly)
		a.editorGoToMenu(p, d, menu)
		a.editorFoldingMenu(d, menu)
		menu.Separator()
		if !p.standalone {
			if a.withCommandKeys(menu.Item(i18n.Shared(language, "desktop.editorMenu.rename")), shortcuts.Rename).Disabled(readOnly).Clicked() {
				ui.After(func() { a.openPluginRename(p, d) })
			}
			a.editorRefactorMenu(p, d, menu, readOnly)
			if menu.Item(i18n.Shared(language, "desktop.editorMenu.reformat")).Icon(a.actionIcon(actionicons.ReformatCode)).Disabled(readOnly).Clicked() {
				ui.After(func() { a.startPluginFormattingAtSelection(p, d) })
			}
		}
		a.editorCodeMenu(p, d, menu, readOnly, primary)
		if d.view.DocBlockCount() > 0 {
			menu.Sub(i18n.Shared(language, "desktop.contextMenu.docComments"), func(sub *ui.MenuItems) {
				a.docCommentMenuItems(d, sub)
			})
		}
		a.editorRunMenu(p, d, menu)
		menu.Separator()
		_, inside := projectRelative(p.root, d.path)
		a.openInMenu(p, menu, d.path, false)
		if !p.standalone && inside && !d.virtual {
			a.localHistoryMenu(p, menu, d.path, false)
		}
		if !a.fileVcsMenu(p, menu, d.path, d) {
			a.fileGitMenu(p, menu, d.path, d)
		}
		a.editorCompareMenuItems(p, d, menu)
		if !p.standalone {
			menu.Separator()
			item := a.withCommandKeys(menu.Item(a.text.Keymap.InlineEdit), shortcuts.InlineEdit)
			if item.Disabled(readOnly || !a.aiKernelReady()).Clicked() {
				ui.After(func() {
					a.selectDocument(p, d.id)
					a.requestInlineEdit(p, d.view)
				})
			}
			if a.canSendEditorContextToAgent(p, d) {
				if menu.Item(a.sendToAgentLabel(d)).Icon(icons.Bot).Clicked() {
					ui.After(func() { a.sendEditorContextToAgent(p, d, surfaceContextMenu) })
				}
			}
		}
	}
}

// editorClipboardItems declares Cut, Copy and Paste, and the Copy / Paste Special and Select
// submenus. Cut, Copy, Paste and Select All run the editor's chords, so a multi-caret
// selection, a line edit and a plugin's own handling apply to them as to the chord.
func (a *App) editorClipboardItems(p *project, d *document, menu *ui.MenuItems, readOnly bool) {
	language := a.language()
	primary := primaryModifier()
	if menu.Item(i18n.Shared(language, "desktop.files.cut")).Icon(a.actionIcon(actionicons.Cut)).Keys(primary, "x").Disabled(readOnly).Clicked() {
		ui.After(func() {
			a.performed("editor.contextMenu.cut", surfaceContextMenu)
			a.editorChord(d, "x")
		})
	}
	if menu.Item(i18n.Shared(language, "desktop.files.copy")).Icon(a.actionIcon(actionicons.Copy)).Keys(primary, "c").Clicked() {
		ui.After(func() {
			a.performed("editor.contextMenu.copy", surfaceContextMenu)
			a.editorChord(d, "c")
		})
	}
	if menu.Item(i18n.Shared(language, "desktop.files.paste")).Icon(a.actionIcon(actionicons.Paste)).Keys(primary, "v").Disabled(readOnly).Clicked() {
		ui.After(func() {
			a.performed("editor.contextMenu.paste", surfaceContextMenu)
			a.editorChord(d, "v")
		})
	}
	menu.Sub(i18n.Shared(language, "desktop.contextMenu.copyPasteSpecial"), func(sub *ui.MenuItems) {
		_, inside := projectRelative(p.root, d.path)
		a.copyPathMenuWith(sub, d.path, inside, "editor", func(paths *ui.MenuItems) {
			paths.Separator()
			if paths.Item(i18n.Shared(language, "native.copySourceLocation")).Clicked() {
				ui.After(func() { a.copyReferenceLocation(p, d) })
			}
		})
	})
	menu.Sub(i18n.Shared(language, "desktop.contextMenu.select"), func(sub *ui.MenuItems) {
		if sub.Item(i18n.Shared(language, "menu.selectAll")).Keys(primary, "a").Clicked() {
			ui.After(func() {
				a.performed("editor.contextMenu.selectAll", surfaceContextMenu)
				a.editorChord(d, "a")
			})
		}
		sub.Separator()
		t := a.text.Commands
		occurrences := []struct {
			id, title string
			run       func(*editorview.View) bool
		}{
			{"editor.addNextOccurrence", t.AddNextOccurrence, (*editorview.View).AddNextOccurrence},
			{"editor.unselectOccurrence", t.UnselectOccurrence, (*editorview.View).UnselectOccurrence},
			{"editor.selectAllOccurrences", t.SelectAllOccurrences, (*editorview.View).SelectAllOccurrences},
		}
		for _, o := range occurrences {
			if a.withCommandKeys(sub.Item(o.title), o.id).Clicked() {
				ui.After(func() {
					a.performed("command."+o.id, surfaceContextMenu)
					a.caretCommand(d, o.run)
				})
			}
		}
	})
}

// editorFindMenu declares the Find submenu: find and replace in the file, and in the project's
// files.
func (a *App) editorFindMenu(p *project, d *document, menu *ui.MenuItems, readOnly bool) {
	language := a.language()
	t := a.text.Commands
	menu.Sub(i18n.Shared(language, "menu.find"), func(sub *ui.MenuItems) {
		if a.withCommandKeys(sub.Item(t.Find).Icon(a.actionIcon(actionicons.Search)), "editor.find").Clicked() {
			ui.After(func() { a.selectDocument(p, d.id); a.openEditorFind(false, surfaceContextMenu) })
		}
		if a.withCommandKeys(sub.Item(t.Replace).Icon(a.actionIcon(actionicons.Replace)), "editor.replace").Disabled(readOnly).Clicked() {
			ui.After(func() { a.selectDocument(p, d.id); a.openEditorFind(true, surfaceContextMenu) })
		}
		if p.standalone {
			return
		}
		sub.Separator()
		if a.withCommandKeys(sub.Item(t.FindInFiles), "search.files").Clicked() {
			ui.After(func() {
				a.performed("workspace.search.open", surfaceContextMenu)
				a.openFindInFiles(p, false)
			})
		}
		if a.withCommandKeys(sub.Item(t.ReplaceInFiles), "search.replace").Clicked() {
			ui.After(func() {
				a.performed("workspace.replace.open", surfaceContextMenu)
				a.openFindInFiles(p, true)
			})
		}
	}).Icon(a.actionIcon(actionicons.Search))
}

// editorGoToMenu declares the Go To submenu: the declarations of the symbol at the caret, a
// line or a recent place, and the navigation history.
func (a *App) editorGoToMenu(p *project, d *document, menu *ui.MenuItems) {
	language := a.language()
	menu.Sub(i18n.Shared(language, "desktop.contextMenu.goTo"), func(sub *ui.MenuItems) {
		if !p.standalone {
			if a.withCommandKeys(sub.Item(i18n.Shared(language, "desktop.contextMenu.goToDefinition")), shortcuts.Declaration).Clicked() {
				ui.After(func() {
					line, column := d.view.CaretUTF16()
					a.startPluginDefinition(p, d, line, column, true)
				})
			}
			line, _ := d.view.CaretUTF16()
			_, implementations := a.editorServer(d, featureImplementation)
			hasDownAction := len(editorActionChoices(d.actions, line, "navigate-down")) > 0
			if a.withCommandKeys(sub.Item(i18n.Shared(language, "desktop.contextMenu.goToImplementation")), shortcuts.Implementation).Disabled(!implementations && !hasDownAction).Clicked() {
				ui.After(func() {
					line, column := d.view.CaretUTF16()
					a.startPluginImplementation(p, d, line, column, true)
				})
			}
			hasUpAction := len(editorActionChoices(d.actions, line, "navigate-up")) > 0
			if a.withCommandKeys(sub.Item(i18n.Shared(language, "desktop.contextMenu.goToSuper")), shortcuts.SuperDeclaration).Disabled(!hasUpAction).Clicked() {
				ui.After(func() { a.triggerGoToSuper(p, d) })
			}
			sub.Separator()
		}
		if a.withCommandKeys(sub.Item(i18n.Shared(language, "desktop.contextMenu.goToLine")), shortcuts.GoToLine).Clicked() {
			ui.After(func() { a.openNavigation(p) })
		}
		if !p.standalone {
			if a.withCommandKeys(sub.Item(a.text.Commands.RecentEdits), "editor.recentEdits").Clicked() {
				ui.After(func() {
					a.performed("command.editor.recentEdits", surfaceContextMenu)
					a.openRecentFiles(true)
				})
			}
		}
		sub.Separator()
		if a.withCommandKeys(sub.Item(a.text.Keymap.NavigateBack), shortcuts.NavigateBack).Clicked() {
			ui.After(func() { a.stepNavigation(p, false) })
		}
		if a.withCommandKeys(sub.Item(a.text.Keymap.NavigateForward), shortcuts.NavigateForward).Clicked() {
			ui.After(func() { a.stepNavigation(p, true) })
		}
	})
}

// editorFoldingMenu declares the Folding submenu: the region at the caret and every region.
func (a *App) editorFoldingMenu(d *document, menu *ui.MenuItems) {
	t := a.text.Commands
	folds := []struct {
		id, title string
		icon      actionicons.Icon
		run       func(*editorview.View)
	}{
		{"editor.fold", t.Fold, 0, func(v *editorview.View) { v.FoldAtCaret() }},
		{"editor.unfold", t.Unfold, 0, func(v *editorview.View) { v.UnfoldAtCaret() }},
		{"editor.foldAll", t.FoldAll, actionicons.CollapseAll, (*editorview.View).FoldAll},
		{"editor.unfoldAll", t.UnfoldAll, actionicons.ExpandAll, (*editorview.View).UnfoldAll},
	}
	menu.Sub(i18n.Shared(a.language(), "desktop.contextMenu.folding"), func(sub *ui.MenuItems) {
		for i, f := range folds {
			if i == 2 {
				sub.Separator()
			}
			item := sub.Item(f.title)
			if f.icon != 0 {
				item = item.Icon(a.actionIcon(f.icon))
			}
			if a.withCommandKeys(item, f.id).Clicked() {
				ui.After(func() {
					a.performed("command."+f.id, surfaceContextMenu)
					a.foldCommand(d, f.run)
				})
			}
		}
	}).Icon(a.actionIcon(actionicons.CollapseAll))
}

// editorCodeMenu declares the Code submenu: server actions, line edits and parameter hints.
func (a *App) editorCodeMenu(p *project, d *document, menu *ui.MenuItems, readOnly bool, primary gfx.Modifiers) {
	language := a.language()
	menu.Sub(i18n.Shared(language, "desktop.contextMenu.code"), func(sub *ui.MenuItems) {
		if !p.standalone && !readOnly && !d.caretView().IsComposing() {
			if server, offered := a.editorServer(d, featureCodeActions); offered {
				shown := false
				item := func(kind, label string) {
					if !server.features["codeAction."+kind] {
						return
					}
					shown = true
					if sub.Item(label).Clicked() {
						ui.After(func() { a.startPluginCodeActions(p, d, []string{kind}, surfaceContextMenu) })
					}
				}
				item("quickfix", i18n.Shared(language, "desktop.intentions.quickFix"))
				item("refactor", i18n.Shared(language, "desktop.intentions.refactor"))
				item("source", i18n.Shared(language, "desktop.intentions.source"))
				item("source.organizeImports", i18n.Shared(language, "desktop.intentions.organizeImports"))
				if shown {
					sub.Separator()
				}
			}
		}
		if sub.Item(i18n.Shared(language, "desktop.editorMenu.toggleComment")).Keys(primary, "/").Disabled(readOnly).Clicked() {
			ui.After(func() { a.runLineOperation(p, d, core.ToggleLineComment) })
		}
		sub.Separator()
		if sub.Item(i18n.Shared(language, "desktop.editorMenu.duplicateLine")).Keys(gfx.ModifierAlt|gfx.ModifierShift, "down").Disabled(readOnly).Clicked() {
			ui.After(func() { a.runLineOperation(p, d, core.DuplicateLine) })
		}
		if sub.Item(i18n.Shared(language, "desktop.editorMenu.deleteLine")).Keys(primary|gfx.ModifierShift, "k").Disabled(readOnly).Clicked() {
			ui.After(func() { a.runLineOperation(p, d, core.DeleteLine) })
		}
		if sub.Item(i18n.Shared(language, "desktop.editorMenu.moveLineUp")).Keys(gfx.ModifierAlt, "up").Disabled(readOnly).Clicked() {
			ui.After(func() { a.runLineOperation(p, d, core.MoveLineUp) })
		}
		if sub.Item(i18n.Shared(language, "desktop.editorMenu.moveLineDown")).Keys(gfx.ModifierAlt, "down").Disabled(readOnly).Clicked() {
			ui.After(func() { a.runLineOperation(p, d, core.MoveLineDown) })
		}
		if p.standalone {
			return
		}
		sub.Separator()
		_, parameterInfo := a.editorServer(d, featureSignatureHelp)
		if sub.Item(i18n.Shared(language, "desktop.semantics.signatureHelp")).Keys(primary, "p").Disabled(!parameterInfo).Clicked() {
			ui.After(func() {
				line, column := d.view.CaretUTF16()
				a.startPluginSignatureHelp(p, d, line, column, surfaceContextMenu)
			})
		}
	})
}

// editorSelectedExpression returns the trimmed text currently selected in d, or empty when
// nothing non-blank is selected.
func editorSelectedExpression(d *document) string {
	if d == nil || d.view == nil {
		return ""
	}
	return strings.TrimSpace(d.view.SelectedText())
}

// editorRunMenu declares Run and Debug of the file, as the title bar's Current File runs it,
// and the More Run/Debug submenu: the plugin actions that start on the caret line, the run
// configurations, and evaluating or watching the selection during a debug session. A project
// on a remote host runs nothing from here, as its title bar runs nothing.
func (a *App) editorRunMenu(p *project, d *document, menu *ui.MenuItems) {
	if p.standalone || p.remote != nil {
		return
	}
	language := a.language()
	menu.Separator()
	runFile := func(window string, action titleAction, id string) {
		ui.After(func() {
			a.selectDocument(p, d.id)
			a.performed(id, surfaceContextMenu)
			a.openToolWindow(window)
			a.performCurrentFileAction(p, action)
		})
	}
	if menu.Item(i18n.SharedFormat(language, "desktop.contextMenu.runFile", map[string]string{"name": d.name})).Icon(a.actionIcon(actionicons.Run)).Clicked() {
		runFile(itemRun, titleActionRun, "editor.contextMenu.run")
	}
	if menu.Item(i18n.SharedFormat(language, "desktop.contextMenu.debugFile", map[string]string{"name": d.name})).Icon(a.actionIcon(actionicons.Debug)).Clicked() {
		runFile(itemDebug, titleActionDebug, "editor.contextMenu.debug")
	}
	menu.Sub(i18n.Shared(language, "desktop.contextMenu.moreRunDebug"), func(sub *ui.MenuItems) {
		if a.editorActionMenuItems(p, d, sub) {
			sub.Separator()
		}
		if sub.Item(i18n.Shared(language, "native.editConfiguration")).Icon(a.actionIcon(actionicons.Settings)).Clicked() {
			ui.After(func() {
				a.performed("editor.contextMenu.editConfigurations", surfaceContextMenu)
				a.editRunConfigurations(p)
			})
		}
		if p.debug.activeSession() == nil {
			return
		}
		paused := p.debug.state == "paused" && len(p.debug.frames) > 0
		sub.Separator()
		expression := editorSelectedExpression(d)
		if sub.Item(i18n.Shared(language, "native.evaluateExpression")).Icon(a.actionIcon(actionicons.EvaluateExpression)).Disabled(!paused || expression == "").Clicked() {
			ui.After(func() {
				if a.project != p || p.debug.activeSession() == nil || p.debug.state != "paused" || len(p.debug.frames) == 0 {
					return
				}
				a.openToolWindow(itemDebug)
				p.debug.section = debugSectionThreads
				p.debug.watch.input = expression
				a.evaluateDebugInput(p, surfaceContextMenu)
			})
		}
		if sub.Item(i18n.Shared(language, "native.addToWatches")).Disabled(expression == "").Clicked() {
			ui.After(func() {
				if a.project != p || p.debug.activeSession() == nil {
					return
				}
				a.performed("editor.contextMenu.addToWatches", surfaceContextMenu)
				a.openToolWindow(itemDebug)
				p.debug.section = debugSectionThreads
				a.appendDebugWatch(p, expression)
			})
		}
	})
}

// gutterMenuItems declares the gutter's menu of the zero-based line of d: the line's
// breakpoint, its Git change and the Git markers, and the editor's Show Line Numbers switch.
// A file that cannot have breakpoints shows none, and a file outside a Git repository shows
// no Git items.
func (a *App) gutterMenuItems(p *project, d *document, menu *ui.MenuItems, line int) {
	language := a.language()
	path, at := d.path, int64(line+1)
	hasAbove := false
	if !p.standalone {
		index, found := breakpointIndex(p.debug.breakpoints[path], at)
		toggle := a.withCommandKeys(menu.Item(a.text.Commands.ToggleBreakpoint), "debug.toggleBreakpoint")
		if toggle.Icon(fileicons.ForBreakpoint(true, true, false, a.colors.Dark)).Clicked() {
			ui.After(func() {
				a.performed("debug.gutter.toggleBreakpoint", surfaceContextMenu)
				a.toggleBreakpointAt(p, path, at)
			})
		}
		if found {
			disabled := p.debug.breakpoints[path][index].disabled
			if menu.Item(a.text.Debug.Breakpoint.Edit).Clicked() {
				ui.After(func() { a.openBreakpointEdit(p, path, at) })
			}
			label, action := i18n.Shared(language, "debugger.disableBreakpoint"), "debug.breakpoint.disable"
			if disabled {
				label, action = i18n.Shared(language, "debugger.enableBreakpoint"), "debug.breakpoint.enable"
			}
			if menu.Item(label).Clicked() {
				ui.After(func() {
					a.performed(action, surfaceContextMenu)
					a.setBreakpointEnabled(p, path, at, disabled)
				})
			}
		}
		hasAbove = true
	}
	lookup, suppressGit := a.resolveFileVcsMenu(p, menu, path)
	inGitRepo := false
	inPluginVcs := false
	if suppressGit {
		if lookup != nil && lookup.outcome == fileVcsOutcomePlugin {
			if _, view, state, root, ok := a.lookupVcsTarget(p, lookup); ok && !(state.loading && view.capabilities == nil) {
				inPluginVcs = true
				ch := state.change(lookup.rel)
				unversioned := ch != nil && !vcsVersioned(ch)
				addedVcs := false
				if view.can(core.VcsCapabilityAnnotate) && (!unversioned || d.annotate.active) {
					if hasAbove {
						menu.Separator()
					}
					blameLabel := i18n.Shared(language, "git.blame.annotate")
					if d.annotate.active {
						blameLabel = i18n.Shared(language, "git.blame.hide")
					}
					rel := lookup.rel
					if menu.Item(blameLabel).Clicked() {
						ui.After(func() {
							if id, w, r, ok := p.vcs.windowForVcs(a.vcsWindowsShown(), root.Vcs, root.ID); ok {
								a.toggleVcsAnnotate(p, d, p.vcsTargetOfRoot(id, w, r), rel, surfaceContextMenu)
							}
						})
					}
					hasAbove = true
					addedVcs = true
				}
				if a.vcsHunkMenu(p, d, menu, line, hasAbove && !addedVcs) {
					hasAbove = true
				}
			}
		}
	} else if p.git.isRepository() {
		if rel, ok := gitRelativePath(p.git.repositoryRoot(p.root), path); ok {
			inGitRepo = true
			if hasAbove {
				menu.Separator()
			}
			if change, changed := p.git.changeAt(rel); !changed || !change.Untracked && change.Status != "??" {
				blameLabel := i18n.Shared(language, "git.blame.annotate")
				if d.annotate.active {
					blameLabel = i18n.Shared(language, "git.blame.hide")
				}
				if menu.Item(blameLabel).Clicked() {
					ui.After(func() { a.toggleBlameAnnotate(p, d, surfaceContextMenu) })
				}
			}
			if menu.Item(i18n.Shared(language, "desktop.editorMenu.lineHistory")).Clicked() {
				ui.After(func() { a.startLineHistory(p, d, surfaceContextMenu) })
			}
			a.gitHunkMenu(p, d, menu, line)
			hasAbove = true
		}
	}
	if hasAbove {
		menu.Separator()
	}
	if on := a.editorPreferences.LineNumbers; menu.Item(i18n.Shared(language, "desktop.contextMenu.showLineNumbers")).Checked(on).Clicked() {
		ui.After(func() {
			a.performed("editor.gutter.toggleLineNumbers", surfaceContextMenu)
			a.setShowLineNumbers(!on)
		})
	}
	if inGitRepo {
		if on := a.gitGutterEnabled(); menu.Item(i18n.Shared(language, "desktop.git.settings.gutter")).Checked(on).Clicked() {
			ui.After(func() {
				a.performed("git.gutter.toggle", surfaceContextMenu)
				a.setHideGitGutter(on)
			})
		}
	} else if inPluginVcs {
		if on := a.gitGutterEnabled(); menu.Item(i18n.Shared(language, "desktop.contextMenu.showChangeMarkers")).Checked(on).Clicked() {
			ui.After(func() {
				a.performed("vcs.gutter.toggle", surfaceContextMenu)
				a.setHideGitGutter(on)
			})
		}
	}
}

// blameGutterMenuItems declares the context menu for a secondary press inside the Git Blame
// annotation gutter column: Close Annotations, Show in Git Log, Show Diff, Show Line History
// and Copy Revision Number.
func (a *App) blameGutterMenuItems(p *project, d *document, menu *ui.MenuItems, line int) {
	language := a.language()
	isProvider := d.annotate.providerVcs != ""
	if menu.Item(i18n.Shared(language, "git.blame.hide")).Clicked() {
		ui.After(func() {
			if isProvider {
				a.performed("vcs.annotate.hide", surfaceContextMenu)
			} else {
				a.performed("git.blame.hide", surfaceContextMenu)
			}
			a.closeBlameAnnotate(d)
		})
	}
	blk, ok := d.blameBlockAtLine(line)
	if !ok {
		return
	}
	menu.Separator()
	if !blk.uncommitted && blk.hash != "" {
		if !isProvider || a.canJumpVcsAnnotate(p, &d.annotate) {
			if menu.Item(i18n.Shared(language, "desktop.git.blame.showInLog")).Icon(a.actionIcon(actionicons.History)).Clicked() {
				ui.After(func() { a.jumpToBlameCommit(p, d, blk, line, surfaceContextMenu) })
			}
		}
	}
	if !isProvider || blk.uncommitted {
		if menu.Item(i18n.Shared(language, "git.blame.showDiff")).Icon(a.actionIcon(actionicons.Diff)).Clicked() {
			ui.After(func() { a.showBlameCommitDiff(p, d, blk, line, surfaceContextMenu) })
		}
	}
	if !isProvider {
		if menu.Item(i18n.Shared(language, "desktop.editorMenu.lineHistory")).Clicked() {
			ui.After(func() { a.startLineHistory(p, d, surfaceContextMenu) })
		}
	}
	if !blk.uncommitted && blk.hash != "" {
		menu.Separator()
		if menu.Item(i18n.Shared(language, "git.blame.copyRevision")).Icon(a.actionIcon(actionicons.Copy)).Clicked() {
			ui.After(func() {
				if isProvider {
					a.copyVcsRevision(blk, surfaceContextMenu)
				} else {
					a.copyBlameRevision(blk, surfaceContextMenu)
				}
			})
		}
	}
}
