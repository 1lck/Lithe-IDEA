package workbench

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/ui"
)

// The command catalog is every workbench action a user can run by name: the
// Actions tab of Search Everywhere (Find Action) lists it. Each command calls the
// same function its button, menu item or shortcut calls, so running it by name
// behaves exactly like those.

// toolCommandPrefix starts the id of the command that toggles a tool window; the item id
// follows it. A shortcut bound to that id opens or closes the window, and its label is shown
// beside the window's name in the hidden tool windows list.
const toolCommandPrefix = "tool."

// command is one action of the catalog.
type command struct {
	id    string
	title string
	// group is the area the action belongs to, shown beside its title.
	group string
	// shortcut is the chord shown beside the title, when the action has one.
	shortcut string
	// enabled is false for an action that cannot run now; it is listed greyed.
	enabled bool
	// run is the action. startCommand records it as command.<id> before running it.
	run func()
	// runFrom, set instead of run, is an action that records the user action itself, such as
	// opening Settings: it is handed the surface the command was started from, so the action
	// is recorded once, under its own id and with the right surface.
	runFrom func(actionSurface)
}

// runnable reports whether the command is listed enabled and has an action.
func (c command) runnable() bool {
	return c.enabled && (c.run != nil || c.runFrom != nil)
}

// startCommand runs c, started from surface, and records it once: a command with runFrom
// records itself, every other one is recorded as command.<id>.
func (a *App) startCommand(c command, surface actionSurface) {
	if c.runFrom != nil {
		c.runFrom(surface)
		return
	}
	a.performed("command."+c.id, surface)
	c.run()
}

// commands lists the actions available in the current window.
func (a *App) commands() []command {
	t := a.text.Commands
	p := a.project
	var list []command
	keys := a.settings.Keymap
	add := func(id, group, title, _ string, enabled bool, run func()) {
		list = append(list, command{id: id, group: group, title: title, shortcut: keys.Label(a.text, id), enabled: enabled, run: run})
	}
	// addFrom adds a command whose action records itself with the surface it is handed.
	addFrom := func(id, group, title string, enabled bool, run func(actionSurface)) {
		list = append(list, command{id: id, group: group, title: title, shortcut: keys.Label(a.text, id), enabled: enabled, runFrom: run})
	}

	addFrom("settings.open", t.GroupApp, t.Settings, true, a.openSettings)
	addFrom("plugins.open", t.GroupApp, t.Plugins, true, a.openPluginSettings)
	add("logs.open", t.GroupApp, t.Logs, "", true, a.openLogs)
	if a.aiWindow != nil {
		add("agents.manage", t.GroupApp, i18n.Shared(a.language(), "desktop.agents.manage"), "", true, func() { a.openAIWindow(aiwindow.PageLast) })
	}
	add("theme.system", t.GroupView, t.ThemeSystem, "", a.settings.Theme != themeSystem, func() { a.setTheme(themeSystem) })
	add("theme.light", t.GroupView, t.ThemeLight, "", a.settings.Theme != themeLight, func() { a.setTheme(themeLight) })
	add("theme.dark", t.GroupView, t.ThemeDark, "", a.settings.Theme != themeDark, func() { a.setTheme(themeDark) })
	add("window.fullscreen", t.GroupView, a.text.Keymap.ToggleFullscreen, "", a.window != nil, func() {
		if err := a.window.SetFullscreen(!a.window.Fullscreen()); err != nil {
			a.operationFailed("window_fullscreen", err)
			a.notifyError(a.text.Keymap.FullscreenFailed(err.Error()))
		}
	})
	add("language.en", t.GroupView, t.LanguageEnglish, "", a.settings.Language != "en", func() { a.setLanguage("en") })
	add("language.zh", t.GroupView, t.LanguageChinese, "", a.settings.Language != "zh-Hans", func() { a.setLanguage("zh-Hans") })
	add("editor.vimMode", t.GroupEditor, t.ToggleVim, "", true, func() { a.setVimMode(!a.settings.VimMode) })

	if a.documentOnly {
		add("document.open", t.GroupEditor, i18n.Shared(a.language(), "desktop.singleFile.openFile"), "", true, a.chooseStandaloneFile)
	}
	addFrom("project.open", t.GroupProject, t.OpenProject, true, a.chooseProject)
	addFrom("project.new", t.GroupProject, t.NewProject, true, a.openNewProject)
	addFrom("project.clone", t.GroupProject, t.Clone, true, a.openClone)
	if p == nil {
		return a.sessionCommands(sortCommands(list))
	}
	add("editor.newScratch", t.GroupEditor, a.text.Commands.NewScratch, "", true, func() { a.newScratch(p) })
	add("editor.scratchFiles", t.GroupEditor, a.text.Commands.ScratchFiles, "", true, a.openScratchList)
	add("editor.recentFiles", t.GroupEditor, a.text.Commands.RecentFiles, "", true, func() { a.openRecentFiles(false) })
	add("editor.recentEdits", t.GroupEditor, a.text.Commands.RecentEdits, "", true, func() { a.openRecentFiles(true) })
	add("project.close", t.GroupProject, t.CloseProject, "", true, a.closeProject)
	add("documents.saveAll", t.GroupProject, t.SaveAll, "", true, func() { a.saveProjectDocuments(p, func(bool) {}) })
	if d := p.selectedDocument(p.docs.group); d != nil && d.scratch {
		add("editor.saveAs", t.GroupEditor, a.text.Commands.SaveAs, "", !d.saving, func() { a.saveScratchAs(p, d) })
		add("editor.discardScratch", t.GroupEditor, i18n.Shared(a.language(), "desktop.drafts.discard"), "", !d.saving, func() { a.discardScratch(p, d) })
	}
	// The File menu closes the selected tab above its separator and Settings above it, as the
	// old Windows menu bar ordered them. The tab is the one the editor group shows, whether a
	// file, a Diff, a viewer or the LSP Logs tab, as its close button would close it.
	if tabs, current := a.groupTabs(p.docs.group); current != "" {
		if i := slices.IndexFunc(tabs, func(s shownTab) bool { return s.member() == current }); i >= 0 {
			tab := tabs[i]
			add("tab.close", t.GroupProject, a.text.Editor.CloseTab, "", true, func() { a.closeTab(tab) })
		}
	}
	// The Terminal menu runs the editor's selection as one command through the long-command
	// path, so a cmd.exe or PowerShell line over its limit runs from a one-off script instead
	// of being typed into a shell that would truncate it.
	if d := p.selectedDocument(p.docs.group); d != nil {
		if text := strings.TrimSpace(d.view.SelectedText()); text != "" {
			command := text
			add("terminal.runSelection", t.GroupTerminal, i18n.Shared(a.language(), "desktop.terminal.runSelection"), "", true, func() {
				if term := a.newTerminal(p, ""); term != nil {
					a.openToolWindow(itemTerminal)
					a.sendTerminalCommand(term, command)
				}
			})
		}
	}
	if d := p.selectedDocument(p.docs.group); browserPreviewable(d) {
		addFrom("editor.openInBrowser", t.GroupEditor, i18n.Shared(a.language(), "desktop.editorMenu.openInBrowser"), true, func(surface actionSurface) { a.openInBrowser(p, d, surface) })
	}
	if diff := p.selectedDiff(p.docs.group); diff != nil && diff.file != nil {
		addFrom("editor.find", t.GroupEditor, i18n.Shared(a.language(), "desktop.editorFind.find"), true, func(surface actionSurface) { a.openDiffFind(diff, surface) })
		addFrom("diff.jumpToSource", t.GroupGit, i18n.Shared(a.language(), "git.jumpToSource"), diff.canJumpToSource(p), func(surface actionSurface) { a.jumpToDiffSource(p, diff, surface) })
		list[len(list)-1].shortcut = keys.Label(a.text, shortcuts.OpenSelected)
	}
	// Code folding of the selected document.
	if d := p.selectedDocument(p.docs.group); d != nil {
		addFrom("editor.find", t.GroupEditor, i18n.Shared(a.language(), "desktop.editorFind.find"), true, func(surface actionSurface) { a.openEditorFind(false, surface) })
		addFrom("editor.replace", t.GroupEditor, i18n.Shared(a.language(), "desktop.editorFind.replace"), !d.virtual, func(surface actionSurface) { a.openEditorFind(true, surface) })
		add("editor.fold", t.GroupEditor, t.Fold, "", true, func() { a.foldCommand(d, func(v *editorview.View) { v.FoldAtCaret() }) })
		add("editor.unfold", t.GroupEditor, t.Unfold, "", true, func() { a.foldCommand(d, func(v *editorview.View) { v.UnfoldAtCaret() }) })
		add("editor.foldAll", t.GroupEditor, t.FoldAll, "", true, func() { a.foldCommand(d, (*editorview.View).FoldAll) })
		add("editor.unfoldAll", t.GroupEditor, t.UnfoldAll, "", true, func() { a.foldCommand(d, (*editorview.View).UnfoldAll) })
		hasDocs := d.view.DocBlockCount() > 0
		caretLine, _ := d.view.CaretUTF16()
		_, _, onDoc := d.view.DocBlockAtLine(caretLine)
		add("editor.toggleRenderedDocComment", t.GroupEditor, i18n.Shared(a.language(), "desktop.editor.toggleRenderedDocComment"), "", onDoc, func() { a.toggleDocCommentAtCaret(d) })
		add("editor.renderAllDocComments", t.GroupEditor, i18n.Shared(a.language(), "desktop.editor.renderAllDocComments"), "", hasDocs && d.view.CanRenderAllDocBlocks(), func() { a.setAllDocCommentsRendered(d, true) })
		add("editor.editAllDocComments", t.GroupEditor, i18n.Shared(a.language(), "desktop.editor.editAllDocComments"), "", hasDocs && d.view.RequestedDocBlockCount() > 0, func() { a.setAllDocCommentsRendered(d, false) })
	}
	// The carets of the selected document: occurrences and clones of the primary caret (multicaret.go).
	if d := p.selectedDocument(p.docs.group); d != nil {
		add("editor.addNextOccurrence", t.GroupEditor, t.AddNextOccurrence, "", true, func() { a.caretCommand(d, (*editorview.View).AddNextOccurrence) })
		add("editor.unselectOccurrence", t.GroupEditor, t.UnselectOccurrence, "", true, func() { a.caretCommand(d, (*editorview.View).UnselectOccurrence) })
		add("editor.selectAllOccurrences", t.GroupEditor, t.SelectAllOccurrences, "", true, func() { a.caretCommand(d, (*editorview.View).SelectAllOccurrences) })
		add("editor.cloneCaretAbove", t.GroupEditor, t.CloneCaretAbove, "", true, func() { a.caretCommand(d, (*editorview.View).CloneCaretAbove) })
		add("editor.cloneCaretBelow", t.GroupEditor, t.CloneCaretBelow, "", true, func() { a.caretCommand(d, (*editorview.View).CloneCaretBelow) })
	}
	// The change markers of the selected document: next and previous, in marker order.
	if d := p.selectedDocument(p.docs.group); d != nil && len(d.gutter.hunks) > 0 {
		add("git.gutter.next", t.GroupGit, t.GitNextChange, "", true, func() { a.gitGutterStep(d, 1) })
		add("git.gutter.previous", t.GroupGit, t.GitPreviousChange, "", true, func() { a.gitGutterStep(d, -1) })
	}
	// The plugin editor actions of the selected document, by name, as its menu runs them.
	if d := p.selectedDocument(p.docs.group); d != nil {
		for index := range d.actions {
			action := d.actions[index]
			add("editorAction."+strconv.Itoa(index), a.text.Commands.GroupEditor, action.Title, "", true, func() { a.runEditorAction(p, d, action, -1) })
		}
	}

	// Every tool window, plugin ones included, can be toggled by name.
	for index, it := range a.chrome.catalog {
		if !it.panel || !a.chrome.present(index) {
			continue
		}
		id := it.id
		add(toolCommandPrefix+id, t.GroupToolWindows, t.ToggleTool(it.label(a.text)), "", true, func() {
			if a.documentOnly && id == itemTerminal {
				a.toggleStandaloneTerminal()
				return
			}
			a.reduceChrome(core.ToggleChrome(id))
			if id == itemFind && a.chrome.isOpen(index) {
				a.searchView.focus = true
			}
		})
	}

	// A plugin command toggles its plugin's tool window, opens one of its windows of the
	// application or runs a plugin action; only commands offered in the palette.
	for _, command := range a.pluginCommands {
		if !pluginCommandOffered(command) {
			continue
		}
		if command.WindowID != "" {
			if declared := a.pluginWindow(command.PluginID, command.WindowID); declared != nil {
				window := *declared
				add(pluginCommandID(command), t.GroupToolWindows, command.Title, "", true, func() { a.openPluginWindow(window) })
			}
			continue
		}
		if command.ToolWindowID == "" {
			command := command
			add(pluginCommandID(command), t.GroupToolWindows, command.Title, "", true, func() { a.runPluginCommand(p, command.PluginID, command.ID) })
			continue
		}
		windowID := pluginItemPrefix + command.ToolWindowID
		index, ok := a.chrome.index[windowID]
		if !ok || !a.chrome.present(index) {
			continue
		}
		add(pluginCommandID(command), t.GroupToolWindows, command.Title, "", true, func() {
			a.reduceChrome(core.ToggleChrome(windowID))
		})
	}

	if d := p.selectedDocument(p.docs.group); d != nil && !d.virtual {
		if _, ok := a.kernel.(localHistoryKernel); ok && !p.standalone && p.remote == nil {
			path := d.path
			if _, inside := projectRelative(p.root, path); inside {
				add("localHistory.show", t.GroupProject, a.text.History.Show, "", true, func() { a.openLocalHistory(p, path) })
				add("localHistory.createEntry", t.GroupProject, a.text.History.CreateEntry, "", true, func() { a.openCreateLocalHistoryEntry(p, path) })
			}
		}
	}
	add("search.everywhere", t.GroupSearch, t.SearchEverywhere, "", true, func() { a.openEverywhere(p) })
	add("search.files", t.GroupSearch, t.FindInFiles, "", true, func() { a.openFindInFiles(p, false) })
	add("search.replace", t.GroupSearch, t.ReplaceInFiles, "", true, func() { a.openFindInFiles(p, true) })
	list = append(list, a.agentCommands(p)...)

	add("git.commit", t.GroupGit, t.Commit, "", true, a.openCommit)
	addFrom("git.commitPush", t.GroupGit, t.CommitAndPush, true, func(surface actionSurface) { a.commitPushOrOpen(p, surface) })
	add("git.branches", t.GroupGit, t.Branches, "", true, a.openBranches)
	add("git.pull", t.GroupGit, a.text.Sync.Pull.MenuItem, "", p.hasRepository(), func() { a.openPullDialog(p) })
	addFrom("git.push", t.GroupGit, t.Push, p.hasRepository(), func(surface actionSurface) { a.openPush(p, surface) })
	addFrom("git.fetch", t.GroupGit, t.Fetch, p.hasRepository(), func(surface actionSurface) { a.fetchAll(p, surface) })
	addFrom("git.manageRemotes", t.GroupGit, i18n.Shared(a.language(), "desktop.git.manageRemotes"), a.canManageRemotes(p), func(surface actionSurface) { a.openGitRemotes(p, surface) })
	addFrom("git.reflog", t.GroupGit, i18n.Shared(a.language(), "desktop.git.reflog"), a.canOpenGitReflog(p), func(surface actionSurface) { a.openGitReflog(p, surface) })
	addFrom("git.branchTracking", t.GroupGit, i18n.Shared(a.language(), "desktop.git.branchTracking"), a.canManageGitTracking(p), func(surface actionSurface) { a.openGitTracking(p, surface, "") })
	addFrom("git.updateBranch", t.GroupGit, t.UpdateBranch, currentUpdateBranchName(p) != "", func(surface actionSurface) { a.updateCurrentBranch(p, surface) })
	if d := p.selectedDocument(p.docs.group); d != nil && !d.virtual {
		addFrom("git.lineHistory", t.GroupGit, i18n.Shared(a.language(), "desktop.editorMenu.lineHistory"), p.git.isRepository(), func(surface actionSurface) { a.startLineHistory(p, d, surface) })
	}
	add("git.console", t.GroupGit, t.GitConsole, "", true, func() { a.showGitConsole("") })
	addFrom("git.patchExportWorkingTree", t.GroupGit, i18n.Shared(a.language(), "desktop.gitPatch.exportWorkingTree"), a.gitPatchExportable(p), func(surface actionSurface) {
		a.exportGitPatch(p, core.GitPatchExportRequest{Root: p.logRepositoryRoot(), Source: core.GitPatchWorkingTree}, surface)
	})
	addFrom("git.patchExportStaged", t.GroupGit, i18n.Shared(a.language(), "desktop.gitPatch.exportStaged"), a.gitPatchExportable(p), func(surface actionSurface) {
		a.exportGitPatch(p, core.GitPatchExportRequest{Root: p.logRepositoryRoot(), Source: core.GitPatchStaged}, surface)
	})
	addFrom("git.patchApply", t.GroupGit, i18n.Shared(a.language(), "desktop.gitPatch.applyMenu"), a.gitPatchAvailable(p), func(surface actionSurface) {
		a.chooseGitPatch(p, p.logRepositoryRoot(), surface)
	})

	add("run.selected", t.GroupRun, t.Run, "", true, func() { a.runSelectedBuildTask(p) })
	add("debug.start", t.GroupRun, t.Debug, "", true, func() { a.startDebug(p) })
	add("debug.toggleBreakpoint", t.GroupRun, t.ToggleBreakpoint, "", true, func() { a.toggleBreakpoint(p) })
	list = append(list, a.keymapCommands(p)...)

	add("terminal.new", t.GroupTerminal, t.NewTerminal, "", true, func() { a.openToolTerminal("") })
	terminalSize := a.terminalFontSize()
	add("terminal.zoomIn", t.GroupTerminal, i18n.Shared(a.language(), "desktop.terminal.zoomIn"), "", terminalSize < fontprefs.MaxSize, func() { a.zoomTerminal(1, false) })
	add("terminal.zoomOut", t.GroupTerminal, i18n.Shared(a.language(), "desktop.terminal.zoomOut"), "", terminalSize > fontprefs.MinSize, func() { a.zoomTerminal(-1, false) })
	add("terminal.zoomReset", t.GroupTerminal, i18n.Shared(a.language(), "desktop.terminal.zoomReset"), "", terminalSize != fontprefs.DefaultSize, func() { a.zoomTerminal(0, true) })
	return a.sessionCommands(sortCommands(list))
}

// sortCommands orders the catalog by group, then title, so the list reads the
// same each time.
func sortCommands(list []command) []command {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].group != list[j].group {
			return list[i].group < list[j].group
		}
		return list[i].title < list[j].title
	})
	return list
}

// matchCommands delegates action filtering to Core's search.actions rule and caches
// the match indices per (query, candidate texts) snapshot for the lifetime of the
// Search Everywhere popup so repaints avoid redundant Core calls and repeated failure logs.
// Matched commands are always projected from list so enabled state and closures stay fresh.
func (a *App) matchCommands(list []command, query string) []command {
	if a.kernel == nil {
		return nil
	}
	c := &a.everywhereView.actionCache
	if c.valid && c.query == query && commandsMatchCandidates(list, c.candidates) {
		if c.failed {
			return nil
		}
		return projectMatchedCommands(list, c.indices)
	}
	candidates := make([]core.ActionSearchCandidate, len(list))
	for i, cmd := range list {
		candidates[i] = core.ActionSearchCandidate{Texts: commandSearchTexts(cmd)}
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	indices, err := a.kernel.SearchActions(ctx, query, candidates)
	if err != nil {
		*c = actionMatchCache{
			valid:      true,
			query:      query,
			candidates: candidates,
			failed:     true,
		}
		a.backgroundFailed("action_search", err)
		return nil
	}
	*c = actionMatchCache{
		valid:      true,
		query:      query,
		candidates: candidates,
		indices:    indices,
	}
	return projectMatchedCommands(list, indices)
}

func commandSearchTexts(c command) []string {
	texts := make([]string, 0, 3)
	for _, text := range [3]string{c.title, c.group, c.id} {
		if text != "" {
			texts = append(texts, text)
		}
	}
	return texts
}

func commandsMatchCandidates(list []command, candidates []core.ActionSearchCandidate) bool {
	if len(list) != len(candidates) {
		return false
	}
	for i, cmd := range list {
		texts := candidates[i].Texts
		pos := 0
		for _, text := range [3]string{cmd.title, cmd.group, cmd.id} {
			if text == "" {
				continue
			}
			if pos >= len(texts) || texts[pos] != text {
				return false
			}
			pos++
		}
		if pos != len(texts) {
			return false
		}
	}
	return true
}

func projectMatchedCommands(list []command, indices []int) []command {
	out := make([]command, 0, len(indices))
	for _, idx := range indices {
		if idx >= 0 && idx < len(list) {
			out = append(out, list[idx])
		}
	}
	return out
}

// runCommand closes Search Everywhere and runs one action, started from surface: the Find
// Action list or the compact menu.
func (a *App) runCommand(c command, surface actionSurface) {
	if !c.runnable() {
		return
	}
	if p := a.project; p != nil {
		a.closeEverywhere(p)
	} else {
		a.everywhereView.open = false
		a.everywhereView.actionCache = actionMatchCache{}
	}
	a.startCommand(c, surface)
}

// openFindAction opens Search Everywhere on its Actions tab.
func (a *App) openFindAction() {
	if p := a.project; p != nil {
		a.openEverywhere(p)
	} else {
		a.everywhereView.actionCache = actionMatchCache{}
	}
	a.everywhereView.scope = everywhereScopeActions
	a.everywhereView.actionSelected = 0
}

// everywhereActions lists the matching actions in Search Everywhere: a click or
// Enter runs one, a greyed one cannot run now.
func (a *App) everywhereActions() {
	v := &a.everywhereView
	matches := a.matchCommands(a.commands(), v.actionQuery())
	v.actionCount = len(matches)
	if len(matches) == 0 {
		ui.Text(a.text.Commands.NoActions).Muted()
		return
	}
	v.actionSelected = min(max(v.actionSelected, 0), len(matches)-1)
	if v.actionSelected != v.actionList.Selected() {
		v.actionList.Select(v.actionSelected)
		v.actionList.ScrollIntoView(v.actionSelected)
	}
	v.actionList.Label = func(i int) string { return matches[i].title }
	run := -1
	ui.List(&v.actionList, len(matches), func(row ui.ListRow) {
		command := matches[row.Index]
		color := a.colors.Text
		if !command.enabled {
			color = a.colors.Subtle
		}
		row.Element.FillWidth().Height(everywhereFileHeight).Items(ui.Center).PadX(10).Gap(8).Children(func() {
			ui.Text(command.title).Grow(1).Shrink(1).MinWidth(0).FontSize(13).Color(color).Ellipsis()
			if command.shortcut != "" {
				ui.Text(command.shortcut).FontSize(12).Color(a.colors.Subtle).Shrink(0)
			}
			ui.Text(command.group).FontSize(12).Color(a.colors.Subtle).Shrink(0)
		})
		if row.Element.Clicked() {
			run = row.Index
		}
	}).Scrollbars().Label(a.text.Commands.FindAction).Grow(1).MinHeight(0)
	if v.actionList.Changed() {
		v.actionSelected = max(v.actionList.Selected(), 0)
	}
	if run >= 0 {
		command := matches[run]
		ui.After(func() { a.runCommand(command, surfacePalette) })
	}
}

// runSelectedAction runs the selected action on Enter in the query field.
func (a *App) runSelectedAction() {
	v := &a.everywhereView
	matches := a.matchCommands(a.commands(), v.actionQuery())
	if v.actionSelected >= 0 && v.actionSelected < len(matches) {
		a.runCommand(matches[v.actionSelected], surfacePalette)
	}
}

// caretCommand runs a caret command of the document's view and repaints it. The command reports whether it
// changed the carets; a command that changed nothing needs no repaint of its own.
func (a *App) caretCommand(d *document, action func(*editorview.View) bool) {
	if d == nil {
		return
	}
	action(d.view)
	a.invalidator.Invalidate()
}
