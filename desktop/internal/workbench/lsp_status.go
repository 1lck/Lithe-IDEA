package workbench

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The language server's state in the status bar, the menu that item opens, and the LSP Logs
// tab backed by Core's unified v2 diagnostic logs (lsp_logs.go).
//
// Core owns the session's lifecycle: stateChanged says starting, ready, failed or stopped, and
// engine log facts flow into logstore.Store through runner.SetLogFacts. This file shows the
// status bar menu and the LSP Logs tab view; it infers nothing from log text.
//
// As in the earlier macOS client, the status bar item opens a menu of the running servers:
// each one's log, restart and stop, the same for all of them, and the plugin page. The log is
// an ordinary tab of the editor area that the menu opens, or selects when the project already
// has it; it is selected, moved, split off and closed like an open file's tab. Its member in a
// tab group is lspLogMember, so a project has at most one; it shows one server at a time.

const (
	// lspLogMember is the member name of the LSP Logs tab in a tab group.
	lspLogMember = "lsp:log"
	// lspLogRowHeight is the height of one log line in the tab, lspLogFont the size of its
	// monospaced text, lspLogPadX the room on either side of a line and lspLogGap the room
	// between a line's level and its message.
	lspLogRowHeight = 20
	lspLogFont      = 12
	lspLogPadX      = 10
	lspLogGap       = 6
	// lspLogTab is how many spaces stand for a tab in a log line.
	lspLogTab = "    "
)

const pluginServerReadinessChanged = "pluginServerReadinessChanged"

// recordServerEvent keeps what one session state event says about the server, on the window thread.
func (a *App) recordServerEvent(server *pluginServer, event core.BackendEvent) {
	if server == nil || !a.isCurrentPluginServer(server.session.PluginID, server) {
		return
	}
	if event.Type == pluginServerReadinessChanged {
		var progress struct {
			Waiting *bool `json:"waiting"`
		}
		phase := server.phase()
		if json.Unmarshal(event.Result, &progress) == nil && progress.Waiting != nil &&
			(phase == lspReady || phase == lspPreparing) && server.preparingProject != *progress.Waiting {
			server.preparingProject = *progress.Waiting
			a.invalidator.Invalidate()
		}
		return
	}
	if event.Type == "stateChanged" && event.State != "" {
		server.preparingProject = false
		server.state = event.State
		state := event.State
		server.sharedState.Store(&state)
		a.invalidator.Invalidate()
	}
}

// lspStatusServer is the server the status bar item reads: the selected document's, or while
// the LSP Logs tab is selected the one it shows; nil when none.
func (a *App) lspStatusServer() *pluginServer {
	p := a.project
	if p == nil {
		return nil
	}
	server, _ := a.documentSyncServer(p.selectedDocument(p.docs.group))
	if server == nil && p.selectedLSPLog(p.docs.group) {
		server = lspLogServer(a.lspServers(), a.editor.lsp.plugin)
	}
	return server
}

// lspStatusFailedServer returns the failed language server for the selected
// document (or for the LSP Logs tab when it is selected), if any.
func (a *App) lspStatusFailedServer() *failedPluginServer {
	p := a.project
	if p == nil {
		return nil
	}
	if d := p.selectedDocument(p.docs.group); d != nil && d.languageID != "" {
		a.pluginServerMu.Lock()
		failed := a.pluginServerFailed[d.languageID]
		a.pluginServerMu.Unlock()
		if failed != nil && failed.project == p {
			return failed
		}
	}
	if p.selectedLSPLog(p.docs.group) {
		return lspFailedLogServer(a.lspFailedServers(), a.editor.lsp.plugin)
	}
	return nil
}

// lspStatusText is the status bar's reading for the server of lspStatusServer: its state, or
// the problems the servers reported. "" means no server serves the document.
func (a *App) lspStatusText() string {
	server := a.lspStatusServer()
	var preparation *pluginServerPreparation
	if server == nil {
		preparation = a.lspStatusPreparation()
		if text := a.lspPreparationStatusText(preparation); text != "" {
			return text
		}
	}
	if total := a.pluginProblemCount(); total > 0 {
		return a.text.Status.Problems(total)
	}
	if server != nil {
		return a.lspPhaseText(server)
	}
	if preparation != nil {
		return i18n.Shared(a.language(), "desktop.status.lspStarting")
	}
	if failed := a.lspStatusFailedServer(); failed != nil {
		if failed.untrusted {
			return i18n.Shared(a.language(), "desktop.status.lspSafeMode")
		}
		return i18n.Shared(a.language(), "desktop.status.lspFailed")
	}
	return ""
}

// lspPhase is what a server is doing, as the status bar and its menu say it.
type lspPhase uint8

const (
	lspStarting lspPhase = iota
	lspPreparing
	lspReady
	lspFailed
	lspStopped
)

// phase is the server's phase from the state Core last reported.
func (s *pluginServer) phase() lspPhase {
	switch {
	case s.state == "failed" || s.state == "error":
		return lspFailed
	case s.state == "stopped":
		return lspStopped
	case s.isReady():
		if s.preparingProject {
			return lspPreparing
		}
		return lspReady
	}
	return lspStarting
}

// lspPhaseText names the server's phase.
func (a *App) lspPhaseText(server *pluginServer) string {
	language := a.language()
	switch server.phase() {
	case lspPreparing:
		return i18n.Shared(language, "desktop.status.lspStarting")
	case lspReady:
		return i18n.Shared(language, "desktop.status.lspReady")
	case lspFailed:
		return i18n.Shared(language, "desktop.status.lspFailed")
	case lspStopped:
		return i18n.Shared(language, "desktop.status.lspStopped")
	}
	return i18n.Shared(language, "desktop.status.lspStarting")
}

// lspPhaseIcon marks the server's phase in the menu, whose icons take no color, by its shape.
func lspPhaseIcon(server *pluginServer) gfx.Icon {
	switch server.phase() {
	case lspReady:
		return icons.CircleCheck
	case lspFailed:
		return icons.CircleX
	case lspStopped:
		return icons.CircleSlash
	}
	return icons.LoaderCircle
}

// lspStatusColor is the color of the status bar item's dot: the success color for a ready
// server, the warning color while it starts, the danger color when it failed and subdued when
// it stopped, safe mode holds it back or no server serves the document.
func (a *App) lspStatusColor() gfx.Color {
	server := a.lspStatusServer()
	if server == nil {
		if a.lspStatusPreparation() != nil {
			return a.colors.Warning
		}
		if failed := a.lspStatusFailedServer(); failed != nil && !failed.untrusted {
			return a.theme.Danger
		}
		return a.colors.Subtle
	}
	switch server.phase() {
	case lspReady:
		return a.colors.Success
	case lspFailed:
		return a.theme.Danger
	case lspStopped:
		return a.colors.Subtle
	}
	return a.colors.Warning
}

func isActiveRuntimePreparationPhase(phase string) bool {
	switch phase {
	case "downloading", "verifying", "extracting", "repairing":
		return true
	default:
		return false
	}
}

func (a *App) lspPreparationStatusText(preparation *pluginServerPreparation) string {
	if preparation == nil {
		return ""
	}
	progress := preparation.progress.Load()
	if progress == nil || !isActiveRuntimePreparationPhase(progress.Phase) {
		return ""
	}
	return settingswindow.RuntimeProgressText(a.language(), *progress)
}

func (a *App) openLSPStatusMenu(surface actionSurface) {
	if a.project == nil {
		return
	}
	a.performed("lsp.statusMenu.open", surface)
	a.editor.lsp.menu = true
	a.invalidator.Invalidate()
}

func (a *App) lspStatusPreparation() *pluginServerPreparation {
	p := a.project
	if p == nil {
		return nil
	}
	if d := p.selectedDocument(p.docs.group); d != nil {
		a.pluginServerMu.Lock()
		preparation := a.pluginServerPreparations[d.languageID]
		a.pluginServerMu.Unlock()
		if preparation != nil && preparation.project == p {
			return preparation
		}
	}
	if a.lspStatusFailedServer() != nil {
		return nil
	}
	a.pluginServerMu.Lock()
	var activeLanguages []string
	for languageID, preparation := range a.pluginServerPreparations {
		if preparation == nil || preparation.project != p {
			continue
		}
		if progress := preparation.progress.Load(); progress != nil && isActiveRuntimePreparationPhase(progress.Phase) {
			activeLanguages = append(activeLanguages, languageID)
		}
	}
	if len(activeLanguages) == 0 {
		a.pluginServerMu.Unlock()
		return nil
	}
	sort.Strings(activeLanguages)
	preparation := a.pluginServerPreparations[activeLanguages[0]]
	a.pluginServerMu.Unlock()
	return preparation
}

type lspPreparation struct {
	languageID string
	attempt    *pluginServerPreparation
}

func (a *App) lspPreparations() []lspPreparation {
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	var preparations []lspPreparation
	for languageID, attempt := range a.pluginServerPreparations {
		if attempt.project == a.project {
			preparations = append(preparations, lspPreparation{languageID, attempt})
		}
	}
	sort.Slice(preparations, func(i, j int) bool { return preparations[i].languageID < preparations[j].languageID })
	return preparations
}

// lspServers lists the language servers the window runs, by plugin.
func (a *App) lspServers() []*pluginServer {
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	servers := make([]*pluginServer, 0, len(a.pluginServers))
	for _, server := range a.pluginServers {
		if server != nil && server.session != nil {
			servers = append(servers, server)
		}
	}
	sort.Slice(servers, func(i, j int) bool { return servers[i].session.PluginID < servers[j].session.PluginID })
	return servers
}

// lspFailedServers lists the failed language servers in the open project that
// do not currently have a running server, deduplicated by display ID.
func (a *App) lspFailedServers() []*failedPluginServer {
	p := a.project
	if p == nil {
		return nil
	}
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	seen := make(map[string]bool)
	var failed []*failedPluginServer
	for _, entry := range a.pluginServerFailed {
		if entry == nil || entry.project != p {
			continue
		}
		if entry.pluginID != "" && a.pluginServers[entry.pluginID] != nil {
			continue
		}
		id := entry.displayID()
		if seen[id] {
			continue
		}
		seen[id] = true
		failed = append(failed, entry)
	}
	sort.Slice(failed, func(i, j int) bool { return failed[i].displayID() < failed[j].displayID() })
	return failed
}

func lspFailedLogServer(servers []*failedPluginServer, plugin string) *failedPluginServer {
	for _, server := range servers {
		if server.displayID() == plugin {
			return server
		}
	}
	if len(servers) > 0 {
		return servers[0]
	}
	return nil
}

// lspLogServer is the server of servers the LSP Logs tab shows: the one whose plugin is
// plugin, else the first; nil while none runs.
func lspLogServer(servers []*pluginServer, plugin string) *pluginServer {
	for _, server := range servers {
		if server.session.PluginID == plugin {
			return server
		}
	}
	if len(servers) > 0 {
		return servers[0]
	}
	return nil
}

// lspStatusMenu declares the menu the status bar's language server item opens, over the item:
// each running server with its state and version, whose submenu opens its log, restarts it or
// stops it; then the log of the server the item reads, restarting or stopping every server,
// and the plugin page, where language server plugins are installed and set up.
func (a *App) lspStatusMenu(anchor ui.Box) {
	v := &a.editor.lsp
	if !v.menu {
		return
	}
	p := a.project
	if p == nil {
		v.menu = false
		return
	}
	language := a.language()
	viewLogs := i18n.Shared(language, "native.inline.viewLogs")
	servers := a.lspServers()
	failed := a.lspFailedServers()
	preparations := a.lspPreparations()
	failedText := i18n.Shared(language, "desktop.status.lspFailed")
	ui.Menu(anchor, &v.menu, func(menu *ui.MenuItems) {
		menu.Above()
		menu.WidthRange(240, 380)
		menu.Label(i18n.Shared(language, "native.languageServices"))
		if len(servers) == 0 && len(failed) == 0 && len(preparations) == 0 {
			menu.Item(i18n.Shared(language, "native.noRegisteredLanguageServers")).Disabled(true)
		}
		for _, preparation := range preparations {
			description := i18n.Shared(language, "desktop.status.lspStarting")
			if progress := preparation.attempt.progress.Load(); progress != nil && progress.Phase != "ready" {
				description = settingswindow.RuntimeProgressText(language, *progress)
			}
			menu.Sub(preparation.languageID, func(sub *ui.MenuItems) {
				if sub.Item(i18n.Shared(language, "desktop.marketplace.cancel")).Icon(icons.Square).Clicked() {
					attempt := preparation.attempt
					ui.After(func() {
						attempt.stop()
						a.dismissRuntimePreparationNotice(attempt)
					})
				}
			}).Icon(icons.LoaderCircle).Description(description)
		}
		for _, server := range servers {
			id := server.session.PluginID
			description := a.lspPhaseText(server)
			if version := server.session.Version; version != "" {
				description += " · " + version
			}
			name := id
			if server.session.Version == "" && server.session.PluginName != "" {
				name = server.session.PluginName
			}
			if server.session.Script != "" {
				description += " · " + server.session.Script
			}
			menu.Sub(name, func(sub *ui.MenuItems) {
				if sub.Item(viewLogs).Icon(icons.FileText).Clicked() {
					ui.After(func() { a.showLSPLog(p, id) })
				}
				if sub.Item(i18n.Shared(language, "desktop.lsp.restartServer")).Icon(icons.RefreshCw).Clicked() {
					ui.After(func() {
						a.performed("lsp.server.restart", surfaceMenu)
						a.restartLSPServer(server)
					})
				}
				if sub.Item(i18n.Shared(language, "desktop.lsp.stopServer")).Icon(icons.Square).Clicked() {
					ui.After(func() {
						a.performed("lsp.server.stop", surfaceMenu)
						a.stopPluginServer(id)
					})
				}
			}).Icon(lspPhaseIcon(server)).Description(description)
		}
		for _, entry := range failed {
			id := entry.displayID()
			langID := entry.languageID
			description, icon := failedText, icons.CircleX
			if entry.untrusted {
				description, icon = i18n.Shared(language, "desktop.status.lspSafeMode"), icons.Lock
			}
			if entry.version != "" {
				description += " · " + entry.version
			}
			menu.Sub(id, func(sub *ui.MenuItems) {
				// A menu sizes to its items, not its headings, so a heading wider than them
				// is cut short: safe mode's heading is a short one, the reason is in the log.
				heading := entry.message
				if entry.untrusted {
					heading = i18n.Shared(language, "desktop.trust.lspSafeModeHeading")
					sub.WidthRange(240, 0)
				}
				if heading != "" {
					sub.Label(heading)
					sub.Separator()
				}
				if sub.Item(viewLogs).Icon(icons.FileText).Clicked() {
					ui.After(func() { a.showLSPLog(p, id) })
				}
				if entry.untrusted {
					if sub.Item(i18n.Shared(language, "desktop.trust.bannerLink")).Icon(icons.LockOpen).Disabled(p.trust.asking).Clicked() {
						ui.After(func() { a.askToTrustProject(p, nil) })
					}
					return
				}
				if sub.Item(i18n.Shared(language, "desktop.lsp.restartServer")).Icon(icons.RefreshCw).Clicked() {
					ui.After(func() {
						a.performed("lsp.server.restart", surfaceMenu)
						a.retryFailedLSPServer(langID)
					})
				}
			}).Icon(icon).Description(description)
		}
		if len(servers) > 0 || len(failed) > 0 {
			menu.Separator()
			if menu.Item(viewLogs).Icon(icons.FileText).Clicked() {
				plugin := ""
				if server := a.lspStatusServer(); server != nil {
					plugin = server.session.PluginID
				} else if entry := a.lspStatusFailedServer(); entry != nil {
					plugin = entry.displayID()
				}
				ui.After(func() { a.showLSPLog(p, plugin) })
			}
			if menu.Item(i18n.Shared(language, "native.restartAllServers")).Icon(icons.RefreshCw).Clicked() {
				ui.After(func() {
					a.performed("lsp.servers.restartAll", surfaceMenu)
					for _, server := range servers {
						a.restartLSPServer(server)
					}
					for _, entry := range failed {
						// A server safe mode holds back starts once the project is trusted.
						if !entry.untrusted {
							a.retryFailedLSPServer(entry.languageID)
						}
					}
				})
			}
			if len(servers) > 0 {
				if menu.Item(i18n.Shared(language, "native.stopAllServers")).Icon(icons.Square).Clicked() {
					ui.After(func() {
						a.performed("lsp.servers.stopAll", surfaceMenu)
						for _, server := range servers {
							a.stopPluginServer(server.session.PluginID)
						}
					})
				}
			}
		}
		menu.Separator()
		if menu.Item(i18n.Shared(language, "desktop.languageServers.title")).Icon(icons.Settings).Clicked() {
			ui.After(func() { a.openSettingsPage(surfaceMenu, settingsLanguageServersPage) })
		}
		if menu.Item(i18n.Shared(language, "desktop.lsp.managePlugins")).Icon(icons.Settings).Clicked() {
			ui.After(func() { a.openPluginSettings(surfaceMenu) })
		}
	})
}

// showLSPLog opens the LSP Logs tab of project p on the server of plugin, or on the one it
// showed last when plugin is empty.
func (a *App) showLSPLog(p *project, plugin string) {
	if a.project != p {
		return
	}
	if plugin != "" {
		a.editor.lsp.plugin = plugin
	}
	a.performed("lsp.log.open", surfaceMenu)
	a.openLSPLog(p)
}

// restartLSPServer stops the server and starts it again for the workspace it serves.
func (a *App) restartLSPServer(server *pluginServer) {
	workspace := ""
	if server.project != nil {
		workspace = server.project.root
	}
	a.restartSettingsPlugin(server.session.PluginID, server.session.Version, "project", workspace)
}

// openLSPLog shows the LSP Logs tab: the project's own when it has one, else a new one in
// the group a file opens in.
func (a *App) openLSPLog(p *project) {
	if p.terms.bench.GroupOf(lspLogMember) == nil {
		if _, ok := a.placeEditorMember(p, lspLogMember); !ok {
			return
		}
	}
	a.selectLSPLog(p)
	a.syncLSPLogSelected(p)
}

// selectLSPLog shows the LSP Logs tab in its group; files open in its group after it.
func (a *App) selectLSPLog(p *project) {
	g := p.terms.bench.GroupOf(lspLogMember)
	if g == nil {
		return
	}
	if g.Selected != lspLogMember && !a.reduceTerminals(p, p.terms.bench, core.ActivateEditor(g.ID, lspLogMember)) {
		return
	}
	p.docs.group = g.ID
	a.focus = focusTarget{}
}

// closeLSPLog closes the LSP Logs tab; its group shows the neighbouring tab.
func (a *App) closeLSPLog(p *project) {
	g := p.terms.bench.GroupOf(lspLogMember)
	if g == nil {
		return
	}
	group := g.ID
	if !a.reduceTerminals(p, p.terms.bench, core.CloseEditor(group, lspLogMember, emptyPolicy(group), core.SelectAdjacent)) {
		return
	}
	a.stopLSPLog()
	a.focusSelected(p, group)
}

// selectedLSPLog says group shows the LSP Logs tab.
func (p *project) selectedLSPLog(group string) bool {
	g := p.terms.bench.Group(group)
	return g != nil && g.Selected == lspLogMember
}

// lspLogView is the LSP Logs tab's body: a bar with the server shown, minimum level, Core filter
// expression, server state and controls over Core's v2 diagnostic log records for that server.
func (a *App) lspLogView() {
	v := &a.editor.lsp
	language := a.language()
	servers := a.lspServers()
	failed := a.lspFailedServers()
	shown, shownFailed := a.resolveLSPLogSelection(servers, failed)
	ui.Key("lsp-log")
	ui.Column().Fill().Background(a.colors.Panel).Children(func() {
		if shown == nil && shownFailed == nil {
			if v.active {
				ui.After(func() { a.stopLSPLog() })
			}
			a.lspLogMessage(i18n.Shared(language, "desktop.lsp.noServers"))
			return
		}
		targetKey, providerID, pluginID, directChannel := lspLogTarget(shown, shownFailed)
		if !v.active || v.targetKey != targetKey || v.targetProvider != providerID || (directChannel != "" && v.channel != directChannel) {
			ui.After(func() { a.syncLSPLogTarget(targetKey, providerID, pluginID, directChannel) })
		}
		a.lspLogBar(servers, failed, shown, shownFailed)
		ui.Row().FillWidth().Height(1).Shrink(0).Background(a.colors.Line)
		if shownFailed != nil && shownFailed.message != "" {
			color := a.theme.Danger
			if shownFailed.untrusted {
				color = a.colors.Subtle
			}
			ui.Key("lsp-failure")
			ui.Row().FillWidth().Shrink(0).PadX(lspLogPadX).PadY(6).Children(func() {
				ui.Wrap(shownFailed.message).FontSize(lspLogFont).Color(color).Grow(1).Shrink(1).MinWidth(0)
			})
		}
		a.lspLogFilterError()
		a.lspLogLoadError()
		v.measureNewRows(ui.Canvas())
		if len(v.rows) == 0 {
			v.seen, v.list = 0, ui.ListState{}
			switch {
			case v.loadFailed || len(v.filterErrors) > 0:
			case v.cleared[v.targetKey] && strings.TrimSpace(v.filter) == "" && v.effectiveMinLevel() == core.LevelDebug:
				a.lspLogMessage(i18n.Shared(language, "logs.window.viewClearedFilesOnDiskAreUntouchedNewRecordsWillAppearHere"))
			case strings.TrimSpace(v.filter) != "" || v.effectiveMinLevel() != core.LevelDebug:
				a.lspLogMessage(i18n.Shared(language, "desktop.lsp.noFilteredLog"))
			default:
				a.lspLogMessage(i18n.Shared(language, "desktop.lsp.noLog"))
			}
			return
		}
		if v.seen != v.version {
			if v.seen == 0 || v.list.AtEnd() {
				v.list.ScrollToEnd()
			}
			v.seen = v.version
		}
		// Unwrapped, every row is as wide as the widest line, so the list scrolls sideways
		// to the end of it; wrapped, the rows fit the tab.
		v.list.RowWidth = 0
		if !v.wrap {
			v.list.RowWidth = v.widest + 2*lspLogPadX
		}
		wrap := v.wrap
		rows := v.rows
		ui.Key("lspLogList")
		ui.List(&v.list, len(rows), func(row ui.ListRow) {
			a.lspLogRowView(row, rows[row.Index], wrap)
		}).Scrollbars().Label(i18n.Shared(language, "logs.language.tabTitle")).Fill().MinHeight(0)
	})
}

func (a *App) lspLogFilterError() {
	v := &a.editor.lsp
	if len(v.filterErrors) == 0 {
		return
	}
	d := v.filterErrors[0]
	caret := strings.Repeat(" ", min(128, max(0, d.Start))) + strings.Repeat("^", max(1, min(128, d.End-d.Start)))
	ui.Key("lsp-filter-error")
	ui.Column().FillWidth().Shrink(0).PadX(lspLogPadX).PadY(4).Gap(2).Children(func() {
		ui.Text(a.text.Logs.FilterError(d.Start, d.End, a.text.Logs.Filter.Reason(d.Code, d.Message))).
			Mono().FontSize(12).Color(a.theme.Danger)
		ui.Text(caret).Mono().FontSize(11).Color(a.theme.Danger)
	})
}

func (a *App) lspLogLoadError() {
	if !a.editor.lsp.loadFailed {
		return
	}
	ui.Key("lsp-load-error")
	ui.Row().FillWidth().Shrink(0).PadX(lspLogPadX).PadY(4).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(a.text.Logs.LoadFailed).Mono().FontSize(12).Color(a.theme.Danger)
		ui.Key("lspRetry")
		if ui.Button(a.text.Logs.Retry).XSmall().Outline().Clicked() {
			ui.After(func() {
				a.performed("lsp.log.retry", surfaceButton)
				a.retryLSPLog()
			})
		}
	})
}

// lspLogRowView declares one log line: its level in the level's color, then its message, broken
// to the row's width when wrap is set and on one line otherwise.
func (a *App) lspLogRowView(row ui.ListRow, line lspLogRow, wrap bool) {
	item := row.Element.FillWidth().PadX(lspLogPadX).Gap(lspLogGap)
	if wrap {
		item = item.MinHeight(lspLogRowHeight).PadY(2).Items(ui.Start)
	} else {
		item = item.Height(lspLogRowHeight).Items(ui.Center)
	}
	level := string(line.level)
	color := a.lspLogColor(level)
	item.Children(func() {
		if line.tag != "" {
			ui.Text(line.tag).Mono().FontSize(lspLogFont).Color(a.lspLevelColor(level)).Shrink(0)
		}
		if wrap {
			ui.Wrap(line.text).Mono().FontSize(lspLogFont).Color(color).Grow(1).Shrink(1).MinWidth(0)
		} else {
			ui.Text(line.text).Mono().FontSize(lspLogFont).Color(color).Shrink(0)
		}
	})
}

// lspLogBar declares the bar over the log: the server whose log is shown, minimum level, filter
// expression, the server's state, and the buttons that wrap long lines, clear the view, stop the
// server and restart it. It stacks query controls above status and action buttons across two
// compact rows so filter input stays readable and trailing buttons do not clip beside sidebars.
func (a *App) lspLogBar(servers []*pluginServer, failed []*failedPluginServer, shown *pluginServer, shownFailed *failedPluginServer) {
	language := a.language()
	ui.Key("lsp-bar-col")
	ui.Column().FillWidth().Shrink(0).PadX(10).PadY(6).Gap(6).Children(func() {
		ui.Key("lsp-bar-query")
		ui.Row().FillWidth().Height(28).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
			a.lspLogQueryControls(language, servers, failed)
		})
		ui.Key("lsp-bar-actions")
		ui.Row().FillWidth().Height(26).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
			a.lspLogStateLabel(language, shown, shownFailed)
			ui.Spacer()
			a.lspLogActionButtons(language, shown, shownFailed)
		})
	})
}

func (a *App) lspLogQueryControls(language i18n.Language, servers []*pluginServer, failed []*failedPluginServer) {
	v := &a.editor.lsp
	ids := make([]string, 0, len(servers)+len(failed))
	for _, server := range servers {
		ids = append(ids, server.session.PluginID)
	}
	for _, entry := range failed {
		ids = append(ids, entry.displayID())
	}
	selectedPlugin := v.plugin
	ui.Key("lspServer")
	ui.Select(&v.plugin, ids, func(id string) string { return id }).
		Label(i18n.Shared(language, "native.languageServer")).Width(200).Height(26).Shrink(1).MinWidth(100)
	if v.plugin != selectedPlugin {
		next := v.plugin
		ui.After(func() { a.selectLSPLogServer(next) })
	}
	minLevel := v.effectiveMinLevel()
	selectedLevel := minLevel
	ui.Key("lspMinLevel")
	ui.Select(&minLevel, lspLogMinLevels, func(level core.LogLevel) string {
		return lspLogLevelLabel(language, level)
	}).Label(i18n.Shared(language, "logs.language.minimumLevel")).Width(104).Height(26).Shrink(0)
	if minLevel != selectedLevel {
		next := minLevel
		ui.After(func() { a.setLSPLogMinLevel(next) })
	}
	ui.Key("lspFilter")
	field := ui.TextField(&v.filter,
		i18n.Shared(language, "desktop.lsp.filterPlaceholder"), i18n.Shared(language, "desktop.lsp.filterPlaceholder")).
		Height(26).Grow(1).Shrink(1).MinWidth(120)
	if v.filter != "" {
		field = field.Action(icons.X, i18n.Shared(language, "desktop.logs.clearSearch"))
	}
	switch {
	case field.ActionClicked():
		ui.After(func() { a.replaceLSPLogFilter("") })
	case field.Changed():
		next := v.filter
		ui.After(func() { a.setLSPLogFilter(next) })
	}
}

func (a *App) lspLogStateLabel(language i18n.Language, shown *pluginServer, shownFailed *failedPluginServer) {
	stateText := "failed"
	if shown != nil {
		stateText = shown.stateName()
	} else if shownFailed != nil && shownFailed.untrusted {
		stateText = "untrusted"
	}
	ui.Text(i18n.SharedFormat(language, "desktop.lsp.state", map[string]string{"state": stateText})).
		FontSize(12).Color(a.colors.Subtle).Shrink(0)
}

func (a *App) lspLogActionButtons(language i18n.Language, shown *pluginServer, shownFailed *failedPluginServer) {
	v := &a.editor.lsp
	ui.Key("lspWrap")
	wrap := ui.Button(i18n.Shared(language, "native.softWraps")).Icon(icons.WrapText).Ghost().Small()
	if v.wrap {
		wrap = wrap.Background(a.colors.Active)
	}
	if wrap.Clicked() {
		ui.After(func() {
			a.performed("lsp.log.wrap", surfaceButton)
			v.wrap = !v.wrap
			v.list.ScrollToX(0)
		})
	}
	ui.Key("lspClear")
	if ui.Button(i18n.Shared(language, "native.clearLogView")).Icon(icons.Eraser).Ghost().Small().Tooltip(i18n.Shared(language, "logs.language.clearHelp")).Clicked() {
		// Only hides rows currently shown for this server; collected v2 log files stay untouched.
		ui.After(func() {
			a.performed("lsp.log.clear", surfaceButton)
			a.clearLSPLogView()
		})
	}
	if shown != nil {
		pluginID := shown.session.PluginID
		ui.Key("lspStop")
		if ui.Button(i18n.Shared(language, "desktop.lsp.stopServer")).Icon(icons.Square).Ghost().Small().Clicked() {
			ui.After(func() {
				a.performed("lsp.server.stop", surfaceButton)
				a.stopPluginServer(pluginID)
			})
		}
		ui.Key("lspRestart")
		if ui.Button(i18n.Shared(language, "desktop.lsp.restartServer")).Icon(icons.RefreshCw).Ghost().Small().Clicked() {
			server := shown
			ui.After(func() {
				a.performed("lsp.server.restart", surfaceButton)
				a.restartLSPServer(server)
			})
		}
	} else if shownFailed != nil && shownFailed.untrusted {
		// Safe mode holds the server back; trusting the project starts it.
		if p := shownFailed.project; p == a.project {
			ui.Key("lspTrust")
			if ui.Button(i18n.Shared(language, "desktop.trust.bannerLink")).Icon(icons.LockOpen).Ghost().Small().Disabled(p.trust.asking).Clicked() {
				ui.After(func() { a.askToTrustProject(p, nil) })
			}
		}
	} else if shownFailed != nil {
		langID := shownFailed.languageID
		ui.Key("lspRestart")
		if ui.Button(i18n.Shared(language, "desktop.lsp.restartServer")).Icon(icons.RefreshCw).Ghost().Small().Clicked() {
			ui.After(func() {
				a.performed("lsp.server.restart", surfaceButton)
				a.retryFailedLSPServer(langID)
			})
		}
	}
}

// lspLogMessage declares a message in place of the log.
func (a *App) lspLogMessage(text string) {
	ui.Row().Fill().Center().Pad(20).Children(func() {
		ui.Paragraph(text, 3).Color(a.colors.Subtle)
	})
}

// lspLogColor is the color of the message of a line of the given level: errors in the theme's
// danger color, warnings in its warning color, debug and trace lines subdued.
func (a *App) lspLogColor(level string) gfx.Color {
	switch level {
	case "ERROR", "FATAL", "CRITICAL":
		return a.theme.Danger
	case "WARN", "WARNING":
		return a.colors.Warning
	case "DEBUG", "TRACE":
		return a.colors.Subtle
	}
	return a.colors.Text
}

// lspLevelColor is the color of a line's level in brackets, which stands out from the message:
// errors and warnings as their messages, information in the accent color and debug and trace
// subdued; a level Lithe does not know takes the accent color too.
func (a *App) lspLevelColor(level string) gfx.Color {
	switch level {
	case "ERROR", "FATAL", "CRITICAL", "WARN", "WARNING", "DEBUG", "TRACE":
		return a.lspLogColor(level)
	}
	return a.colors.Accent
}

// sharedStateName is stateName for a caller off the window thread.
func (s *pluginServer) sharedStateName() string {
	if state := s.sharedState.Load(); state != nil && *state != "" {
		return *state
	}
	return "starting"
}

// stateName is the state the server last reported, "starting" before any.
func (s *pluginServer) stateName() string {
	if s.state == "" {
		return "starting"
	}
	return s.state
}
