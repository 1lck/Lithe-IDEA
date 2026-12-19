package workbench

import (
	"runtime"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appicon"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowcontrols"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// The window is one Page. Its function declares the welcome screen while no project is open,
// and with a project the title bar over the stripes and the main column over the status bar
// (chrome_view.go, shell_view.go, editor_view.go), with every dialog, popup and toast the
// window can show declared after them, so they lie over the workbench. A tool window's
// contents are components (the log, the commit area, the tree, the Run, Tests and Debug views
// and the rest), and the editor and the terminals are Controls that paint themselves and take
// their input through Handlers. There is no window-level routing of pointer, wheel or typing:
// the page routes them. What remains of the Config's callbacks are the two that Viva leaves to
// the window (see Config).

// Config is the window's configuration: the configuration of the workbench of each project tab,
// with the callbacks that act on what the window shows given to the tab shown
// (window_sessions.go).
func (a *App) Config() app.Config {
	return a.sessions.config()
}

// sessionConfig is the configuration of this workbench's page, as if it had the window alone.
func (a *App) sessionConfig() app.Config {
	a.subscribeSettings()
	opening := openingWindowGeometry(a.settings)
	base := app.Config{
		Title:          systemTitle(a.windowTitle()),
		Icon:           appicon.Window(),
		Width:          opening.width,
		Height:         opening.height,
		MinWidth:       minWindowWidth,
		MinHeight:      minWindowHeight,
		Maximized:      opening.maximized,
		WindowMode:     app.WindowCustomTitlebar,
		TitlebarHeight: titleBarHeight,
		ClearColor:     a.startupBackground(),
		WindowControls: func() app.WindowControlsStyle { return windowcontrols.Style(a.colors.Text, a.text) },
		Tree:           &tree,
		Invalidator:    a.invalidator.invalidator,
		OnWake:         a.drain,
		OnCloseRequest: func(allow func()) { a.requestCloseProject(allow) },
		OnClosed:       a.closed,
		// A fullscreen window has no system buttons to keep clear of.
		OnFullscreen: func(fullscreen bool) { a.fullscreen = fullscreen },
		// A Page routes control and splitter keys and declared shortcuts, while the window handles
		// dialog navigation and the chords a terminal or an editor takes (Control-C, copy, paste).
		OnKey:      a.onKey,
		OnShortcut: a.onShortcut,
		// Shift pressed twice opens Search Everywhere (search_everywhere_gesture.go).
		OnModifierTap: a.onModifierTap,
		OnScroll:      a.onScroll,
		OnPointer:     a.onPointer,
		// Switching to another window saves the changed files (document_autosave.go).
		OnFocusLost: a.onFocusLost,
		// Files dropped on the welcome page open a folder; on a terminal they become paths.
		OnFileDrop: a.fileDrop,
		// Plugin web tool windows show their pages in views of the system's web engine.
		Web: &a.sessions.web,
	}
	// The window opens where the user left the last one; one opened beside a window already
	// open is placed by the system instead, not over it.
	if !a.newWindow {
		base.Origin = opening.point()
	}
	background := a.colors.Chrome
	declared := false
	a.root = ui.NewPage(ui.PageConfig{
		View: func() {
			declared = true
			a.beginDeclaration()
			a.page()
		},
		Tree: &tree, Root: "workbench",
		Theme: &a.theme, Background: &background, Invalidator: a.invalidator.invalidator,
		// One scrollbar geometry for the whole window: every list, tree and area of the
		// page inherits it, so the project tree and the Git log measure their bars alike.
		BarStyle: uistyle.Bars,
		// Text cut short with an ellipsis shows its whole value when the pointer rests on it;
		// each region opens the tooltip toward the content beside it (shell_view.go).
		EllipsisTooltips: true,
	})
	config := desktop.Configure(a.root, base)
	// Composer acceptance precedes the page's textarea navigation. The native
	// text service still owns composition and all ordinary editing commands.
	pageKey, pageShortcut, pageText := config.OnKey, config.OnShortcut, config.TextInput
	config.OnKey = func(event gfx.KeyEvent) gfx.EventResult {
		if result := a.agentComposerKey(event); result.Handled {
			return result
		}
		watch, tracked := a.splitterBeforeKey(event)
		result := pageKey(event)
		if result.Handled && tracked {
			a.splitterAfterKey(watch)
		}
		// Viva stops Control key dispatch at the Control handler even when it returns Handled: false;
		// allow an unhandled Escape from a console textview (with no selection) to close its find bar.
		if !result.Handled && !event.Release && event.Key == gfx.KeyEscape && event.Modifiers == 0 {
			if a.closeOutputFindOnEscape(event.Target) {
				result.Handled, result.Repaint = true, true
			}
		}
		return result
	}
	config.OnShortcut = func(event gfx.KeyEvent) gfx.EventResult {
		if result := a.agentComposerKey(event); result.Handled {
			return result
		}
		return pageShortcut(event)
	}
	config.TextInput = func(context app.TextInputContext) *app.TextInput {
		input := pageText(context)
		if conversation := a.agentComposerConversation(context.ID); conversation != nil {
			return a.composerInput(conversation, input)
		}
		return input
	}
	// An open pointer hover follows the pointer over the whole window, before the element under
	// it does, so the pointer resting on the popup keeps it open (pluginsemantics_hover.go).
	pointer := config.OnPointer
	config.OnPointer = func(event gfx.PointerEvent) gfx.EventResult {
		if event.Kind == gfx.PointerUp || event.Kind == gfx.PointerMove {
			a.clearGitGutterDismissed()
		}
		resumeName := false
		if event.Kind == gfx.PointerMove && a.sidebarPreview.scrolled {
			a.sidebarPreview.scrolled = false
			resumeName = true
		}
		a.hoverTrackPointer(event)
		a.trackEditorActionHover(event)
		cleared := a.trackLinkHoverPointer(event)
		result := pointer(event)
		result.Repaint = result.Repaint || cleared || resumeName
		return result
	}
	wheel := config.OnScroll
	config.OnScroll = func(event gfx.ScrollEvent) gfx.EventResult {
		if a.focusedDocument(event.Target) == nil && a.focusedTerminal(event.Target) == nil {
			verticalWheel(&event)
		}
		result := wheel(event)
		if !a.sidebarPreview.scrolled && pointInRect(a.sidebarPreview.active, event.X, event.Y) {
			a.sidebarPreview.scrolled = true
			result.Repaint = true
		}
		return result
	}
	paint := config.Paint
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		declared = false
		a.preparePaint()
		// The page fills the window with the look of this paint's chrome. Behind a background
		// image the fill is the veil over it, the ground at the strength's opacity, and the image
		// is drawn under everything the page paints (workbench_background.go).
		background = a.colors.Chrome
		if a.backdropShown() {
			background = a.colors.Ground.WithAlpha(a.backdropOpacity())
			a.paintBackdrop(canvas, size)
		}
		paint(canvas, size)
		if declared {
			a.endPaint()
		}
	}
	return a.operating(config)
}

// preparePaint settles the look of the paint about to run and clears finished pointer drags.
func (a *App) preparePaint() {
	a.wakeForEarlyResults()
	a.applyLook(a.settings.Theme)
	a.rememberWindowBackground(a.colors.Ground)
	a.publishSharedText()
	a.shared.dark.Store(a.colors.Dark)
	if a.clone.open || a.newProject.open {
		// The original centered clone panel opens without a fade. The rest of the window is
		// blocked by its modal while this theme is used.
		a.theme.Transition.Duration = 0
	}
	a.endDrags()
}

// beginDeclaration forgets what the last declaration recorded before a fresh page declaration.
func (a *App) beginDeclaration() {
	a.logView.arrowTips.beginFrame()
	a.logView.graphHover.active = false
	a.logView.refsDrawn = false
	a.chrome.beginFrame()
	a.beginTerminalFrame()
}

// endPaint settles what the paint declared.
func (a *App) endPaint() {
	a.finishFileGitMenuPaint()
	a.finishFileVcsMenuPaint()
	a.logView.arrowTips.endFrame()
	a.logView.arrowPainters.endFrame()
	if !a.logView.refsDrawn && (a.logView.refKey.project != nil || a.logView.refItems != nil) {
		a.logView.releaseRefRows()
	}
	if !a.logView.graphHover.active {
		a.logView.graphHover.chain = 0
		a.logView.pressedGraphArrow = logGraphArrowPress{}
	}
	a.endTerminalFrame()
	a.treeApps.endFrame()
	a.endPluginPageFrame()
	a.endPreviewFrame()
	a.endPluginViews()
	a.endAgentHistoryFrame()
	a.endAgentRecordFrame()
	a.endAgentChatFrame()
	a.endGitHubMarkdownFrame()
}

// page declares the window: one stack, so what is declared after the workbench lies over it
// and an overlay that hangs off a point of the window is placed against the whole window.
func (a *App) page() {
	a.syncWindowTitle()
	ui.Stack().Fill().Children(func() {
		if a.documentOnly {
			a.standaloneWorkbench()
		} else if a.project == nil {
			a.welcomePanel()
		} else {
			a.workbench()
		}
		a.windowShortcuts()
		a.noteEditorFocus(ui.Canvas().Focused())
		// Declaration order alone cannot put app popups over native web views,
		// which own the content layer. Viva also uses this band for native masks
		// and pointer routing; its menus and dialogs stay above it.
		// Overlay defaults to a column layout, so stack the overlay layers at (0, 0)
		// to keep sibling popups (lightbulb, completion, hover) from pushing each other down.
		ui.Part("workbench-overlays")
		ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.PageBounds()}).Children(func() {
			ui.Stack().Fill().Children(func() {
				a.overlays()
			})
		})
		a.overlay.trappedFocus = !ui.Canvas().TrappedFocusScope().IsZero()
		ui.Toasts(&a.overlay.toaster)
		a.notificationActed()
	})
}

// workbench declares the window of an open project: the title bar over the stripes and the
// main column, over the status bar.
func (a *App) workbench() {
	if a.project.standalone {
		a.standaloneWorkbench()
		return
	}
	// A copy: a click on a stripe button changes a.chrome while this paint is still being
	// declared, and the panels must be declared for the same tool windows the sizes were
	// worked out for.
	open := a.chrome.open
	a.layout.capture()
	a.syncShellLayout()
	// The strip of project tabs, when the window has several projects, takes its height from
	// the main column.
	a.layout.insetH = titleBarHeight + statusBarHeight + a.sessions.stripHeight()
	// Use the inbox's compact default without changing the shared splitter preference.
	left := a.layout.left
	github := catalogIndex[itemGitHub]
	if _, saved := a.layoutMemory.size(layoutShellLeft); !saved && left == shellLeftDefault && a.pullRequests.inbox.open &&
		(open[slotLeftTop] == github || open[slotLeftBottom] == github) {
		left = 352
	}
	if a.toolStripesShown() {
		a.layout.insetW = 2 * stripeWidth
	} else {
		a.layout.insetW = 0
	}
	plan := a.layout.arrangeWithLeft(ui.PageBounds(), open, left)
	// The hide button is only noted while the paint is declared and acted on at its end, so
	// the stripes and the status bar are declared with the same state as the panels.
	hidden := slotCount
	ui.Part("workbench")
	ui.Column().Fill().Draw(func(d *ui.DrawContext) {
		// Draw before the children: absolute children are painted above the islands.
		a.paintProjectGradient(d.Canvas, d.Rect)
	}).
		HitWith(ui.ID(), a.text.App.Name, gfx.HitOptions{SkipFocus: true}).
		DropTarget(&a.dnd.tool, a.toolAccept, a.toolDrop).
		DropTarget(&a.dnd.tab, a.tabAccept, a.tabDrop).
		DropTarget(&a.dnd.run, a.runDragAccept, a.runDragDrop).
		Children(func() {

			a.titleBar()
			ui.Row().Fill().Children(func() {
				if a.toolStripesShown() {
					a.stripe(true)
				}
				ui.Column().Fill().Children(func() {
					a.projectTabs()
					a.shellMain(plan, open, &hidden)
				})
				if a.toolStripesShown() {
					a.stripe(false)
				}
			})
			a.statusBar()
			a.dragLayer()
		})
	if hidden != slotCount {
		ui.After(func() { a.hidePanel(hidden) })
	}
}

// windowShortcuts declares the window's own chords: every action of the shortcut catalog
// on its effective keys (shortcuts.Catalog with the user's changes), which run the same
// command Find Action runs. Go to Line and the inline edit only act where they apply:
// Go to Line not in a terminal, and outside macOS only in an editor; the inline edit only
// in an editor. Close Tab closes the focused terminal's tab, else the editor group's.
//
// A mouse chord (a modifier with the middle or a side button) acts wherever the press lands,
// so the editor actions and Back and Forward, whose keys belong to the focused editor, take
// their mouse chords here: the editor actions act at the caret of the editor group's selected
// file, as Find Action runs them. The plain side buttons are the built-in Back and Forward,
// which the keymap does not bind.
func (a *App) windowShortcuts() {
	fired := ""
	enabledDebug := a.debugShortcutActions(a.project)
	for _, action := range shortcuts.All() {
		if action.ID == shortcuts.OpenSelected {
			continue // The project tree and the search results bind it on their own elements.
		}
		// The keys of these belong to the control that has focus; their mouse chords act here.
		mouseOnly := shortcuts.IsEditorAction(action.ID) || action.ID == shortcuts.NavigateBack || action.ID == shortcuts.NavigateForward
		if shortcuts.IsDebugControl(action.ID) && (!slices.Contains(enabledDebug, action.ID) || a.focusedTerminal(ui.Canvas().Focused()) != nil) {
			continue
		}
		for _, chord := range a.settings.Keymap.Effective(action) {
			if mouseOnly && !chord.IsMouse() {
				continue
			}
			if a.shortcutApplies(action.ID) && !a.vimOwnsChord(chord.Modifiers, chord.Name()) && ui.Shortcut(chord.Modifiers, chord.Name()) {
				fired = action.ID
			}
		}
	}
	if a.project != nil {
		if ui.Shortcut(0, builtinBackButton) {
			fired = shortcuts.NavigateBack
		}
		if ui.Shortcut(0, builtinForwardButton) {
			fired = shortcuts.NavigateForward
		}
	}
	if fired == "" {
		return
	}
	focused := ui.Canvas().Focused()
	view, term := a.focusedDocument(focused), a.focusedTerminalTab(focused)
	ui.After(func() { a.runShortcut(fired, view, term) })
}

// The mouse buttons of the built-in gestures, as Viva names them. Alone they are reserved: the
// keymap binds them only with a modifier (shortcuts.ReservedMouse).
const (
	builtinBackButton    = "mouse_back"
	builtinForwardButton = "mouse_forward"
	builtinMiddleButton  = "mouse_middle"
)

// elementShortcut reports whether one of the catalog action's effective chords was pressed while
// the focus is on or in element: the action works on what that element selected, so the user's
// keys for it act only there.
func (a *App) elementShortcut(element ui.Box, id string) bool {
	action, ok := shortcuts.Find(id)
	if !ok {
		return false
	}
	pressed := false
	for _, chord := range a.settings.Keymap.Effective(action) {
		if element.Shortcut(chord.Modifiers, chord.Name()) {
			pressed = true
		}
	}
	return pressed
}

// shortcutApplies reports whether the action's chord acts where the focus is now.
func (a *App) shortcutApplies(id string) bool {
	focused := ui.Canvas().Focused()
	switch id {
	case shortcuts.StartOrContinue:
		return a.project != nil && !a.project.standalone && a.focusedTerminal(focused) == nil
	case shortcuts.InlineEdit:
		return a.project != nil && !a.project.standalone && a.focusedDocument(focused) != nil
	case shortcuts.GoToLine:
		return a.project != nil && a.focusedTerminal(focused) == nil &&
			(runtime.GOOS == "darwin" || a.focusedDocument(focused) != nil)
	}
	return true
}

// runShortcut runs the action a chord was pressed for. view is the editor that had the
// focus, for the inline edit, and term the terminal that had it, whose tab Close Tab closes.
func (a *App) runShortcut(id string, view *editorview.View, term *terminal) {
	p := a.project
	switch id {
	case shortcuts.StartOrContinue:
		id = "debug.start"
		if p != nil && p.debug.activeSession() != nil {
			id = shortcuts.Continue
		}
	case shortcuts.CloseTab:
		if p != nil && term != nil && p.terms.find(term.id) == term {
			a.performed("command."+id, surfaceShortcut)
			a.closeTab(shownTab{term: term})
			return
		}
	case shortcuts.FindAction:
		if p != nil {
			a.performed("workspace.findAction.open", surfaceShortcut)
			a.openFindAction()
		}
		return
	case shortcuts.InlineEdit:
		if p != nil && !p.standalone && view != nil {
			a.requestInlineEdit(p, view)
		}
		return
	case shortcuts.GoToLine:
		if p != nil {
			a.openNavigation(p)
		}
		return
	case shortcuts.NavigateBack, shortcuts.NavigateForward:
		// Only the mouse reaches here, and it steps wherever it is pressed, not only in an editor.
		if p != nil {
			a.performed("command."+id, surfaceShortcut)
			a.stepNavigation(p, id == shortcuts.NavigateForward)
		}
		return
	}
	for _, command := range a.commands() {
		if command.id == id {
			if command.runnable() {
				a.startCommand(command, surfaceShortcut)
			}
			return
		}
	}
}

// overlays declares everything the window shows over the workbench: the dialogs, the search
// and navigation popups, the language popups, the plugin prompts, the import of an
// earlier client's plugin secrets, the Git dialogs, the New Project dialog, the Remote
// Development window and the questions Git or a remote connection's SSH client asks while it
// authenticates. Each dialog's
// state stays with its own file; the toasts are declared last, over all of them.
func (a *App) overlays() {
	a.scratchPopup()
	a.recentFilesPopup()
	a.cloneView()
	a.remoteView()
	if a.project != nil {
		a.everywherePopup()
		a.remoteHostFilesPopup()
		a.navigationPopup()
		a.semanticPopups()
		a.gitGutterPeekOverlay(a.project)
		a.gitBlameHoverOverlay(a.project)
	}
	a.credentialImportView()
	a.legacyImportView()
	if p := a.project; p != nil {
		a.drawBranchDialog(p)
		a.drawCompareBranchPicker(p)
		a.drawSyncDialog(p)
		a.drawWorktreeDialog(p)
		a.drawRunConfigDialog(p)
		a.drawRunConfigDelete(p)
		a.drawRunConfigTask(p)
		a.drawBeforeLaunchConfirmation(p)
		a.buildOptionsDialog(p)
		a.drawStartupSweep()
		a.drawProjectReplace(p)
		a.drawLocalHistory(p)
		a.drawLocalHistoryCreate(p)
		a.agentHistoryRemovalDialog(p)
		a.drawCommitReviews(p)
		a.inlineEditView(p)
		a.reviewOverlays(p)
		// The tree's dialogs sit here rather than in the Project tool window, since the Git
		// review opens Delete too, when the Project window may be closed.
		a.treePromptDialog(p)
		a.treeRemovalDialog(p)
	}
	a.newProjectModal()
	// The update dialog shows on the welcome screen as on a project, over whatever is open.
	a.updateDialog()
	// A workbench or plugin question (such as confirming termination of running programs on
	// restart, remote close, or unsaved documents) blocks the operation that asked it, which may
	// have any dialog open (including the update dialog), so it shows over all of them.
	a.pluginPromptView()
	// A Git question holds up the operation that asked it, which may have any dialog open, so
	// it shows over all of them.
	a.gitAuthDialog()
}

// dragLayer declares what a drag in progress paints over the workbench: the zones and
// previews a dragged button or tab would land in, and its ghost. It paints without a hit, so
// it takes no input from what it lies over.
func (a *App) dragLayer() {
	if !a.dnd.tool.Dragging() && !a.dnd.tab.Dragging() && !a.dnd.run.Dragging() {
		return
	}
	ui.Row().Absolute().Left(0).Top(0).Fill().Draw(func(d *ui.DrawContext) {
		a.paintDrag(d.Canvas)
		a.paintTabDrag(d.Canvas)
		a.paintRunDrag(d.Canvas)
	})
}
