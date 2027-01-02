package settingswindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// searchID is the identity of the sidebar's search field, which the page's own naming does
// not reach: Escape asks whether the focus is in it.
var searchID = gfx.Item(1)

// view declares the whole window: the title bar, the sidebar with the page beside it and
// the footer. It only reads the model, declares what is on screen and writes the values the
// controls were given; what the user did is applied where the control is declared.
func (w *window) view() {
	if w.structure != nil {
		w.structureView()
		return
	}
	w.checkRestoredPluginPage()
	w.checkTerminalPageAvailability()
	defer w.notePage()
	// The language list and the help open over the page, on a layer of their own.
	ui.PopupLayer(1)
	w.keys()
	ui.Column().Fill().Children(func() {
		w.title()
		if w.moduleEditorVisible() {
			ui.Part("module-editor")
			ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Pad(16).Background(w.pal.window).Children(func() {
				w.sourceSettingsPanel(w.pluginSettings.sources)
			})
			return
		}
		ui.Row().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			w.sidebar()
			ui.Row().Width(1).FillHeight().Shrink(0).Background(w.pal.line)
			w.content()
		})
		ui.Row().FillWidth().Height(1).Shrink(0).Background(w.pal.line)
		w.footer()
	})
	w.keymapImportDialog()
	w.pluginInstallModal()
	w.pluginUpdateAllModal()
	w.commandInstallModal()
	w.serverDownloadModal()
	w.toolDownloadModal()
	w.declareWork()
	w.endRegion()
	w.endTerminalSettings()
}

// Module editors supply their own tree, title and actions. Keep the originating
// page selected so Back restores its filters, scroll position and drafts.
func (w *window) moduleEditorVisible() bool {
	p := w.pluginSettings
	if p == nil || p.sources == nil || len(p.sources.nav) == 0 || p.id == "" {
		return false
	}
	if w.dynamicPage != "" {
		page := w.dynamic.selected(w.dynamicPage)
		return page != nil && w.contributorID == p.id && w.contributionOf(page) >= 0
	}
	return w.sess.page == pagePlugins && w.pluginTab == pluginTabInstalled && w.installed.tab == installedSettings && w.installed.selected == p.id
}

// keys gives Escape its meaning of Cancel, or of emptying the search while the search has
// the text, and Enter its meaning of OK while no control holds the focus. An open list or
// help takes Escape first, as it claims a deeper focus scope; Enter on a control is the
// control's. The platform's Find focuses the search and its Close key closes the window.
// While the Keymap page records a shortcut, every chord is the recording's: none of these
// is declared, and Escape stops the recording.
func (w *window) keys() {
	canvas := ui.Canvas()
	escape := ui.ID()
	canvas.SetEscapeTarget(escape)
	recording := w.keymap.recording != ""
	if w.moduleEditorVisible() {
		// The form owns its explicit Save and Back actions. Do not submit the outer
		// settings window with Enter or focus a search field that is not visible.
		if canvas.Clicked(escape) {
			form := w.pluginSettings.sources
			if !form.busy && !form.chooser.open && len(form.pending) == 0 {
				w.pluginSettings.sources = nil
			}
		}
		return
	}
	if canvas.Clicked(escape) {
		switch decideKey(keyEscape, keyContext{searching: canvas.Focused() == searchID, queryEmpty: w.searchField.Text() == "", recording: recording}) {
		case actionCancel:
			w.cancel()
		case actionClearSearch:
			w.searchField.SetText("")
		case actionEndRecording:
			w.keymap.recording, w.keymap.message = "", ""
		}
	}
	if recording {
		return
	}
	if canvas.Focused().IsZero() && ui.Shortcut(0, "enter") {
		w.accept()
	}
	if ui.Shortcut(ui.Primary, "f") {
		w.focusSearch = true
	}
	if ui.Shortcut(ui.Primary, "w") {
		w.cancel()
	}
}

// title keeps the native window title beside the system controls.
func (w *window) title() {
	leading, trailing := ui.TitlebarInsets()
	ui.Stack().FillWidth().Height(titleHeight).Shrink(0).Background(w.pal.titleBar).MovesWindow().Children(func() {
		ui.Row().Fill().PadSides(0, max(8, trailing), 0, max(80, leading+10)).Items(ui.Center).Children(func() {
			title := w.text.Settings.Title
			if w.structure != nil {
				title = w.text.Commands.ProjectStructure
			} else if w.moduleEditorVisible() {
				title = w.pluginSettings.sources.editor.State.Snapshot.Title
			}
			ui.Text(title).FontSize(13).Weight(gfx.WeightSemibold).Color(w.pal.text).Ellipsis()
		})
	})
}

// sidebar is the column at the leading side: the search field above the list of pages. A
// page name it cuts short shows in full to its right, over the page beside it.
func (w *window) sidebar() {
	p := &w.pal
	settings := &w.text.Settings
	ui.Column().Width(sidebarWidth).FillHeight().Shrink(0).Background(p.sidebar).Clip().
		EllipsisTooltipOn(ui.TooltipRight).Children(func() {
		ui.Row().FillWidth().Shrink(0).PadSides(10, 10, 8, 10).Children(func() {
			search := ui.TextField(&w.searchField, settings.Search, settings.Search, ui.WithID(searchID)).Icon(icons.Search).FillWidth().Height(searchHeight)
			if w.searchField.Text() != "" {
				search = search.Action(icons.X, i18n.Shared(w.marketLanguage(), "desktop.logs.clearSearch"))
				if search.ActionClicked() {
					w.searchField.SetText("")
				}
			}
			if w.focusSearch {
				w.focusSearch = false
				search.AutoFocus()
			}
		})
		if w.dynamic.failed != nil {
			ui.Wrap(i18n.Shared(w.marketLanguage(), "desktop.pluginSettings.failed")).FontSize(12).Color(p.danger)
			if ui.Button(i18n.Shared(w.marketLanguage(), "desktop.pluginSettings.reload")).Outline().Clicked() {
				w.dynamic.invalidate()
				w.rowsValid = false
			}
		}
		if len(w.rows) == 0 {
			// The prototype's empty search: one sentence in the middle of the column's width.
			ui.Row().FillWidth().Shrink(0).PadSides(30, 10, 30, 10).Justify(ui.Center).Children(func() {
				ui.Wrap(settings.NoMatches).FontSize(buildSmall).Color(w.bp.faint).TextCenter()
			})
			return
		}
		ui.Tree(&w.nav, len(w.rows), w.navLabel, func(i int) { w.navContent(i) }).Scrollbars().Grow(1).Shrink(1).MinHeight(0).PadSides(12, 12, 0, 12).Label(settings.Categories)
		if i, ok := w.nav.Toggled(); ok && i < len(w.rows) {
			w.toggleRow(w.rows[i])
		}
		if i, ok := w.nav.Chosen(); ok && i < len(w.rows) {
			w.chooseRow(w.rows[i])
		}
	})
}

// chooseRow opens what row r stands for. A group without a page of its own folds; one with a
// page, including Editor and Build, opens it and shows its children. A kind's row opens the kind's page. A search ends once its row
// is chosen, with the rows above the page opened so the page's row is on the screen.
func (w *window) chooseRow(r row) {
	if w.chooseSearchRow(r) {
		return
	}
	searching := w.query != ""
	switch {
	case r.kind != "":
		w.openKind(r.kind)
	case r.group && isGroup(r.page) && !ownsPage(r.page) && r.dynamic == "":
		w.toggleRow(r)
		return
	default:
		if ownsPage(r.page) {
			w.sess.open[r.page] = true
		}
		if searching {
			w.openSearchTab(r.page)
		}
		w.selectSettingsPage(r.page, r.dynamic)
	}
	if searching {
		w.revealPage(r)
		w.clearSearch()
	}
}

// openSearchTab chooses the tab of page the search's words name by their keywords, so the
// cards the search found are the ones the page opens on. A search for the page itself leaves
// the tab the page was left on.
func (w *window) openSearchTab(page pageID) {
	tab, ok := searchTab(w.marketLanguage(), page, w.query)
	if !ok {
		return
	}
	switch page {
	case pageGeneral:
		w.generalTab = tab
	case pageEditor:
		w.editorTab = tab
	}
}

// revealPage opens every row above the page row r opens.
func (w *window) revealPage(r row) {
	for page := parents[r.page]; page != noPage; page = parents[page] {
		w.sess.open[page] = true
	}
	if r.dynamic != "" {
		if page := w.dynamic.selected(r.dynamic); page != nil {
			if i := kindIndex(page.Kind); i >= 0 {
				w.expandedKinds[i] = true
			}
		}
		w.sess.open[r.page] = true
	}
}

// clearSearch empties the sidebar's search, so it lists every page again.
func (w *window) clearSearch() {
	w.searchField.SetText("")
	w.query = ""
	w.rowsValid = false
}

// toggleRow expands or collapses the group of row r. While searching every group is open.
func (w *window) toggleRow(r row) {
	if i := kindIndex(r.kind); i >= 0 && w.query == "" {
		w.expandedKinds[i] = !w.expandedKinds[i]
		return
	}
	toggleGroup(&w.sess.open, r.page, r.group, w.query != "")
}

// rowTitle is the words of a sidebar row: a contributed page's own title, else its page's.
func (w *window) rowTitle(r row) string {
	if r.title != "" {
		return r.title
	}
	return titleOf(&w.text.Settings, r.page)
}

// navNode describes row i of the sidebar to its Tree. A search lists its rows flat, under
// the titles of its sections, which are not rows one can choose.
func (w *window) navNode(i int) ui.TreeNode {
	if i < 0 || i >= len(w.rows) {
		return ui.TreeNode{}
	}
	r := w.rows[i]
	if r.special == rowSection {
		return ui.TreeNode{Disabled: true, Height: sectionHeight}
	}
	if w.query != "" {
		return ui.TreeNode{Selected: w.rowSelected(r)}
	}
	return ui.TreeNode{Depth: int(r.level), Branch: r.group, Expanded: r.expanded, Selected: w.rowSelected(r)}
}

// rowSelected says whether row r stands for the page on the screen. A kind's row is chosen
// while its page shows one of its pages, Build's while Build's own page does.
func (w *window) rowSelected(r row) bool {
	switch {
	case r.special != rowPage:
		return false
	case r.kind != "":
		return w.shownKind() == r.kind && !r.expanded
	case r.group && isGroup(r.page) && !ownsPage(r.page):
		return false
	}
	return r.page == w.sess.page && r.dynamic == w.dynamicPage
}

// navKey names row i by the page it opens, so a row keeps its focus as the search lists
// other rows around it.
func (w *window) navKey(i int) int {
	if i < 0 || i >= len(w.rows) {
		return i
	}
	return w.rows[i].hitIndex()
}

func (w *window) navLabel(i int) string {
	if i < 0 || i >= len(w.rows) {
		return ""
	}
	return w.rowLabel(w.rows[i])
}

// rowLabel is the words row r reads as: a search's page after where it lives, the row that
// lists what a search leaves out by its count, else the row's title.
func (w *window) rowLabel(r row) string {
	language := w.marketLanguage()
	switch {
	case r.special == rowAllTools:
		return i18n.SharedFormat(language, "desktop.buildSettings.searchAllTools", map[string]string{"count": formatCount(r.overflow)})
	case r.special == rowPage && r.path != "":
		return r.path + " › " + w.rowTitle(r)
	}
	return w.rowTitle(r)
}

// navContent declares what row i holds after its chevron:
// its title, then what the prototype ends it with: a count of problems, a mark of drafts, a
// kind's count of pages or where a search's match lives.
func (w *window) navContent(i int) {
	if i < 0 || i >= len(w.rows) {
		return
	}
	r := w.rows[i]
	b := &w.bp
	help := func() {
		if r.special == rowPage && r.page == pageLanguageServers && r.dynamic == "" {
			ui.Part("server-help")
			w.infoButton(i18n.Shared(w.marketLanguage(), "desktop.languageServers.basicHelp"))
		}
	}
	switch {
	case r.special == rowSection:
		ui.Row().Grow(1).FillHeight().MinWidth(0).PadSides(10, 0, 3, 0).Items(ui.End).Children(func() {
			ui.Text(r.title).FontSize(buildTiny).Weight(gfx.WeightSemibold).Color(b.faint).Ellipsis()
		})
		return
	case r.special == rowAllTools:
		ui.Text(w.rowLabel(r)).FontSize(buildSmall).Color(b.accent).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
		return
	case w.query != "":
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
			if r.special == rowTool {
				dot(8, b.statusColor(r.status))
			}
			label := w.rowTitle(r)
			if r.special == rowPage {
				label = w.rowLabel(r)
			}
			ui.Text(label).FontSize(13).Color(w.pal.text).Shrink(1).MinWidth(0).Ellipsis()
			help()
			if r.special != rowPage && r.path != "" {
				ui.Spacer()
				ui.Text(r.path).FontSize(buildTiny).Color(b.faint).PadLeft(6).Shrink(1).MinWidth(0).Ellipsis()
			}
		})
		return
	}
	title := func() {
		ui.Text(w.rowTitle(r)).FontSize(13).Color(w.pal.text).Shrink(1).MinWidth(0).Ellipsis()
		help()
		ui.Spacer()
		w.navTrailing(r)
	}
	var lead float32
	if !r.group {
		lead = chevronSlot
	}
	ui.Row().Grow(1).Shrink(1).MinWidth(0).PadLeft(lead).Gap(6).Items(ui.Center).Children(title)
}

// navTrailing ends a row as the prototype does: Build folded and the Toolchains page count the
// tools with a problem, the Debuggers, Trusted Locations and Remote Workspace pages mark drafts and
// a kind counts its pages.
func (w *window) navTrailing(r row) {
	if r.dynamic != "" {
		return
	}
	switch {
	case r.kind != "":
		ui.Text(formatCount(r.count)).FontSize(buildTiny).Color(w.bp.faint).Shrink(0)
	case r.page == pageBuild && !r.expanded, r.page == pageToolchains:
		if problems := w.toolchainProblems(); problems > 0 {
			w.badge(problems, false)
		}
	case r.page == pageDebuggers:
		if len(w.steppingPending()) > 0 {
			dot(7, w.bp.accent)
		}
	case r.page == pageLanguageServers:
		if w.languageServers.hasChanges() {
			dot(7, w.bp.accent)
		}
	case r.page == pageTrustedLocations:
		if w.toolchains.locations.drafts() > 0 || w.toolchains.remote.drafts() > 0 {
			dot(7, w.bp.accent)
		}
	case r.page == pageRemoteWorkspace:
		if w.toolchains.prefs.drafts() > 0 {
			dot(7, w.bp.accent)
		}
	}
}

// toolchainProblems is how many tools of the scope the Toolchains page shows have a problem,
// once Core projected the list.
func (w *window) toolchainProblems() int {
	if t := w.toolchains; t.available() && t.view.ready {
		return t.view.view.Counts.Problems
	}
	return 0
}

// content is the page beside the sidebar: the breadcrumb above the page itself.
func (w *window) content() {
	if w.sess.page != pagePlugins && w.sess.page != pageLanguageServers {
		w.marketIcons.reset(0)
	}
	if w.sess.page != pagePlugins && w.market.status == marketLoading {
		// Leaving the page stops wanting the fetch, which cancels it. A background refresh
		// goes on: its result replaces plugins the page already shows.
		w.market.close()
	}
	if w.sess.page != pagePlugins && w.marketShown {
		w.marketShown, w.marketRecheck = false, true
	}
	if w.sess.page != pageAbout {
		w.about = aboutState{}
	}
	ui.Column().Grow(1).Shrink(1).FillHeight().MinWidth(0).Children(func() {
		if w.sess.page == pagePlugins && w.ctrl.opts.Marketplace != nil {
			w.marketplacePage()
			return
		}
		// The General and Editor pages head their content with their own title and tabs;
		// every other page keeps the breadcrumb.
		if !w.tabbedPage(w.sess.page) {
			w.breadcrumb()
		}
		if kind := w.shownKind(); kind != "" {
			ui.Part("kind")
			w.buildKindPage(kind)
			return
		}
		if w.dynamicPage != "" {
			w.dynamicSettingsPage()
			return
		}
		switch {
		case w.sess.page == pageGeneral:
			w.generalPage()
		case w.sess.page == pageEditor:
			w.editorPage()
		case w.sess.page == pageFileTypeMappings:
			w.fileTypeMappingsPage()
		case w.sess.page == pageDirectoryMarks:
			w.directoryMarksPage()
		case w.sess.page == pageFonts:
			w.fontsPage()
		case w.sess.page == pageBuild:
			ui.Part("build")
			w.buildPage()
		case w.sess.page == pageLanguages:
			ui.Part("languages")
			w.languagesPage()
		case w.sess.page == pageLanguageServers && w.languageServers.available():
			w.languageServersPage()
		case w.sess.page == pageToolchains:
			w.toolchainsPage()
		case w.sess.page == pageDebuggers:
			w.debuggersPage()
		case w.sess.page == pageConsole:
			w.consolePage()
		case w.sess.page == pageTrustedLocations && (w.toolchains.locations.available() || w.toolchains.remote.available()):
			w.trustedLocationsPage()
		case w.sess.page == pageRemoteWorkspace && w.toolchains.prefs.available():
			w.remoteWorkspacePage()
		case w.sess.page == pageTerminal && w.ctrl.opts.OpenTerminalSettings != nil:
			w.terminalPage()
		case w.sess.page == pageSearch:
			w.searchPage()
		case w.sess.page == pageAIGeneration:
			w.generationPage()
		case w.sess.page == pageVersionControl:
			ui.Part("versionControl")
			w.versionControlPage()
		case w.sess.page == pageGit:
			w.gitPage()
		case w.sess.page == pageNetwork && w.ctrl.opts.SetNetwork != nil:
			w.networkPage()
		case w.sess.page == pageKeymap:
			w.keymapPage()
		case w.sess.page == pageProcessTermination:
			w.processTerminationPage()
		case w.sess.page == pageAbout:
			w.aboutPage()
		default:
			w.unavailablePage()
		}
	})
}

// tabbedPage says whether page heads its content with its own title and tabs instead of the
// breadcrumb: the General and Editor pages group their cards under tabs. A plugin's page
// under the page it is contributed to keeps the breadcrumb, which names the page it belongs to.
func (w *window) tabbedPage(page pageID) bool {
	return (page == pageGeneral || page == pageEditor) && w.dynamicPage == ""
}

// breadcrumb is the prototype's .crumb: where the open page is, its group first and the page
// last in the weight of the text. A title before the last that has a page of its own opens it:
// Build, Execution, Deployment and Languages & Frameworks their directories.
func (w *window) breadcrumb() {
	b := &w.bp
	w.crumbs = w.appendCrumbs(w.crumbs[:0])
	var chosen *crumb
	ui.Row().FillWidth().Height(crumbHeight).Shrink(0).PadX(18).Gap(8).Items(ui.Center).Background(b.surface).Children(func() {
		// Keys belong on interactive containers, not leaf Text elements.
		for i := range w.crumbs {
			crumb := &w.crumbs[i]
			if i > 0 {
				ui.Text("›").FontSize(buildFont).Color(b.faint).Shrink(0)
			}
			last := i == len(w.crumbs)-1
			switch {
			case last:
				ui.Text(crumb.title).FontSize(buildFont).Weight(gfx.WeightSemibold).Color(b.text).Shrink(1).MinWidth(0).Ellipsis()
			case crumb.link:
				ui.KeyInt(i)
				button := ui.ButtonBase(crumb.title).Shrink(1).MinWidth(0).Items(ui.Center)
				if button.Clicked() {
					chosen = crumb
				}
				button.Children(func() {
					ui.Text(crumb.title).FontSize(buildFont).Color(b.sub).Shrink(1).MinWidth(0).Ellipsis().
						StateFrom(button).Hover(ui.Look{}.Color(b.accent))
				})
			default:
				ui.Text(crumb.title).FontSize(buildFont).Color(b.sub).Shrink(1).MinWidth(0).Ellipsis()
			}
		}
		if w.sess.page == pageLanguageServers && w.dynamicPage == "" && w.languageServers.loaded {
			ui.Spacer()
			ui.Part("scope")
			w.languageServerScopes(w.marketLanguage(), w.languageServers)
		}
	})
	ui.Row().FillWidth().Height(1).Shrink(0).Background(b.line)
	if chosen != nil {
		w.chooseCrumb(*chosen)
	}
}

// appendCrumbs appends the titles that lead to the open page to dst: the page's group and the
// page. A plugin's page under Build, Execution, Deployment shows on its kind's page, which the
// breadcrumb names as the Toolchains and Debuggers pages are named; one under another entry
// is named after it.
func (w *window) appendCrumbs(dst []crumb) []crumb {
	dst = appendBreadcrumb(dst, &w.text.Settings, w.sess.page)
	parent := &dst[len(dst)-1]
	if w.dynamicPage == "" {
		return dst
	}
	page := w.dynamic.selected(w.dynamicPage)
	if page == nil {
		return dst
	}
	parent.link = ownsPage(parent.page)
	title := page.Title
	if kind := w.shownKind(); kind != "" {
		title = kindTitle(w.marketLanguage(), kind)
		if w.expandedKinds[kindIndex(kind)] {
			dst = append(dst, crumb{title: title, page: w.sess.page})
			title = page.Title
		}
	}
	return append(dst, crumb{title: title, page: w.sess.page})
}

// chooseCrumb opens the page a title of the breadcrumb stands for.
func (w *window) chooseCrumb(crumb crumb) {
	if ownsPage(crumb.page) {
		w.sess.open[crumb.page] = true
	}
	w.selectSettingsPage(crumb.page, "")
}

// unavailablePage is the body of a page the new desktop client does not offer yet: an icon
// and a sentence in the middle of the page.
func (w *window) unavailablePage() {
	p := &w.pal
	ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Center().Gap(10).Children(func() {
		ui.Icon(icons.Clock).Size(28, 28).Color(p.subtle)
		ui.Wrap(w.text.Settings.PageLater).FontSize(13).Color(p.muted).TextCenter().Width(emptyWidth)
	})
}

// pageScroll is the scroll area of one page. It is named by the page, so it starts at its
// top each time the page is opened.
func (w *window) pageScroll(page pageID, body func()) {
	ui.KeyInt(int(page))
	w.scrolled(body)
}

// tabScroll is the scroll area of one tab of a page that groups its cards under tabs. It is
// named by the page and the tab, so choosing another tab starts it at its top instead of
// keeping the place of the tab left.
func (w *window) tabScroll(page pageID, tab int, body func()) {
	ui.KeyInt(int(page)*tabScrollStride + tab)
	w.scrolled(body)
}

// scrolled declares the scroll area the pages share: the margin of their cards and their
// scrollbars.
func (w *window) scrolled(body func()) {
	ui.Scroll().Scrollbars().Grow(1).Shrink(1).MinHeight(0).PadSides(20, contentPad, 36, contentPad).Gap(cardGap).Children(body)
}

// pageHeader is the head of a page that groups its cards under tabs: the page's title in the
// weight of a heading, over the row of its tabs. The General and Editor pages head their
// content with it instead of the breadcrumb. open is the tab the page shows, which the bar
// writes when another is pressed.
func (w *window) pageHeader(page pageID, tabs []segment, open *string) {
	b := &w.bp
	ui.Column().FillWidth().Shrink(0).PadSides(pageTitlePadTop, contentPad, 0, contentPad).Children(func() {
		ui.Text(titleOf(&w.text.Settings, page)).FontSize(pageTitleFont).Weight(gfx.WeightSemibold).Color(b.text).Shrink(1).Ellipsis()
		ui.Row().Height(pageTitleGap).Shrink(0)
		ui.Part("page-tabs")
		w.tabsBar(tabs, open)
	})
}

// tabOrder is the place of tab in values, 0 when it is not one of them: a page shows its
// first tab then, which is the tab it opens on.
func tabOrder(values []string, tab string) int {
	for index, value := range values {
		if value == tab {
			return index
		}
	}
	return 0
}

// card puts the section label outside its bounded settings rows, as in the native client.
func (w *window) card(title, help string, body func()) {
	p := &w.pal
	ui.Column().FillWidth().Shrink(0).MinWidth(0).Gap(6).Children(func() {
		ui.Row().FillWidth().PadX(6).Gap(6).Items(ui.Center).Children(func() {
			ui.Text(title).FontSize(12).Weight(gfx.WeightSemibold).Color(p.muted).Ellipsis()
			if help != "" {
				w.infoButton(help)
			}
		})
		ui.Column().FillWidth().Shrink(0).MinWidth(0).PadX(cardPad).PadY(7).Radius(cardRadius).
			Background(p.card).Stroke(0.5, p.line).Children(body)
	})
}

// settingsRow keeps compact forms on the same label/control columns in every page.
func (w *window) settingsRow(title, help string, body func()) {
	w.settingsRowBox(ui.Row(), title, help, body)
}

func (w *window) settingsRowBox(row ui.Box, title, help string, body func()) {
	row.FillWidth().Height(28).Items(ui.Center).Gap(12).Children(func() {
		ui.Row().WidthPercent(40).Shrink(1).MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
			ui.Text(title).FontSize(12).Color(w.pal.text).Ellipsis().Shrink(1)
			if help != "" {
				w.infoButton(help)
			}
		})
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).Children(body)
	})
}

// infoButton is the information glyph. Resting the pointer on it shows help in the client's
// shared tip, as every ⓘ in the workbench does; pressing it opens nothing else, so the help
// never turns into a second, differently drawn card. The tip opens to the right of the
// glyph, beside the label it ends, so it covers neither the label nor the rows under it;
// without room there it opens on the left. Assistive technology reads the help as the
// glyph's description.
func (w *window) infoButton(help string) {
	ui.Row().Size(18, 18).Shrink(0).Center().Children(func() {
		ui.Button(i18n.Shared(w.marketLanguage(), "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
			Tooltip(help).TooltipOn(ui.TooltipRight)
	})
}

// radio is one option of a radio group: a circle, filled with a dot when the option is
// chosen, in front of its words. A click writes option into *value. A disabled option is
// dimmed and ignores clicks. It reports whether this paint delivers a click that chose it.
func (w *window) radio(value *string, option, label string, disabled bool) bool {
	p := &w.pal
	chosen := *value == option
	words, ring, dot := p.text, p.border, p.accent
	if chosen {
		ring = p.accent
	}
	if disabled {
		words, ring, dot = p.subtle, p.subtle, p.subtle
	}
	body := func() {
		ui.Row().Size(radioSize, radioSize).Shrink(0).Radius(radioSize/2).Stroke(1, ring).Center().Children(func() {
			if chosen {
				ui.Row().Size(radioDot, radioDot).Shrink(0).Radius(radioDot / 2).Background(dot)
			}
		})
		ui.Text(label).FontSize(12).Color(words).Ellipsis()
	}
	target := value
	var shown string
	if disabled {
		// Viva's RadioBase binds its click handler before Disabled runs, so bind a local
		// copy while disabled to prevent mutating *value on a transition frame.
		shown = *value
		target = &shown
	}
	choice := ui.RadioBase(target, option, label).FillWidth().Height(radioHeight).Gap(8).Items(ui.Center).Justify(ui.Start).Radius(4)
	if disabled {
		choice = choice.Disabled(true).Opacity(0.45)
	}
	choice.Children(body)
	return !disabled && choice.Changed()
}

// The tabs of the General page, in the order they are shown. The first is the empty value,
// which is the tab the page opens on.
const (
	generalTabAppearance   = ""
	generalTabWorkbench    = "workbench"
	generalTabMarkdown     = "markdown"
	generalTabLocalHistory = "localHistory"
	generalTabCLI          = "cliAndFiles"
)

// generalTabValues are the values of the General page's tabs, in the order they are shown.
var generalTabValues = [...]string{generalTabAppearance, generalTabWorkbench, generalTabMarkdown, generalTabLocalHistory, generalTabCLI}

// generalTabs are the General page's tabs as its tab bar declares them.
func (w *window) generalTabs(language i18n.Language) []segment {
	return []segment{
		{value: generalTabAppearance, label: i18n.Shared(language, "desktop.settings.tabs.appearanceTheme")},
		{value: generalTabWorkbench, label: i18n.Shared(language, "desktop.settings.tabs.workbench")},
		{value: generalTabMarkdown, label: i18n.Shared(language, "desktop.settings.tabs.markdown")},
		{value: generalTabLocalHistory, label: i18n.Shared(language, "desktop.settings.tabs.localHistory")},
		{value: generalTabCLI, label: i18n.Shared(language, "desktop.settings.tabs.cliAndFiles")},
	}
}

// generalPage is the general page: the cards that edit the look, the language, the workbench,
// Markdown rendering, local history, the CLI and how projects open and save, grouped under
// the tabs that head the page. The version is on the About page.
func (w *window) generalPage() {
	language := w.marketLanguage()
	w.languagePick = languageCode(languageIndex(w.sess.values.Language))
	w.generalTab = generalTabValues[tabOrder(generalTabValues[:], w.generalTab)]
	tab := w.generalTab
	w.pageHeader(pageGeneral, w.generalTabs(language), &w.generalTab)
	if w.generalTab != generalTabAppearance {
		w.leaveThemeCards()
	}
	w.tabScroll(pageGeneral, tabOrder(generalTabValues[:], tab), func() {
		switch tab {
		case generalTabAppearance:
			w.languageCard()
			w.appearanceCard()
			w.themeCardsSection()
		case generalTabWorkbench:
			w.workbenchCard()
			w.autoSaveCard()
		case generalTabMarkdown:
			w.markdownPreviewCard()
			w.markdownEditingCard()
		case generalTabLocalHistory:
			if w.ctrl.opts.SetLocalHistory != nil {
				w.localHistoryCard()
			}
		case generalTabCLI:
			w.cliCard()
			w.associationsCard()
		}
	})
	// A control wrote into a copy of the value: only what changed is told to the owner.
	if w.languagePick != languageCode(languageIndex(w.sess.values.Language)) {
		w.setLanguage(w.languagePick, false)
	}
}

// languageCard declares the language list of the General page. The control writes into the
// window's own copy of the code; the page hands a change to the owner once the cards are
// declared.
func (w *window) languageCard() {
	p := &w.pal
	settings := &w.text.Settings
	w.card(settings.Language, "", func() {
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(12).Children(func() {
			ui.Row().WidthPercent(34).Shrink(1).MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
				ui.Text(settings.Language).FontSize(12).Color(p.text)
				w.infoButton(settings.LanguageHelp)
			})
			ui.Select(&w.languagePick, w.languageCodes, w.languageLabel).Width(selectWidth).Label(settings.Language)
		})
	})
}

// workbenchCard declares the workbench card of the General page: the tool window stripes, the
// project colors, the length of a project tree's names and how long a short name stays, where a
// project opens, and the button that puts the layout back as it was.
func (w *window) workbenchCard() {
	p := &w.pal
	settings := &w.text.Settings
	language := w.marketLanguage()
	w.card(settings.Workbench, settings.LayoutHint, func() {
		showStripes := !w.sess.values.HideToolStripes
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(6).Children(func() {
			ui.Part("tool-stripes")
			if ui.Switch(&showStripes, i18n.Shared(language, "desktop.settings.toolStripes")).Changed() {
				w.setHideToolStripes(!showStripes, false)
			}
			w.infoButton(i18n.Shared(language, "desktop.settings.toolStripesHelp"))
		})
		colors := !w.sess.values.HideProjectColors
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(6).Children(func() {
			ui.Part("project-colors")
			if ui.Switch(&colors, i18n.Shared(language, "desktop.settings.projectColors")).Changed() {
				w.sess.values.HideProjectColors = !colors
				if w.ctrl.opts.SetHideProjectColors != nil {
					w.ctrl.opts.SetHideProjectColors(!colors)
				}
			}
			w.infoButton(i18n.Shared(language, "desktop.settings.projectColorsHelp"))
		})
		w.treeNameLimitRow()
		w.treeNameDurationRow()
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(12).Children(func() {
			label := i18n.Shared(language, "desktop.settings.projectOpen")
			ui.Row().WidthPercent(34).Shrink(1).MinWidth(0).Items(ui.Center).Children(func() {
				ui.Text(label).FontSize(12).Color(p.text).Ellipsis()
			})
			// The control writes into the window's own copy, like the language choice.
			w.projectOpenPick = w.sess.values.ProjectOpenDestination
			ui.Part("project-open")
			ui.Select(&w.projectOpenPick, projectOpenDestinations, func(value string) string {
				return projectOpenLabel(language, value)
			}).Width(selectWidth).Label(label)
			if destination := w.projectOpenPick; destination != w.sess.values.ProjectOpenDestination {
				w.sess.values.ProjectOpenDestination = destination
				if w.ctrl.opts.SetProjectOpenDestination != nil {
					w.ctrl.opts.SetProjectOpenDestination(destination)
				}
			}
		})
		ui.Row().FillWidth().Items(ui.Center).Children(func() {
			// Pressing the button is its own confirmation, so it acts at once.
			if ui.Button(settings.ResetLayout).Outline().Clicked() && w.ctrl.opts.ResetLayout != nil {
				w.ctrl.opts.ResetLayout()
			}
		})
	})
}

func (w *window) setCompactMode(compact bool) {
	if w.sess.finished.Load() || w.sess.values.CompactMode == compact {
		return
	}
	w.sess.values.CompactMode = compact
	if set := w.ctrl.opts.SetCompactMode; set != nil {
		set(compact)
	}
}

// appearanceCard holds workbench density and background, independent of the theme.
func (w *window) appearanceCard() {
	settings := &w.text.Settings
	narrow := w.extent-2*contentPad-2*cardPad < 460
	w.card(settings.Appearance, settings.AppearanceHelp, func() {
		compact := w.sess.values.CompactMode
		language := w.marketLanguage()
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(6).Children(func() {
			ui.Part("compact-mode")
			if ui.Switch(&compact, i18n.Shared(language, "desktop.settings.compactMode")).Changed() {
				w.setCompactMode(compact)
			}
			w.infoButton(i18n.Shared(language, "desktop.settings.compactModeHelp"))
		})
		w.workbenchBackgroundRows(narrow)
	})
}

// languageLabel is the word of a language code.
func (w *window) languageLabel(code string) string {
	return w.languageLabels[languageIndex(code)]
}

// The tabs of the Editor page, in the order they are shown. The first is the empty value,
// which is the tab the page opens on.
const (
	editorTabDisplay = ""
	editorTabCode    = "code"
	editorTabTabs    = "tabs"
)

// editorTabValues are the values of the Editor page's tabs, in the order they are shown.
var editorTabValues = [...]string{editorTabDisplay, editorTabCode, editorTabTabs}

// editorTabs are the Editor page's tabs as its tab bar declares them.
func (w *window) editorTabs(language i18n.Language) []segment {
	return []segment{
		{value: editorTabDisplay, label: i18n.Shared(language, "desktop.settings.tabs.display")},
		{value: editorTabCode, label: i18n.Shared(language, "desktop.settings.tabs.code")},
		{value: editorTabTabs, label: i18n.Shared(language, "desktop.settings.tabs.tabs")},
	}
}

// editorPage is the editor page: how the editor draws its text, what it highlights and folds,
// and how an editor group's tabs are laid out, grouped under the tabs that head the page.
func (w *window) editorPage() {
	values := &w.sess.values
	w.tabRowsPick, w.tabOverflowPick = values.EditorTabRows, values.EditorTabOverflow
	w.editorTab = editorTabValues[tabOrder(editorTabValues[:], w.editorTab)]
	tab := w.editorTab
	w.pageHeader(pageEditor, w.editorTabs(w.marketLanguage()), &w.editorTab)
	w.tabScroll(pageEditor, tabOrder(editorTabValues[:], tab), func() {
		switch tab {
		case editorTabDisplay:
			w.syntaxThemeCard()
			w.editorPresentationCard()
			ui.Part("rainbow-settings")
			w.editorRainbowCard()
		case editorTabCode:
			w.semanticHighlightCard()
			w.vimCard()
			ui.Part("folding-settings")
			w.editorFoldingCard()
		case editorTabTabs:
			w.editorTabsCard()
			w.tabLimitCard()
		}
	})
	if w.tabRowsPick != values.EditorTabRows {
		w.setTabRows(w.tabRowsPick, false)
	}
	if w.tabOverflowPick != values.EditorTabOverflow {
		w.setTabOverflow(w.tabOverflowPick, false)
	}
}

// editorTabsCard declares the card that says where an editor group's tabs go when they do not
// all fit, as the IDE's setting does: one row that scrolls, one row whose tabs are squeezed, or
// as many rows as they need. One shared selector presents the three layouts; choosing several
// rows retains the user's last overflow setting.
func (w *window) editorTabsCard() {
	settings := &w.text.Settings
	w.card(settings.EditorTabs, settings.EditorTabsHelp, func() {
		type placement struct{ rows, overflow string }
		pick := placement{w.tabRowsPick, w.tabOverflowPick}
		options := []placement{{"", ""}, {"", TabOverflowSqueeze}, {TabRowsMultiple, w.tabOverflowPick}}
		label := func(option placement) string {
			if option.rows == TabRowsMultiple {
				return settings.TabsMultipleRows
			}
			if option.overflow == TabOverflowSqueeze {
				return settings.TabsSqueeze
			}
			return settings.TabsScroll
		}
		w.settingsRow(settings.TabsShowIn, "", func() {
			ui.Part("tab-layout")
			if ui.Select(&pick, options, label).Width(selectWidth).Label(settings.TabsShowIn).Changed() {
				w.tabRowsPick, w.tabOverflowPick = pick.rows, pick.overflow
			}
		})
	})
}

// semanticHighlightCard declares the switch that turns semantic highlighting off, whose colors
// the editor takes from the language server of the file.
func (w *window) semanticHighlightCard() {
	settings := &w.text.Settings
	semantic := !w.sess.values.DisableSemanticHighlight
	w.card(settings.EditorSemantic, settings.EditorSemanticHelp, func() {
		ui.Part("semantic")
		if ui.Switch(&semantic, settings.SemanticHighlight).Changed() {
			w.setDisableSemanticHighlight(!semantic, false)
		}
	})
}

// footer is the bar along the bottom, after docs/design/build-execution-settings.html:
// Restore Defaults at the leading end, then what Apply would write, then Cancel, Apply and OK.
func (w *window) footer() {
	settings := &w.text.Settings
	language := w.marketLanguage()
	applying := w.apply.active()
	count, targets := w.buildDrafts(language)
	ui.Row().FillWidth().Height(footerHeight).Shrink(0).Background(w.bp.surface).PadX(footerPad).Gap(8).Items(ui.Center).Children(func() {
		ui.Part("restore")
		if w.button(buttonPlain, settings.RestoreDefaults, applying) {
			// Reset is explicit even when an unknown stored value is displayed as the
			// system default. Forward it so the owner's real setting is cleared.
			w.setLanguage("", true)
			w.setTheme("", true)
			w.cancelThemePreview()
			if p := w.themeEditor.current; p != nil && w.ctrl.opts.EditTheme != nil {
				w.sendThemeEdit(core.ThemeCommand{Operation: "resetSelection"}, p)
			}
			w.setTreeNameLimit(defaultTreeNameLimit)
			w.setTreeNameDurationMS(defaultTreeNameDurationMS)
			w.setTabRows("", true)
			w.setTabOverflow("", true)
			w.resetTabLimit()
			w.setDisableSemanticHighlight(false, true)
			w.setDisableAutoCompletion(false)
			w.setVimMode(false, true)
			w.sess.values.HideMarkdownFloatingBar, w.sess.values.MarkdownToolbar = false, false
			if w.ctrl.opts.SetMarkdownBars != nil {
				w.ctrl.opts.SetMarkdownBars(false, false)
			}
			w.sess.values.MarkdownFocusMode, w.sess.values.MarkdownTypewriterMode = false, false
			if w.ctrl.opts.SetMarkdownWritingModes != nil {
				w.ctrl.opts.SetMarkdownWritingModes(false, false)
			}
			w.sess.values.MarkdownNativePreview = false
			if w.ctrl.opts.SetMarkdownNativePreview != nil {
				w.ctrl.opts.SetMarkdownNativePreview(false)
			}
			w.sess.values.MarkdownHeadingNumbers = false
			if w.ctrl.opts.SetMarkdownHeadingNumbers != nil {
				w.ctrl.opts.SetMarkdownHeadingNumbers(false)
			}
			w.sess.values.DisableMarkdownRemoteImages = false
			if w.ctrl.opts.SetDisableMarkdownRemoteImages != nil {
				w.ctrl.opts.SetDisableMarkdownRemoteImages(false)
			}
			w.resetEditorPresentation()
			w.setProcessTermination(ProcessTermination{}, true)
			w.setConsoleEncoding("", true)
			w.resetSteppingFilters()
			w.setTerminalShell("", true)
			w.setTerminalBehavior(TerminalBehavior{}, true)
			w.resetWorkbenchPreferences()
			// A reset also discards an uncommitted draft inside the native view,
			// even if the stored value was already the default.
			w.closeTerminalSettings()
			w.fontEdit = fontEditState{}
			w.setFonts(fontprefs.Default(), true)
			w.setInterfaceWeight(fontprefs.WeightRegular, true)
			w.setHideGitGutter(false, true)
			w.setCompactMode(false)
			w.setHideToolStripes(false, true)
			w.setInlineGitBlame(false, true)
			w.setHideChangeLists(false, true)
			w.setHideParentReferences(false, true)
			w.setGitConsole(core.GitConsolePreferences{}, true)
			w.setAutoUpdateRejectedPush(false)
			w.setGitAutoFetch(false, 0)
			w.resetGitAutoFetchRepos()
			w.resetGitBranchProtection()
		}
		ui.Part("message")
		w.footerMessage(language, applying, count, targets)
		ui.Part("cancel")
		if w.button(buttonPlain, settings.Cancel, applying) {
			w.cancel()
		}
		// Apply writes the drafts of the Build pages and of Language Servers. Other pages apply
		// their own cards, so the footer offers it only on those pages or while drafts wait.
		onBuild := w.sess.page == pageBuild || parents[w.sess.page] == pageBuild || w.sess.page == pageLanguageServers
		ui.Part("apply")
		if (onBuild || count > 0 || applying) && w.button(buttonPlain, i18n.Shared(language, "desktop.buildSettings.apply"), count == 0 || applying) {
			w.startApply(false)
		}
		ui.Part("ok")
		if w.button(buttonPrimary, settings.OK, false) {
			w.accept()
		}
	})
}

// footerMessage is the footer's words between its buttons: that an apply is out, why the last
// one stopped, or how many edits Apply would write and where.
func (w *window) footerMessage(language i18n.Language, applying bool, count int, targets []string) {
	b := &w.bp
	ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
		switch {
		case applying:
			ui.Text(i18n.Shared(language, "desktop.buildSettings.applying")).FontSize(buildSmall).Color(b.sub).Ellipsis()
		case w.apply.failed != nil:
			ui.Icon(icons.CircleX).Size(13, 13).Color(b.err).Shrink(0)
			ui.Text(i18n.SharedFormat(language, "desktop.buildSettings.applyFailed", map[string]string{"reason": toolchainFailureMessage(language, w.apply.failed)})).
				FontSize(buildSmall).Color(b.err).Shrink(1).Ellipsis()
		case count > 0:
			dot(7, b.accent)
			ui.Text(i18n.SharedFormat(language, "desktop.buildSettings.pending", map[string]string{"count": formatCount(count)})).
				FontSize(buildSmall).Weight(gfx.WeightMedium).Color(b.text).Shrink(0)
			separator := i18n.Shared(language, "desktop.buildSettings.listSeparator")
			ui.Text(i18n.SharedFormat(language, "desktop.buildSettings.writes", map[string]string{"targets": strings.Join(targets, separator)})).
				FontSize(buildSmall).Color(b.sub).Shrink(1).Ellipsis()
			ui.Part("help")
			w.infoButton(i18n.Shared(language, "desktop.buildSettings.applyHelp"))
		}
	})
}

// projectOpenLabel is the words of one project open destination.
func projectOpenLabel(language i18n.Language, value string) string {
	switch value {
	case ProjectOpenThisWindow:
		return i18n.Shared(language, "native.thisWindow")
	case ProjectOpenNewWindow:
		return i18n.Shared(language, "native.newWindow")
	}
	return i18n.Shared(language, "desktop.settings.projectOpenAsk")
}
