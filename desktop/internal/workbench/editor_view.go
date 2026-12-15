package workbench

import (
	"math"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// editorGroups declares the editor area as its tree of groups and reports whether there is
// one. With no tree the editor is empty, and editorArea declares what an empty editor shows
// instead.
func (a *App) editorGroups() bool {
	p := a.project
	if p == nil || p.terms.layout == nil {
		return false
	}
	a.editorNode(p.terms.layout).Fill()
	return true
}

// editorNode declares a node of the editor's tree: a group for a leaf, or for a container its
// two children with a splitter between them. The splitter is declared right after the first
// child and before the second, as Viva wants.
//
// The splitter keeps the share the first child takes of the container (its Ratio), so a
// window resized in either direction keeps the proportion, and a share that was chosen in a
// larger window never pushes the second child out of a smaller one: both children keep the
// least size of a group, which is also the splitter's own limit.
func (a *App) editorNode(n *splitNode) ui.Box {
	if n.leaf() {
		return a.editorGroup(n.group)
	}
	least := float32(editorGroupMinHeight)
	declare := ui.Column
	if n.row {
		least = editorGroupMinWidth
		declare = ui.Row
	}
	if n.state.Ratio <= 0 {
		n.state.Ratio = 0.5
	}
	var first, second ui.Box
	ui.KeyInt(n.id)
	container := declare().Clip().Children(func() {
		first = a.editorNode(n.first)
		ui.Splitter(&n.state).Mins(least, least).Label(a.text.Panel.Resize)
		second = a.editorNode(n.second)
	})
	if n.row {
		first.FillHeight().MinWidth(least).Shrink(1)
		second.Fill().MinWidth(least)
	} else {
		first.FillWidth().MinHeight(least).Shrink(1)
		second.Fill().MinHeight(least)
	}
	return container
}

// editorGroup declares one group of the editor: a strip of its tabs over a body that shows
// the selected file or terminal. The group is recorded for the drag, which aims at the strip
// and the body. A group that shows an open file ends its strip with the soft wrap switch, after
// the Contents button and the switch of a Markdown file's view, or the switch of an SVG or an
// HTML file's view where its picture or page can be shown.
func (a *App) editorGroup(id string) ui.Box {
	u := &a.term
	place := newGroupPlace(id)
	u.groups = append(u.groups, place)
	p := a.project
	doc := p.selectedDocument(id)
	ui.Key(id)
	return ui.Column().Background(a.colors.Editor).Radius(workbenchPanelRadius).Clip().Children(func() {
		layout := a.tabLayout()
		strip := ui.Row().FillWidth().Shrink(0).Items(ui.Start).Gap(chromeGap).PadX(chromeGap).Background(a.colors.Panel).Clip()
		if layout != tabsRows {
			strip.Height(panelHeaderHeight)
		}
		strip.Draw(place.stripHook).Children(func() {
			// The tabs fill the strip and give up their room before the buttons do, so they
			// stay at the end of the strip's first row however many files are open.
			a.tabBar(place, layout, func() {
				if isMarkdownDocument(doc) {
					a.markdownContentsButton(p, doc)
					a.pageModeSwitch(doc)
				} else if (isSVGDocument(doc) && a.previewWeb()) || a.htmlPreviewable(doc) {
					a.pageModeSwitch(doc)
				}
				if doc != nil {
					a.softWrapSwitch()
				}
			})
		})
		if doc != nil && p.gitConflictDialogShows(doc) {
			ui.Spacer()
			return
		}
		if doc != nil && p.safeMode() {
			ui.Part("safeMode")
			a.safeModeNotice(p)
		}
		if doc != nil && doc.conflicted {
			a.documentConflict(doc)
		}
		if doc != nil {
			a.documentGitConflicts(p, doc)
		}
		if doc != nil && p.remote == nil && !p.safeMode() {
			a.buildLinkBanner(p, doc)
		}
		if doc != nil {
			doc.group = id
			a.editorFindBar(p, doc)
		}
		ui.Column().Fill().Draw(place.bodyHook).Children(func() {
			a.groupBody(id, doc)
		})
	})
}

// groupBody declares the body of group id: the control of the file it shows (a Markdown file
// with its rendered page, an SVG file with its picture, an HTML file with its page), of the Diff
// tab, of the viewer tab, the LSP Logs tab or the terminal.
func (a *App) groupBody(id string, doc *document) {
	if isMarkdownDocument(doc) {
		a.markdownDocument(a.project, id, doc)
		return
	}
	if isSVGDocument(doc) && a.previewWeb() {
		a.svgDocument(a.project, id, doc)
		return
	}
	if a.htmlPreviewable(doc) {
		a.htmlDocument(a.project, id, doc)
		return
	}
	if doc != nil {
		a.documentView(id, doc)
		return
	}
	if t := a.project.selectedDiff(id); t != nil {
		a.diffView(a.project, t)
		return
	}
	if t := a.project.selectedViewer(id); t != nil {
		a.viewerView(a.project, t)
		return
	}
	if a.project.selectedLSPLog(id) {
		a.lspLogView()
		return
	}
	if conversation := a.selectedAgentTab(id); conversation != nil {
		a.agentChatBody(a.project, conversation, true)
		return
	}
	if tab := a.project.selectedPullRequestTab(id); tab != nil {
		a.drawPullRequestEditor(a.project, tab)
		return
	}
	if t := a.project.terms.selected(id); t != nil {
		a.terminalView(t)
	}
}

// softWrapSwitch declares the switch that turns soft wrapping of the open files on and off,
// at the end of the strip of a group that shows a file. It looks pressed while wrapping is
// on. The click takes effect in this paint, which sets every view it paints to the new state.
func (a *App) softWrapSwitch() {
	on := a.softWrap
	ui.Part("wrap")
	button := ui.Row().Size(shellHideSize, shellHideSize).Shrink(0).Center().Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), a.text.Editor.SoftWrap, gfx.HitOptions{Role: gfx.RoleSwitch, Checked: on, Cursor: gfx.PointerCursorHand}).
		Pressed(ui.Look{}.Background(a.colors.Active))
	icon := a.colors.Subtle
	if on {
		button = button.Background(a.colors.Active)
		icon = a.colors.Text
	} else {
		button = button.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	button.Children(func() {
		ui.Icon(icons.WrapText).Size(shellIconSize, shellIconSize).Color(icon).
			StateFrom(button).Hover(ui.Look{}.Color(a.colors.Text))
	})
	if button.Clicked() {
		a.softWrap = !on
	}
}

// documentView declares the control of an open file in the group that shows it. The editor
// view paints into it and takes keys, pointer, wheel and typing through the document's
// handlers (see documentInput).
func (a *App) documentView(group string, d *document) {
	// A part names the next element only, so it is given again for the control: its identity is
	// the one the view paints its hits under.
	name := "doc" + strconv.Itoa(d.id)
	ui.Part(name)
	d.hit = ui.ID()
	d.group = group
	ui.Part(name)
	box := ui.Control(d.name, &d.input).Fill().Draw(d.draw)
	if d.find.refocus || d.gitConflicts.refocus {
		box.RequestFocus()
		d.find.refocus = false
		d.gitConflicts.refocus = false
	}
	ui.FocusBind(box, &a.focus, focusTarget{doc: d.id})
	if p := a.project; p != nil {
		a.foldSync(p, d)
		a.docCommentsSync(p, d)
		a.linkSync(p, d)
		a.inlayHintsSync(p, d)
		a.syncStickyHeaders(p, d)
	}
	if p := a.project; p != nil && !d.virtual {
		items, shown := a.editorMenuItems(p, d), false
		ui.ContextMenu(box, func(menu *ui.MenuItems) {
			shown = true
			items(menu)
		})
		a.referenceMenuPainted(d, shown)
		a.docCommentMenuPainted(d, shown)
		a.gutterMenuPainted(d, shown)
		a.refactorMenuPainted(p, d, shown)
		at := d.actionPanel.menuAt
		ui.ContextMenuAt(box, &d.actionPanel.menuOpen, gfx.Point{X: at.X, Y: at.Y + at.Height}, a.editorActionLaneMenu(p, d))
	} else if p := a.project; p != nil && d.virtual {
		d.gutterMenu = nil
		if d.view.DocBlockCount() > 0 {
			shown := false
			ui.ContextMenu(box, func(menu *ui.MenuItems) {
				shown = true
				menu.WidthRange(240, 280)
				if menu.Item(a.text.Commands.Find).Clicked() {
					ui.After(func() { a.selectDocument(p, d.id); a.openEditorFind(false, surfaceContextMenu) })
				}
				menu.Separator()
				a.docCommentMenuItems(d, menu)
			})
			a.docCommentMenuPainted(d, shown)
		}
	}
}

// documentInput makes the handlers and the painter of document d, once, when it is opened.
func (a *App) documentInput(p *project, d *document) {
	var wasFocused bool
	var textInput app.TextInput
	var applyTextEvent func(app.TextEvent) (app.TextState, error)
	onTextEvent := func(event app.TextEvent) (app.TextState, error) {
		state, err := applyTextEvent(event)
		a.syncSymbolHighlights(p, d)
		return state, err
	}
	d.input = ui.Handlers{
		Role:    gfx.RoleTerminal,
		Key:     func(event gfx.KeyEvent) gfx.EventResult { return a.documentKey(p, d, event) },
		Pointer: func(event gfx.PointerEvent) gfx.EventResult { return a.documentPointer(p, d, event) },
		Scroll: func(event gfx.ScrollEvent) gfx.EventResult {
			a.pluginSemanticsScrolled(d)
			a.clearBlameHover(d)
			result, _ := d.view.Scroll(event)
			return result
		},
		// Typing in the document's own editor points the language features back at it.
		Text: func(ctx app.TextInputContext) *app.TextInput {
			d.lens = nil
			input := d.view.TextInput(ctx)
			if input == nil {
				return nil
			}
			textInput = *input
			applyTextEvent = input.OnEvent
			textInput.OnEvent = onTextEvent
			return &textInput
		},
	}
	d.view.SetBlameGutterHandlers(
		func(ev editorview.BlameGutterEvent) { a.blameGutterClicked(p, d, ev) },
		func(ev editorview.BlameGutterEvent, inside bool) { a.blameGutterHovered(p, d, ev, inside) },
	)
	d.draw = func(dc *ui.DrawContext) {
		v := d.view
		prefs := a.editorPreferences
		v.SetPresentation(a.editorPresentation())
		v.Bind(d.hit, d.input.Parts())
		// The minimap's button was declared by the last paint; its click turns the minimap of
		// every view off or on, so the views painted after it in this paint follow too.
		if dc.Canvas.Clicked(d.input.Parts().At(1)) {
			a.toggleMinimap(dc.Canvas)
		}
		v.SetFont(a.editorFont())
		v.SetWrap(a.softWrap)
		v.SetVimMode(a.settings.VimMode)
		v.SetMinimap(!a.settings.HideMinimap)
		v.SetMessages(a.editorMessages())
		v.SetGutterClick(!d.virtual && a.gitGutterEnabled(), func(click editorview.GutterClick) {
			a.gitGutterClicked(d, click)
		})
		var gutterContext func(int)
		if !d.virtual {
			gutterContext = func(line int) {
				a.gutterContextLine(d, line)
			}
		}
		v.SetGutterContext(gutterContext)
		// The blame of the caret line is set before the view paints, so the annotation shown
		// belongs to the line the frame draws.
		a.applyInlineBlame(p, d)
		a.syncBlameAnnotateLanguage(d)
		a.applyDebugGutter(p, d)
		// Inlay requests depend on the geometry published by paint. Resize and
		// the first paint queue a single follow-up with the new viewport.
		first, last, measured := v.VisibleLineRange()
		previousArea := d.lastArea
		d.lastArea = dc.Rect
		v.Paint(dc.Canvas, dc.Rect, a.editorLook())
		if newTop, ok := d.gutterPeekAnchorTop(); ok && (!d.gutter.peekAnchorValid || math.Abs(float64(newTop-d.gutter.peekAnchorTop)) > 0.5) {
			a.invalidator.Invalidate()
		}
		a.syncViewportColorDecorations(p, d)
		if prefs.InlayHints && previousArea != dc.Rect {
			nextFirst, nextLast, ok := v.VisibleLineRange()
			if ok && (!measured || first != nextFirst || last != nextLast) {
				a.invalidator.Invalidate()
			}
		}
		if dc.State.Focused {
			p.docs.group = d.group
			if !wasFocused {
				// Focus can move between visible split editors without selecting a tab.
				// Restore once after paint, keeping snapshots and requests off the draw path.
				a.post(func(a *App) {
					if a.project == p && a.editorFocus == d.id {
						a.syncSymbolHighlights(p, d)
					}
				})
			}
		}
		wasFocused = dc.State.Focused
	}
}

// documentKey gives a key pressed while the file's control has the keyboard to the language
// popups, the language shortcuts and the editor.
func (a *App) documentKey(p *project, d *document, event gfx.KeyEvent) gfx.EventResult {
	d.lens = nil
	return a.documentViewKey(p, d, d.view, event)
}

// documentViewKey gives a key pressed in view, the document's own editor or its editable
// preview, to the language popups, the language shortcuts and view.
func (a *App) documentViewKey(p *project, d *document, view *editorview.View, event gfx.KeyEvent) gfx.EventResult {
	// A semantic request belongs to the caret it was placed at. Every key path ends here, so
	// one sync covers arrows, edits and commands.
	defer a.pluginSemanticsCaretSync()
	if view == d.view {
		defer a.syncSymbolHighlights(p, d)
	}
	if result := a.pluginSemanticsKey(event); result.Handled {
		return result
	}
	if result, handled := a.pluginSemanticsTrigger(event, p, d); handled {
		return result
	}
	if result := a.codeActionsShortcut(event); result.Handled {
		return result
	}
	if result, handled := a.lineEditKey(p, d, event); handled {
		return result
	}
	if result, handled := view.Key(event); handled {
		return result
	}
	if view == d.view && d.find.open && !event.Release && event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		a.closeEditorFind(d)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// documentPointer gives a pointer event of the file's control to the language popups and the
// editor: the press on a text and the moves and the release of the selection it starts,
// wherever they go.
func (a *App) documentPointer(p *project, d *document, event gfx.PointerEvent) gfx.EventResult {
	if event.Target == d.hit && (event.Kind == gfx.PointerDown || event.Kind == gfx.PointerMove) && d.view.StickyHit(event.X, event.Y) {
		return gfx.EventResult{Handled: true}
	}
	// A press puts the caret in the document's own editor; a move over it leaves the language
	// features where the user works, so a list opened in the preview stays open.
	if event.Kind == gfx.PointerDown {
		d.lens = nil
	}
	if event.Kind == gfx.PointerDown || event.Kind == gfx.PointerUp {
		defer func() { d.gutter.justDismissed = nil }()
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary {
		if line, column, ok := d.view.PositionAt(event.X, event.Y); ok {
			a.editor.copyReference.click = &referenceClick{documentID: d.id, line: line, column: column}
		}
		if startLine, rendered, ok := d.view.DocBlockAtPoint(event.X, event.Y); ok {
			d.docComments.menuClick = &docCommentMenuClick{startLine: startLine, rendered: rendered}
		} else {
			d.docComments.menuClick = nil
		}
		// A press on the gutter sets it again through gutterContextLine, as the view takes it.
		d.gutterMenu = nil
		a.clearBlameHover(d)
		if _, _, inBlame := d.view.BlameGutterAt(event.X, event.Y); inBlame {
			d.gutterMenu = &gutterMenuPress{inBlame: true}
		}
	}
	// A semantic popup or request belongs to the caret and symbol it was opened at; any
	// pointer work that moved either closes it before the frame paints.
	defer a.pluginSemanticsCaretSync()
	if result, handled := a.editorActionHoverPointer(event, p, d); handled {
		return result
	}
	if result, handled := a.inlayHintPointer(event, p, d, d.view); handled {
		return result
	}
	linkResult, handled := a.documentLinkPointer(event, p, d, d.view)
	if handled {
		return linkResult
	}
	if result, handled := a.pluginSemanticsPointer(event, p, d, d.view); handled {
		result.Repaint = result.Repaint || linkResult.Repaint
		return result
	}
	result, handled := d.view.Pointer(event)
	if handled {
		a.syncSymbolHighlights(p, d)
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary &&
		event.Target == d.hit && !result.Handled && d.gutterMenu == nil {
		a.prefetchRefactorMenu(p, d)
	}
	result.Repaint = result.Repaint || linkResult.Repaint
	return result
}

// terminalView declares the control of a terminal in the group or the tool window that shows
// it. The terminal paints into it and takes keys, pointer, wheel and typing through its
// handlers (see terminalInput).
func (a *App) terminalView(t *terminal) {
	name := "term" + strconv.Itoa(t.id)
	ui.Part(name)
	t.hit = ui.ID()
	if t.find.open {
		ui.Part(name + "-find")
		ui.Column().Fill().Children(func() {
			a.terminalFindBar(t)
			a.terminalGrid(name, t)
		})
		return
	}
	a.terminalGrid(name, t)
}

// terminalGrid owns terminal input in either layout. A focused grid's Find and zoom
// chords take precedence over the window's editor Find and folding bindings.
func (a *App) terminalGrid(name string, t *terminal) {
	ui.Part(name)
	box := ui.Control(a.text.Terminal.Label, &t.input).Fill().Draw(t.draw)
	if t.refocusGrid {
		box.RequestFocus()
		t.refocusGrid = false
	}
	// A project tree row dropped on the terminal pastes its path (terminal_drop.go).
	box.DropTarget(&a.dnd.tree, a.terminalTreeAccept, a.terminalTreeDrop)
	ui.FocusBind(box, &a.focus, focusTarget{term: t.id})
	if box.Shortcut(primaryModifier(), "f") {
		selection := t.find.openingSelection(t.view)
		ui.After(func() {
			t.find.show(selection)
			a.performed("terminal.find.open", surfaceShortcut)
		})
	}
	a.terminalZoomShortcuts(box)
	a.terminalMenu(box, t)
}

// terminalInput makes the handlers and the painter of terminal t, once, when it is opened.
func (a *App) terminalInput(t *terminal) {
	t.input = ui.Handlers{
		Role: gfx.RoleTerminal,
		Key: func(event gfx.KeyEvent) gfx.EventResult {
			// The terminal sees the release of a key as well: a program can ask for them.
			result, _ := t.view.Key(event)
			return result
		},
		Pointer: func(event gfx.PointerEvent) gfx.EventResult {
			result, _ := t.view.Pointer(event)
			return result
		},
		Scroll: func(event gfx.ScrollEvent) gfx.EventResult {
			result, _ := t.view.Scroll(event)
			return result
		},
		Text: t.view.TextInput,
	}
	t.draw = func(dc *ui.DrawContext) {
		t.view.Bind(t.hit, t.input.Parts())
		// The words are handed over each paint so a change of language reaches the terminals
		// at once; what a terminal already wrote into its grid stays in the language it was
		// written in.
		t.view.SetMessages(a.terminalMessages())
		t.view.SetFont(a.terminalFont())
		t.view.SetCursor(a.terminalCursor())
		t.view.SetOptions(a.terminalOptions())
		t.view.Paint(dc.Canvas, dc.Rect, a.terminalLook())
	}
}

// terminalTabs declares the tabs in the header of the Terminal tool window, after its title:
// a tab for each terminal and open file of the tool window's group, then the buttons that
// open another terminal. The tabs keep their width and, when they do not fit, scroll sideways
// in one row, whatever the editor's tab setting says, with a button that lists the tabs out
// of sight, as an editor group's strip does (see tabBar). The strip is recorded as the place
// a dragged tab can join the group.
func (a *App) terminalTabs() {
	u := &a.term
	place := newGroupPlace(toolGroup)
	u.tool, u.toolDrawn = place, true
	ui.Row().Grow(1).Shrink(1).MinWidth(0).Height(panelHeaderHeight).Items(ui.Center).Gap(chromeGap).Clip().Draw(place.stripHook).Children(func() {
		a.tabBar(place, tabsScroll, func() {
			ui.Part("new")
			if ui.Button(a.text.Terminal.NewTab).Icon(icons.Plus).IconOnly().Ghost().Size(shellHideSize, shellHideSize).Shrink(0).
				Tooltip(a.text.Terminal.NewTab).Clicked() {
				ui.After(func() { a.openToolTerminal("") })
			}
			// The shell menu lists this computer's programs; a remote workspace's terminal runs
			// the host's login shell.
			if a.project == nil || a.project.remote == nil {
				a.shellMenuButton()
			}
		})
		ui.Spacer()
	})
}

// terminalToolBody declares the body of the Terminal tool window: the selected terminal's
// control, or the message that says every terminal was moved to the editor.
//
// A Terminal tool window that is open with no terminal anywhere gets one: the user closed the
// last tab, hid the window and showed it again, or a failed start left it empty.
func (a *App) terminalToolBody(p *project) {
	u := &a.term
	set := &p.terms
	place := u.tool
	if place == nil {
		return
	}
	t := set.selected(toolGroup)
	body := ui.Column().Fill().Background(a.colors.Editor).Draw(place.bodyHook)
	switch {
	case t != nil:
		body.Children(func() { a.terminalView(t) })
	case len(set.list) > 0:
		body.Items(ui.Center).PadX(shellContentPad).Children(func() {
			ui.Paragraph(a.text.Terminal.NoTerminals, 3).Grow(1).TextCenter().Color(a.colors.Subtle)
		})
	case !u.autoFailed:
		ui.After(func() {
			if t := a.newTerminal(p, ""); t != nil {
				a.focusTerminal(t.id)
			} else {
				a.term.autoFailed = true
			}
		})
	}
}

// onShortcut handles chords left by the focused control and the page's windowShortcuts.
// It forwards shell input and editor commands to the view that owns the keyboard.
func (a *App) onShortcut(event gfx.KeyEvent) gfx.EventResult {
	if !event.Release {
		a.followKeyboardView(event.Target)
	}
	if result, handled := a.diffShortcut(event); handled {
		return result
	}
	if result, handled := a.gitMergeShortcut(event); handled {
		return result
	}
	if !event.Release {
		if result := a.pluginSemanticsShortcut(event); result.Handled {
			return result
		}
	}
	if t := a.focusedTerminal(event.Target); t != nil {
		if result, handled := t.Shortcut(event); handled {
			return result
		}
	}
	if result := a.lineEditShortcut(event); result.Handled {
		return result
	}
	if result, handled := a.sourcePreviewShortcut(event); handled {
		return result
	}
	if v := a.focusedDocument(event.Target); v != nil {
		if result, handled := v.Shortcut(event); handled {
			return result
		}
	}
	return gfx.EventResult{}
}

// onKey is the window's base handler of keys: what a Page leaves to it. That is the arrow keys
// of a splitter that has the keyboard, which a Page does not route to the splitter, and the
// keys of the dialogs that move a selection of their own while a field has the keyboard.
func (a *App) onKey(event gfx.KeyEvent) gfx.EventResult {
	a.clearGitGutterDismissed()
	// A language popup closes on Escape and takes the arrows whatever has the keyboard, and a
	// Search Everywhere that is open takes its arrows and Enter from its query field.
	defer a.pluginSemanticsCaretSync()
	if result := a.pluginSemanticsKey(event); result.Handled {
		return result
	}
	if a.project != nil && a.everywhereView.open {
		if result := a.everywhereKey(a.project, event); result.Handled {
			return result
		}
	}
	if p := a.project; p != nil && p.remote != nil && p.remote.hostFiles.open {
		if result := a.remoteHostFilesKey(p, event); result.Handled {
			return result
		}
	}
	if event.Release {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		if a.closeEditorFindOnEscape(event.Target) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if a.closeOutputFindOnEscape(event.Target) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	// Only the focused Build options viewport owns scrolling keys. Its fields keep their own navigation.
	if p := a.project; p != nil && p.build.options.open && !event.Target.IsZero() && event.Target == p.build.options.scrollID && event.Modifiers == 0 {
		return a.root.View.ScrollState(event.Target).Key(event, 0)
	}
	if r := a.splitterKey(event); r.Handled {
		return r
	}
	return gfx.EventResult{}
}

// splitterKey gives a key press to the splitters of the workbench that the last paint
// declared; only the one that has the keyboard focus acts on it, and the size it chose is
// remembered at once.
func (a *App) splitterKey(event gfx.KeyEvent) gfx.EventResult {
	r := a.routeSplitterKey(event)
	if r.Handled {
		a.layoutMemory.keyed = true
	}
	return r
}

func (a *App) routeSplitterKey(event gfx.KeyEvent) gfx.EventResult {
	if r := a.layout.key(event); r.Handled {
		return r
	}
	if r := a.commitView.splitKey(event); r.Handled {
		return r
	}
	if r := a.worktreeView.commit.splitKey(event); r.Handled {
		return r
	}
	if r := a.logView.splitKey(event); r.Handled {
		return r
	}
	if r := a.agentsView.agentTabSplitKey(event); r.Handled {
		return r
	}
	if p := a.project; p != nil {
		for _, view := range p.vcs.views {
			if r := view.commit.splitKey(event); r.Handled {
				return r
			}
		}
	}
	if p := a.project; p != nil && p.terms.layout != nil {
		if r := p.terms.layout.key(event); r.Handled {
			return r
		}
	}
	if p := a.project; p != nil {
		if r := p.panels.debugSplit.Key(event); r.Handled {
			return r
		}
		if r := p.panels.runSplit.Key(event); r.Handled {
			return r
		}
	}
	return gfx.EventResult{}
}

// key gives a key press to the splitters of a split tree; only the one that has the
// keyboard focus acts on it.
func (n *splitNode) key(event gfx.KeyEvent) gfx.EventResult {
	if n == nil || n.leaf() {
		return gfx.EventResult{}
	}
	if r := n.state.Key(event); r.Handled {
		return r
	}
	if r := n.first.key(event); r.Handled {
		return r
	}
	return n.second.key(event)
}

// onScroll is the window's base handler of the wheel: any turn over a strip of tabs that does
// not fit scrolls the strip, and a sideways swipe over the project tree scrolls the tree, which
// Viva's Tree does not do itself.
func (a *App) onScroll(event gfx.ScrollEvent) gfx.EventResult {
	if p := a.project; p != nil {
		if result := a.term.stripWheel(event); result.Handled {
			return result
		}
		return p.tree.wheel(event)
	}
	return gfx.EventResult{}
}

// verticalWheel adjusts a wheel turn for the lists and the trees of the page: Viva's List
// scrolls sideways by any horizontal part of a swipe, so one that is mostly vertical loses
// its horizontal part, as the lists of the tool windows always did. The editor and the
// terminals are given the wheel as it came.
func verticalWheel(event *gfx.ScrollEvent) {
	if event.Modifiers&gfx.ModifierShift == 0 && max(event.DeltaX, -event.DeltaX) < max(event.DeltaY, -event.DeltaY) {
		event.DeltaX = 0
	}
}

// onPointer is the window's base handler of the pointer: a pointer that leaves the window
// closes the hover popup of the editor, which no control sees leave.
func (a *App) onPointer(event gfx.PointerEvent) gfx.EventResult {
	if event.Kind == gfx.PointerExit {
		a.semantics.inlayHover = inlayHintHoverState{}
		a.clearHoveredLink()
		a.leaveSemanticHover()
	}
	return gfx.EventResult{}
}
