package settingswindow

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Note: 语言服务器设置页的范围、草稿和 AI 对话，见 .agents/notes/implemented/architecture/2027-01-02-language-server-configuration-and-tuning-scripts.md

const (
	serverLanguageRow = 27
	serverListWidth   = 204
)

// languageServersPage is the languages beside the chosen one's server: which runs, how it starts
// and the files behind both, in the scope the breadcrumb's control picks. The footer's Apply
// writes them with the other drafts.
func (w *window) languageServersPage() {
	l := w.languageServers
	b := &w.bp
	language := w.marketLanguage()
	l.ensureLoaded()
	l.downloads.upstream.ensureLoaded()
	if l.readFailed != nil {
		ui.Column().FillWidth().PadX(buildPagePadX).PadY(buildPagePadTop).Children(func() {
			w.box(boxErr, func(words gfx.Color) {
				boxIcon(icons.CircleX, words)
				boxText(i18n.SharedFormat(language, "desktop.languageServers.loadFailed", map[string]string{"reason": languageServersFailure(language, l.readFailed)}), words)
				ui.Part("retry")
				if w.button(buttonSmall, i18n.Shared(language, "desktop.languageServers.reload"), l.loading) {
					l.beginLoad(false)
				}
			})
		})
		return
	}
	if !l.loaded || len(l.order) == 0 {
		w.toolchainsEmpty(i18n.Shared(language, "desktop.languageServers.loading"))
		return
	}
	ui.Row().FillWidth().Grow(1).Shrink(1).MinHeight(0).Background(b.surface).Children(func() {
		ui.Part("languages")
		ui.Column().Width(serverListWidth).Shrink(0).FillHeight().MinHeight(0).Children(func() {
			ui.Part("toolbar")
			w.serverToolbar(language, l)
			ui.Row().FillWidth().Shrink(0).PadSides(0, 8, 6, 8).Children(func() {
				label := i18n.Shared(language, "desktop.languageServers.search")
				ui.Part("search")
				w.filterField(&l.query, label, label, true)
			})
			ui.Part("list")
			w.serverLanguages(language, l)
			ui.Row().FillWidth().Height(1).Shrink(0).Background(b.line)
			ui.Row().FillWidth().Shrink(0).PadX(12).PadY(5).Children(func() {
				ui.Text(i18n.SharedFormat(language, "desktop.languageServers.count", map[string]string{"count": formatCount(len(l.filteredLanguages()))})).
					FontSize(11).Color(b.sub).Ellipsis()
			})
		})
		ui.Row().Width(1).Shrink(0).FillHeight().Background(b.line)
		if row, ok := l.rows[l.language]; ok {
			ui.Key("server:" + l.language)
			ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().MinHeight(0).PadSides(12, 16, 8, 16).Gap(6).Children(func() {
				l.syncFields()
				w.serverDetail(language, l, row)
			})
		}
	})
}

// serverToolbar acts on the selected language and on its file in the shown scope.
func (w *window) serverToolbar(language i18n.Language, l *languageServersState) {
	draft, readable := l.draft(l.language)
	_, here := draft.Servers[l.target()]
	disabled := l.locked() || l.busy() || !readable || slices.ContainsFunc(l.rows[l.language].Problems, func(p core.ServerConfigurationProblem) bool { return p.Layer == l.layer })
	ui.Row().FillWidth().Shrink(0).PadX(6).PadY(4).Gap(2).Items(ui.Center).Children(func() {
		ui.Part("add")
		if w.iconButton(icons.Plus, i18n.Shared(language, "desktop.languageServers.add"), disabled || l.add.open) {
			l.add = serverAdd{open: true}
			l.tab, l.script = serverTabForm, ""
		}
		ui.Part("remove")
		if w.iconButton(icons.Minus, i18n.Shared(language, "desktop.languageServers.remove"), disabled || !here || strings.Contains(l.target(), ":")) {
			l.remove(l.target())
		}
		ui.Row().Width(1).Height(14).Background(w.bp.line)
		ui.Part("reload")
		if w.iconButton(icons.RefreshCw, i18n.Shared(language, "desktop.languageServers.reloadHelp"), l.busy()) {
			l.beginLoad(true)
		}
		if l.downloads.fetch != nil || l.downloads.upstream.fetch != nil {
			ui.Part("downloads")
			if w.iconButton(icons.Download, i18n.Shared(language, "desktop.languageServers.downloads"), l.busy() || l.locked()) {
				l.downloads.open = !l.downloads.open
				l.tab, l.script, l.add = serverTabForm, "", serverAdd{}
			}
		}
		ui.Part("filter")
		filter := i18n.Shared(language, "desktop.languageServers.configuredOnly")
		if l.configuredOnly {
			filter = i18n.Shared(language, "desktop.languageServers.allLanguages")
		}
		box := ui.Row().Size(26, 26).Radius(4)
		if l.configuredOnly {
			box = box.Background(w.bp.sel)
		}
		box.Children(func() {
			if w.iconButton(icons.ListFilter, filter, false) {
				l.configuredOnly = !l.configuredOnly
			}
		})
	})
}

// projectRefusal is why the open project's configuration cannot be used, empty when it can.
func (l *languageServersState) projectRefusal(language i18n.Language) string {
	switch {
	case l.files.Workspace == "":
		return i18n.Shared(language, "desktop.languageServers.needsProject")
	case !l.files.Trusted:
		return i18n.Shared(language, "desktop.languageServers.needsTrust")
	}
	return ""
}

// changed says whether a file of layer, or of one language in it, has unwritten edits.
func (l *languageServersState) changed(layer, language string) bool {
	for file := range l.dirty {
		if file.layer == layer && (language == "" || file.language == language) {
			return true
		}
	}
	return false
}

// languageServerScopes is the choice of the file set the page edits, at the breadcrumb's end.
func (w *window) languageServerScopes(language i18n.Language, l *languageServersState) {
	refusal := l.projectRefusal(language)
	ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		help := i18n.Shared(language, "desktop.languageServers.scopeHelp")
		if refusal != "" {
			help = refusal
		}
		ui.Part("help")
		w.infoButton(help)
		layer := l.layer
		ui.Part("scopes")
		if w.segmented(&layer, []segment{
			{value: core.ServerLayerGlobal, disabled: l.locked(), label: i18n.Shared(language, "desktop.languageServers.scopeGlobal"), changed: l.changed(core.ServerLayerGlobal, "")},
			{value: core.ServerLayerProject, label: i18n.Shared(language, "desktop.languageServers.scopeProject"), changed: l.changed(core.ServerLayerProject, ""), disabled: refusal != "" || l.locked()},
			{value: core.ServerLayerLocal, label: i18n.Shared(language, "desktop.languageServers.scopeLocal"), changed: l.changed(core.ServerLayerLocal, ""), disabled: refusal != "" || l.locked()},
		}) {
			l.showLayer(layer)
		}
	})
}

// serverLanguages is the list of languages, those with a server first, with what keeps the
// others from having one.
func (w *window) serverLanguages(language i18n.Language, l *languageServersState) {
	b := &w.bp
	shown := l.filteredLanguages()
	if len(shown) == 0 {
		ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadY(50).PadX(20).Items(ui.Center).Children(func() {
			ui.Wrap(i18n.Shared(language, "desktop.languageServers.noMatches")).FontSize(buildSmall).Color(b.faint).TextCenter()
		})
		return
	}
	l.list.Label = func(i int) string {
		if i < 0 || i >= len(shown) {
			return ""
		}
		return l.rows[shown[i]].Name
	}
	at := slices.Index(shown, l.language)
	if l.list.Selected() != at {
		l.list.Select(at)
		if at >= 0 {
			l.list.ScrollIntoView(at)
		}
	}
	ui.List(&l.list, len(shown), func(r ui.ListRow) {
		row := l.rows[shown[r.Index]]
		r.Element.Height(serverLanguageRow).PadSides(0, 12, 0, 14).Gap(8).Items(ui.Center)
		// List also measures the row without a hit identity.
		if !r.ID.IsZero() {
			r.Element.Hover(ui.Look{}.Background(b.hover))
		}
		if r.Selected() {
			r.Element.Background(b.sel)
		}
		r.Element.Children(func() {
			if text := l.texts[serverFile{layer: l.layer, language: row.ID}]; text != nil && text.dirty() {
				ui.Row().Absolute().Left(4).Top((serverLanguageRow-6)/2).Size(6, 6).Radius(3).Background(b.accent)
			}
			ui.Icon(fileicons.ForLanguage(row.FileName, w.dark)).Size(16, 16).Shrink(0)
			ui.Text(row.Name).FontSize(buildFont).Color(b.text).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
			switch {
			case len(row.Problems) > 0:
				ui.Text(i18n.Shared(language, "desktop.languageServers.invalidFile")).FontSize(11).Color(b.err).Shrink(0)
			case row.Server == nil:
				ui.Text(i18n.Shared(language, "desktop.languageServers.unconfigured")).FontSize(11).Color(b.sub).Shrink(0)
			}
		})
	}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Label(titleOf(&w.text.Settings, pageLanguageServers))
	if l.list.Changed() {
		if at := l.list.Selected(); at >= 0 && at < len(shown) {
			l.show(shown[at])
		}
	}
}

// serverDetail is the chosen language: its head, the failures, and the form or one of the files.
func (w *window) serverDetail(language i18n.Language, l *languageServersState, row LanguageServerRow) {
	ui.Part("head")
	w.serverHead(language, l, row)
	if l.failed != nil {
		ui.Part("failed")
		w.box(boxErr, func(words gfx.Color) {
			boxIcon(icons.CircleX, words)
			boxText(languageServersFailure(language, l.failed), words)
		})
	}
	document := l.texts[serverFile{layer: l.layer, language: l.language}]
	if document == nil {
		return
	}
	ui.Part("tabs")
	ui.Column().FillWidth().Shrink(0).Children(func() {
		w.serverTabs(language, l, document)
		ui.Row().FillWidth().Height(1).Shrink(0).Background(w.bp.line)
	})
	if l.tab == serverTabFile {
		ui.Part("file")
		w.serverFileEditor(language, l, row)
		return
	}
	ui.Key("form-scroll:" + l.layer + strconv.FormatBool(l.add.open))
	ui.Scroll().Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 8, 16, 4).Gap(12).Children(func() {
		if _, readable := l.draft(l.language); !readable || slices.ContainsFunc(row.Problems, func(p core.ServerConfigurationProblem) bool { return p.Layer == l.layer }) {
			ui.Part("unreadable")
			w.box(boxErr, func(words gfx.Color) {
				boxIcon(icons.CircleX, words)
				name := filepath.Base(document.document.Path())
				boxText(i18n.SharedFormat(language, "desktop.languageServers.fixFile", map[string]string{"file": name}), words)
				ui.Part("open")
				if w.button(buttonSmall, name, false) {
					l.tab, l.script = serverTabFile, ""
				}
			})
			return
		}
		ui.Part("choices")
		w.serverChoices(language, l, row)
		if l.fields.server != "" && l.fields.server == l.target() {
			ui.Part("form")
			w.serverForm(language, l, row)
		}
	})
}

// Keep the configuration and one script in reach even in the smallest settings window.
// Other scripts share the last tab's menu.
func (w *window) serverTabs(language i18n.Language, l *languageServersState, document *serverText) {
	scripts := l.scripts()
	tabs := []segment{
		{value: serverTabForm, label: i18n.Shared(language, "desktop.languageServers.tabForm")},
		{value: serverTabFile, label: filepath.Base(document.document.Path()), changed: document.dirty()},
	}
	const scriptTab = "script"
	path := l.script
	if len(scripts) > 0 {
		if path == "" {
			path = scripts[0]
		}
		tabs = append(tabs, segment{value: scriptTab, label: filepath.Base(path), tip: path, changed: l.texts[scriptFile(l.layer, path)].dirty()})
	}
	open := l.tab
	if l.script != "" {
		open = scriptTab
	}
	b := &w.bp
	ui.Row().FillWidth().Shrink(0).Gap(4).Items(ui.Center).Children(func() {
		for _, tab := range tabs {
			ui.Key(tab.value)
			selected := open == tab.value
			words, underline := b.sub, gfx.Color{}
			if selected {
				words, underline = b.text, b.accent
			}
			button := ui.ButtonBase(tab.label).Shrink(1).MinWidth(0).Disabled(l.locked())
			if tab.tip != "" {
				button = button.Tooltip(tab.tip)
			}
			if button.Clicked() && !l.locked() {
				l.tab, l.script = tab.value, ""
				if tab.value == scriptTab {
					l.tab, l.script = serverTabFile, path
				}
			}
			button.Children(func() {
				ui.Column().MinWidth(0).Shrink(1).Children(func() {
					ui.Row().MinWidth(0).PadX(8).Height(28).Items(ui.Center).Gap(6).Children(func() {
						ui.Text(tab.label).FontSize(buildFont).Weight(gfx.WeightMedium).Color(words).Shrink(1).MinWidth(0).Ellipsis()
						if tab.changed {
							dot(6, b.accent)
						}
					})
					ui.Row().FillWidth().Height(2).Background(underline)
				})
			})
		}
		if len(scripts) > 1 {
			label := i18n.Shared(language, "desktop.languageServers.script")
			ui.Part("scripts")
			anchor := ui.Button(label).Icon(icons.ChevronDown).IconOnly().Ghost().Size(24, 24).Shrink(0).Tooltip(label).Disabled(l.locked())
			if anchor.Clicked() {
				l.scriptMenu = !l.scriptMenu
			}
			ui.Menu(anchor, &l.scriptMenu, func(menu *ui.MenuItems) {
				for _, script := range scripts {
					if menu.Item(script).Clicked() {
						l.tab, l.script = serverTabFile, script
					}
				}
			})
		}
	})
}

// serverHead names the language, the server in use and the way to an agent.
func (w *window) serverHead(language i18n.Language, l *languageServersState, row LanguageServerRow) {
	b := &w.bp
	ui.Row().FillWidth().Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		ui.Icon(fileicons.ForLanguage(row.FileName, w.dark)).Size(20, 20).Shrink(0)
		ui.Text(row.Name).FontSize(buildHeading).Weight(gfx.WeightSemibold).Color(b.text).MinWidth(0).Shrink(1).Ellipsis()
		words := i18n.Shared(language, "desktop.languageServers.unconfigured")
		if row.Server != nil {
			name, _ := w.serverIdentity(row.ID, *row.Server)
			words = i18n.SharedFormat(language, "desktop.languageServers.running", map[string]string{"server": name})
		}
		ui.Text(words).FontSize(buildSmall).Color(b.sub).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
		tip := i18n.Shared(language, "desktop.languageServers.askAgent")
		refusal := l.projectRefusal(language)
		switch {
		case refusal != "":
		case !l.files.AgentReady:
			refusal = i18n.Shared(language, "desktop.languageServers.askAgentUnavailable")
		case l.hasChanges():
			refusal = i18n.Shared(language, "desktop.languageServers.askAgentDraft")
		}
		if refusal != "" {
			tip = refusal
		}
		ui.Part("agent")
		if ui.Button(i18n.Shared(language, "desktop.languageServers.askAgentLabel")).Icon(icons.Sparkles).Outline().Shrink(0).Height(28).Tooltip(tip).Disabled(refusal != "" || l.asking || l.loading).Clicked() {
			l.ask(row)
		}
	})
}

// serverSection aligns the group headings with the form and leaves the fields unboxed.
func (w *window) serverSection(title, help string, closed *bool, body func()) {
	ui.Column().FillWidth().MinWidth(0).Gap(6).Shrink(0).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			if closed == nil {
				ui.Text(title).FontSize(buildFont).Weight(gfx.WeightSemibold).Color(w.bp.text).Shrink(1).MinWidth(0).Ellipsis()
			} else {
				ui.Part("toggle")
				button := ui.ButtonBase(title).Gap(4).Items(ui.Center).Shrink(1).MinWidth(0).Height(20)
				if button.Clicked() {
					*closed = !*closed
				}
				button.Children(func() {
					chevron := icons.ChevronDown
					if *closed {
						chevron = icons.ChevronRight
					}
					ui.Icon(chevron).Size(12, 12).Shrink(0).Color(w.bp.sub)
					ui.Text(title).FontSize(buildFont).Weight(gfx.WeightSemibold).Color(w.bp.text).MinWidth(0).Shrink(1).Ellipsis()
				})
			}
			if help != "" {
				ui.Part("info")
				w.infoButton(help)
			}
		})
		if closed == nil || !*closed {
			body()
		}
	})
}

// serverChoices are the servers of the language as radio rows, then the row that adds one.
func (w *window) serverChoices(language i18n.Language, l *languageServersState, row LanguageServerRow) {
	draft, _ := l.draft(row.ID)
	fallback := i18n.Shared(language, "desktop.languageServers.none")
	if row.Fallback != nil {
		fallback, _ = w.serverIdentity(row.ID, *row.Fallback)
	}
	automatic := i18n.SharedFormat(language, "desktop.languageServers.automatic", map[string]string{"server": fallback})
	if row.FallbackChosen {
		automatic = i18n.SharedFormat(language, "desktop.languageServers.inherited", map[string]string{"server": fallback})
	}
	used := func(key string) {
		if row.Server != nil && row.Server.Key == key && key != l.target() {
			w.tag(tagGreen, i18n.Shared(language, "desktop.buildSettings.inUse"))
		}
	}
	w.serverSection(titleOf(&w.text.Settings, pageLanguageServers), i18n.Shared(language, "desktop.languageServers.serversHelp"), nil, func() {
		ui.Column().FillWidth().MinWidth(0).PadX(4).Children(func() {
			if len(row.Form.Servers) > 0 {
				ui.Part("automatic")
				if w.serverOption(automatic, "", draft.Server == "", l.locked() || l.busy(), nil) {
					l.choose(row.ID, "")
				}
			}
			listed := draft.Server == ""
			for _, server := range row.Form.Servers {
				listed = listed || server.Key == draft.Server
				ui.Key("option:" + server.Key)
				name, icon := w.serverIdentity(row.ID, server)
				if w.serverOption(name, icon, server.Key == draft.Server, l.locked() || l.busy(), func() {
					used(server.Key)
					if server.Kind != core.ServerKindCustom {
						if server.Key == l.target() && row.Form.Overrides.Command == "" {
							w.serverCommandStatus(language, row.ID, server)
						}
						return
					}
					w.tag(tagPlain, i18n.Shared(language, "desktop.languageServers.custom"))
				}) {
					l.choose(row.ID, server.Key)
				}
			}
			if !listed {
				ui.Part("missing")
				w.serverOption(i18n.SharedFormat(language, "desktop.languageServers.unavailable", map[string]string{"server": draft.Server}), "", true, true, nil)
			}
		})
		if !l.add.open && len(row.Form.Servers) > 0 && (l.downloads.fetch != nil || l.downloads.upstream.fetch != nil) {
			ui.Part("alternatives")
			w.serverAlternatives(language, &l.downloads, row.ID)
		}
		if !l.add.open && (len(row.Form.Servers) == 0 || l.downloads.open) {
			ui.Part("language-support")
			ui.Column().FillWidth().MinWidth(0).Gap(4).Children(func() { w.serverSupport(language, row.LanguageServerLanguage) })
		}
		if len(row.Form.Servers) == 0 && !l.add.open {
			ui.Part("add-server")
			if ui.Button(i18n.Shared(language, "desktop.languageServers.add")).Icon(icons.Plus).Ghost().Small().Disabled(l.locked() || l.busy()).Clicked() {
				l.add = serverAdd{open: true}
			}
		}
		if l.add.open {
			ui.Part("create")
			w.serverAddRow(language, l)
		}
	})
}

// Keep the names discoverable once the first server has been configured.
func (w *window) serverAlternatives(language i18n.Language, downloads *serverDownloads, id string) {
	label := i18n.Shared(language, "desktop.languageServers.more")
	button := ui.ButtonBase(label).FillWidth().Height(28).Gap(8).PadX(8).Items(ui.Center).Justify(ui.Start).Hover(ui.Look{}.Background(w.bp.hover))
	if button.Clicked() {
		downloads.open = !downloads.open
	}
	button.Children(func() {
		chevron := icons.ChevronRight
		if downloads.open {
			chevron = icons.ChevronDown
		}
		ui.Icon(chevron).Size(12, 12).Shrink(0).Color(w.bp.sub)
		ui.Text(label).FontSize(buildFont).Color(w.bp.text).Shrink(0)
		if names := downloads.upstream.summaries[id]; !downloads.open && names != "" {
			ui.Text(names).FontSize(buildSmall).Color(w.bp.sub).Shrink(1).MinWidth(0).Ellipsis().EllipsisTooltip(true)
		}
	})
}

// serverOption is one radio row, with what trailing declares at its end. It reports a press.
func (w *window) serverOption(label, icon string, on, disabled bool, trailing func()) bool {
	b := &w.bp
	pressed := false
	line := ui.Row().FillWidth().MinWidth(0).Height(28).PadX(8).Gap(8).Radius(4).Items(ui.Center)
	if on {
		line = line.Background(b.sel)
	}
	line.Children(func() {
		ui.Part("choice")
		box := ui.ButtonBase(label).Grow(1).Shrink(1).MinWidth(0).FillHeight().Gap(8).Items(ui.Center).Justify(ui.Start).Disabled(disabled)
		pressed = box.Clicked() && !on && !disabled
		box.Children(func() {
			ring := b.faint
			if on {
				ring = b.accent
			}
			ui.Row().Size(14, 14).Shrink(0).Radius(7).Border(1.5, ring).Center().Children(func() {
				if on {
					dot(6, b.accent)
				}
			})
			if logo, ok := w.marketIcons.lookup(icon, nil); ok {
				ui.Icon(logo).Size(16, 16).Shrink(0)
			}
			ui.Text(label).FontSize(buildFont).Color(b.text).Shrink(1).MinWidth(0).Ellipsis()
		})
		if trailing != nil {
			trailing()
		}
	})
	return pressed
}

// serverAddRow is the link that opens the fields of a server of the user's own.
func (w *window) serverAddRow(language i18n.Language, l *languageServersState) {
	busy := l.locked() || l.busy()
	ui.Column().FillWidth().MinWidth(0).PadX(8).PadY(6).Gap(6).Children(func() {
		ui.Row().FillWidth().MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
			var submitted bool
			for _, each := range []struct {
				part, label string
				value       *string
			}{
				{"name", i18n.Shared(language, "desktop.languageServers.name"), &l.add.name},
				{"program", i18n.Shared(language, "desktop.languageServers.program"), &l.add.program},
			} {
				ui.Row().Grow(1).Basis(0).MinWidth(0).Children(func() {
					ui.Part(each.part)
					submitted = w.editableField(each.value, each.label, each.label, false, busy).Submitted() || submitted
				})
			}
			ui.Part("help")
			w.infoButton(i18n.Shared(language, "desktop.languageServers.addHelp"))
			ui.Part("create")
			if w.button(buttonSmall, i18n.Shared(language, "desktop.languageServers.create"), busy) || submitted {
				l.submitServer(language)
			}
			ui.Part("cancel")
			if w.button(buttonLinkSmall, w.text.Settings.Cancel, busy) {
				l.add = serverAdd{}
			}
		})
		if l.add.problem != "" {
			ui.Wrap(l.add.problem).FontSize(buildSmall).Color(w.bp.err)
		}
	})
}

// serverForm edits the entry of the server the scope gets: what it starts with, its workspace
// configuration and its tuning script.
func (w *window) serverForm(language i18n.Language, l *languageServersState, row LanguageServerRow) {
	b := &w.bp
	f := &l.fields
	changed := false
	// An empty field shows the value the server gets without it.
	inherited := row.Form.Overrides
	if row.Form.Server == nil || row.Form.Server.Key != f.server {
		inherited = core.ServerOverrides{}
	}
	plugin := ""
	if strings.Contains(f.server, ":") {
		plugin = i18n.Shared(language, "desktop.languageServers.byPlugin")
	}
	placeholder := func(value string) string {
		if value != "" {
			return value
		}
		return plugin
	}
	var arguments string
	if inherited.Arguments != nil {
		arguments = strings.Join(*inherited.Arguments, "\n")
	}
	object := func(value map[string]any) string {
		if len(value) == 0 {
			return `{ "key": "value" }`
		}
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			// log-exempt: 占位文字取自已解析的 JSON，编码失败只影响占位显示。
			return placeholder("")
		}
		return string(data)
	}
	field := func(part, label string, which int, hint string) {
		ui.Part(part)
		ui.Column().FillWidth().MinWidth(0).Gap(4).Children(func() {
			if which == serverScript || which == serverInterpreter {
				ui.Text(label).FontSize(buildSmall).Color(b.text)
			}
			switch which {
			case serverOptions:
				l.optionsJSON.bind(w, &f.values[which])
			case serverWorkspace:
				l.workspaceJSON.bind(w, &f.values[which])
			}
			var box ui.Box
			switch which {
			case serverArguments, serverEnvironment:
				box = ui.TextArea(&f.values[which], label, hint, ui.ShowScrollbar()).AutoGrow(4).MinHeight(32)
			case serverOptions, serverWorkspace:
				box = ui.TextArea(&f.values[which], label, hint, ui.ShowScrollbar()).AutoGrow(8).MinHeight(76)
			default:
				box = ui.TextField(&f.values[which], label, hint).Height(30)
			}
			if box.FillWidth().FontSize(buildMono).Mono().Disabled(l.saving || l.loading || l.editing && !l.editFields).Changed() {
				changed = true
			}
		})
	}
	body := func(declare func()) func() {
		return func() {
			ui.Column().FillWidth().MinWidth(0).PadX(8).Gap(8).Children(declare)
		}
	}
	if f.problem != "" {
		ui.Part("problem")
		w.box(boxErr, func(words gfx.Color) {
			boxIcon(icons.CircleX, words)
			boxText(f.problem, words)
			ui.Part("revert")
			if w.button(buttonSmall, i18n.Shared(language, "desktop.languageServers.revert"), l.busy()) {
				l.fields = serverFields{}
				l.syncFields()
			}
		})
	}
	ui.Part("launch")
	w.serverSection(i18n.Shared(language, "desktop.languageServers.launch"), i18n.Shared(language, "desktop.languageServers.launchHelp"), &l.launchClosed, body(func() {
		launchRow := func(part, label string, which int, hint string) {
			ui.Part(part)
			ui.Row().FillWidth().MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
				width := float32(96)
				if language == i18n.Chinese {
					width = 72
				}
				ui.Text(label).Width(width).Shrink(0).FontSize(buildSmall).Color(b.sub).Ellipsis()
				ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
					field("field", label, which, hint)
				})
				if which == serverProgram {
					ui.Part("browse")
					browse := i18n.Shared(language, "desktop.languageServers.browse")
					if w.iconButton(icons.FolderOpen, browse, l.busy()) {
						paths, err := app.OpenFiles(app.OpenFileOptions{Title: browse})
						switch {
						case errors.Is(err, app.ErrCanceled):
						case err != nil:
							w.reportEssentialsFailure("language_server_program_pick", err)
							l.failed = err
						case len(paths) > 0:
							f.values[serverProgram].SetText(paths[0])
							changed = true
						}
					}
				}
			})
		}
		launchRow("executable", i18n.Shared(language, "desktop.languageServers.program"), serverProgram, placeholder(inherited.Command))
		if arguments == "" && plugin == "" {
			arguments = i18n.Shared(language, "desktop.languageServers.argumentHint")
		}
		launchRow("arguments", i18n.Shared(language, "desktop.languageServers.arguments"), serverArguments, placeholder(arguments))
		environment := environmentLines(inherited.Environment)
		if environment == "" {
			environment = "NAME=value"
		}
		launchRow("environment", i18n.Shared(language, "desktop.languageServers.environment"), serverEnvironment, environment)
	}))
	ui.Part("json")
	ui.Column().FillWidth().MinWidth(0).PadX(8).Gap(6).Children(func() {
		initLabel := i18n.Shared(language, "desktop.languageServers.initializationOptions")
		workspaceLabel := i18n.Shared(language, "desktop.languageServers.workspaceConfiguration")
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			w.segmented(&l.optionsTab, []segment{{value: "", label: initLabel}, {value: "workspace", label: workspaceLabel}})
			ui.Part("help")
			if l.optionsTab == "workspace" {
				w.infoButton(i18n.Shared(language, "desktop.languageServers.workspaceHelp"))
			} else {
				w.infoButton(i18n.Shared(language, "desktop.languageServers.initHelp"))
			}
		})
		which, label, value := serverOptions, initLabel, inherited.InitializationOptions
		if l.optionsTab == "workspace" {
			which, label, value = serverWorkspace, workspaceLabel, inherited.WorkspaceConfiguration
		}
		text := f.values[which].Text()
		hint := ""
		if text == "" {
			hint = object(value)
		}
		ui.KeyInt(which)
		field("json", label, which, hint)
	})
	ui.Part("script")
	w.serverSection(i18n.Shared(language, "desktop.languageServers.script"), i18n.Shared(language, "desktop.languageServers.scriptHelp"), &l.scriptClosed, body(func() {
		ui.Row().FillWidth().MinWidth(0).Gap(8).Items(ui.End).Children(func() {
			ui.Part("path")
			ui.Column().Grow(2).Basis(0).MinWidth(0).Children(func() {
				field("field", i18n.Shared(language, "desktop.languageServers.scriptPath"), serverScript, "scripts/"+row.ID+".py")
			})
			ui.Part("interpreter")
			ui.Column().Grow(1).Basis(0).MinWidth(0).Children(func() {
				field("field", i18n.Shared(language, "desktop.languageServers.scriptInterpreter"), serverInterpreter, "python3")
			})
			text := l.texts[scriptFile(l.layer, strings.TrimSpace(f.values[serverScript].Text()))]
			label := i18n.Shared(language, "desktop.languageServers.scriptCreate")
			if text != nil && (text.document.Exists() || text.create) {
				label = i18n.Shared(language, "desktop.languageServers.scriptEdit")
			}
			ui.Part("open")
			if w.button(buttonPlain, label, text == nil || l.writing() || f.problem != "") {
				l.openScript()
			}
		})
	}))
	if changed {
		f.pending = true
		ui.Canvas().RequestFrame()
	}
}

// serverFileEditor is the text of the chosen language's file, or of a script it names.
func (w *window) serverFileEditor(language i18n.Language, l *languageServersState, row LanguageServerRow) {
	text := l.shown()
	if text == nil {
		l.script = ""
		if text = l.shown(); text == nil {
			return
		}
	}
	ui.Row().FillWidth().MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
		path := text.document.Path()
		if relative, err := filepath.Rel(l.files.Workspace, path); l.layer != core.ServerLayerGlobal && err == nil {
			path = relative
		}
		directory, filename := filepath.Split(path)
		ui.Row().MinWidth(0).Shrink(1).Items(ui.Center).Children(func() {
			ui.Text(directory).FontSize(buildMono).Mono().Color(w.bp.sub).Shrink(1).MinWidth(0).Ellipsis()
			ui.Text(filename).FontSize(buildMono).Mono().Color(w.bp.text).Shrink(0).MaxWidth(148).Ellipsis()
		})
		ui.Part("help")
		w.infoButton(i18n.Shared(language, "desktop.languageServers.filesHelp"))
		ui.Spacer()
		if l.script == "" {
			ui.Part("format")
			if w.button(buttonSmall, i18n.Shared(language, "desktop.languageServers.format"), l.busy() || text.field.Text() == "") {
				l.edit(l.language)
			}
		}
		ui.Part("revert")
		if w.button(buttonSmall, i18n.Shared(language, "desktop.languageServers.revert"), l.busy() || !text.dirty()) {
			text.set(text.document.Text)
			if text.create {
				text.create, l.script = false, ""
			}
			l.failed = nil
			l.track(text)
			l.preview(l.language)
		}
	})
	if text = l.shown(); text == nil {
		return
	}
	for _, problem := range row.Problems {
		if problem.Layer != l.layer || l.script != "" {
			continue
		}
		ui.Wrap(serverProblemWords(language, problem)).FontSize(buildSmall).Color(w.bp.err)
	}
	if l.script == "" {
		l.fileJSON.bind(w, &text.field)
	}
	ui.Key(l.layer + "\x00" + l.language + "\x00" + l.script)
	if ui.TextArea(&text.field, text.document.Path(), "", ui.ShowScrollbar()).FillWidth().Grow(1).Shrink(1).MinHeight(0).FontSize(buildFont).Mono().Disabled(l.busy()).Changed() {
		l.failed = nil
		l.track(text)
		if l.script == "" {
			l.preview(l.language)
		}
	}
}
