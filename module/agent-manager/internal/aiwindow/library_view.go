package aiwindow

import (
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

// The Library page's metrics, after the design.
const (
	// libraryRowHeight is the height of an instruction set's row and of an agent's row under the sets.
	libraryRowHeight = 60
	// glyphSize is the side of the tile an instruction row's icon sits on.
	glyphSize = 32
	// itemRowHeight is the height of the row of an MCP server, a skill or a hook, in the library and
	// among what agents hold outside it; itemGlyphSize is the side of its icon's tile, itemTagHeight the
	// height of its tags.
	itemRowHeight, itemGlyphSize, itemTagHeight = 50, 26, 17
	// pickSlot is the side of the room of the checkbox at the start of an item's row, itemInset how
	// far the row's contents start from the card's edge.
	pickSlot, itemInset = 18, 14
	// chipSize is the side of an agent's switch on an item's row. The switches lie chipFan apart
	// once the pointer is on them, and stacked, chipStack from the start of one to the start of the
	// next.
	chipSize, chipFan, chipStack = 24, 3, 16
	// openIndent is how far an open row's editor sits from the card's edge: under the row's
	// name, past its icon.
	openIndent = 56
	// dialogWidth is the width of the server and hook dialogs, confirmWidth of a confirmation.
	dialogWidth  = 520
	confirmWidth = 420
	// serverDialogBodyHeight is the most the server dialog's fields take before they scroll, so its
	// title and buttons fit the window at its smallest height.
	serverDialogBodyHeight = 380
	// eventsWidth is the widest a row of the hook dialog's event names grows.
	eventsWidth = 470
)

// itemCategory is the kind of library item a row's agent switches turn on.
type itemCategory uint8

const (
	categoryServers itemCategory = iota
	categoryHooks
	categorySkills
	categorySubagents
	categoryCommands
	categoryRules
	categoryEnvironment
)

// libraryTabName is the name of a tab of the Library page.
func (w *window) libraryTabName(tab libraryTab) string {
	switch tab {
	case libraryServers:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.servers")
	case librarySkills:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.skills")
	case libraryHooks:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks")
	case libraryEnvironment:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.environment")
	}
	if documents, ok := tabDocuments(tab); ok {
		return documentsName(w.lang, documents)
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.instructions")
}

// libraryPage is the Library page: what keeps agents out of it, then the category the sidebar
// shows.
func (w *window) libraryPage() {
	l := &w.model.library
	if l.err != "" {
		ui.Part("error")
		w.errorBanner(l.err, w.model.loadLibrary)
	}
	if l.notice != "" {
		ui.Part("notice")
		w.noticeBanner(l.notice, func() { l.notice = "" })
	}
	if !l.answered {
		if l.loading {
			w.skeleton(4, libraryRowHeight)
		}
		return
	}
	if len(l.view.Agents) == 0 {
		w.aside(i18n.Shared(w.lang, "desktop.aiWindow.library.noAgents"))
	} else {
		w.agentNotes()
	}
	documents, isDocuments := tabDocuments(l.tab)
	switch {
	case isDocuments:
		w.documentsTab(documents)
	case l.tab == libraryServers:
		w.serversTab()
	case l.tab == librarySkills:
		w.skillsTab()
	case l.tab == libraryHooks:
		w.hooksTab()
	case l.tab == libraryEnvironment:
		w.environmentTab()
	default:
		w.instructionsTab()
	}
}

// libraryHeaderTools is the button that shows the library's own folder in the system's file
// manager: the directory Core keeps library.json, the library's skills and the backups of its
// changes in, as its read gives it.
func (w *window) libraryHeaderTools() {
	directory := w.model.library.view.Directory
	if directory == "" || w.model.opts.Reveal == nil {
		return
	}
	label := i18n.Shared(w.lang, "desktop.aiWindow.library.openFolder")
	ui.Part("folder")
	if w.iconButton(icons.FolderOpen, label, false) {
		ui.After(func() { w.model.reveal(directory) })
	}
}

// noticeBanner says why the latest change failed, by its code, with a button that puts it away.
func (w *window) noticeBanner(code string, dismiss func()) {
	p := &w.pal
	ui.Row().FillWidth().PadSides(6, 6, 6, 12).Gap(8).Radius(10).Background(p.redSoft).Items(ui.Center).Children(func() {
		ui.Icon(icons.CircleAlert).Size(14, 14).Color(p.red).Shrink(0)
		ui.Wrap(w.failureText(code)).FontSize(12).Color(p.fg).Grow(1).Shrink(1).MinWidth(0)
		ui.Part("dismiss")
		if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.dismiss"), false) {
			ui.After(dismiss)
		}
	})
}

// agentNotes name the agents the page cannot change: those whose plugin does not ask to, and
// those whose files could not be read.
func (w *window) agentNotes() {
	var ungranted, unread []string
	for _, agent := range w.model.library.view.Agents {
		switch {
		case !agent.MayConfigure:
			ungranted = append(ungranted, w.libraryName(agent))
		case agent.ReadError != "":
			unread = append(unread, w.libraryName(agent))
		}
	}
	separator := i18n.Shared(w.lang, "desktop.aiWindow.library.separator")
	if len(ungranted) > 0 {
		w.aside(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.notGranted", map[string]string{"agents": strings.Join(ungranted, separator)}))
	}
	if len(unread) > 0 {
		w.aside(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.unread", map[string]string{"agents": strings.Join(unread, separator)}))
	}
}

// aside is a faint sentence between the page's sections.
func (w *window) aside(text string) {
	ui.Wrap(text).FontSize(11.5).Color(w.pal.faint).LineHeight(17).FillWidth().PadX(2)
}

// libraryName is the name of a library agent: the catalog's, else the one Core answered.
func (w *window) libraryName(agent agents.LibraryAgent) string {
	if catalog, ok := w.model.agent(agent.Agent); ok && catalog.Name != "" {
		return catalog.Name
	}
	if agent.DisplayName != "" {
		return agent.DisplayName
	}
	return w.agentName(agent.Agent)
}

// agentLabel is the name of the library agent of key.
func (w *window) agentLabel(key string) string {
	if agent, ok := w.model.library.libraryAgent(key); ok {
		return w.libraryName(agent)
	}
	return w.agentName(key)
}

// glyph is the tile an item's icon sits on at the start of its row.
func (w *window) glyph(icon gfx.Icon) {
	p := &w.pal
	ui.Row().Size(glyphSize, glyphSize).Shrink(0).Radius(8).Background(p.pill).Center().Children(func() {
		ui.Icon(icon).Size(16, 16).Color(p.fg2).Shrink(0)
	})
}

// itemGlyph is the tile an item's icon sits on at the start of its row on the servers, skills and
// hooks tabs.
func (w *window) itemGlyph(icon gfx.Icon) {
	p := &w.pal
	ui.Row().Size(itemGlyphSize, itemGlyphSize).Shrink(0).Radius(7).Background(p.pill).Center().Children(func() {
		ui.Icon(icon).Size(14, 14).Color(p.fg2).Shrink(0)
	})
}

// rowTag is a tag on an item's row, smaller than a page's.
func (w *window) rowTag(text string, tone tagTone) ui.Box {
	return w.taggedAt(text, tone, false, itemTagHeight, 10.5)
}

// rowCodeTag is a tag on an item's row whose text is typed as code.
func (w *window) rowCodeTag(text string, tone tagTone) ui.Box {
	return w.taggedAt(text, tone, true, itemTagHeight, 10.5)
}

// itemText is an item's name over the line under it: the name in the page's type, set off by
// weight, then the tags tags declares, and the line, a command or a path in a fixed-width type when
// mono.
func (w *window) itemText(name string, tags func(), sub string, mono bool) {
	p := &w.pal
	ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text(name).FontSize(13.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			if tags != nil {
				tags()
			}
		})
		if sub != "" {
			line := ui.Text(sub).FontSize(12).Color(p.muted).Ellipsis().FillWidth()
			if mono {
				line.Mono().FontSize(11)
			}
		}
	})
}

// field is a labelled control of a dialog or an editor: the label over what control declares.
func (w *window) field(label string, control func()) {
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Text(label).FontSize(11.5).Weight(gfx.WeightMedium).Color(w.pal.fg2)
		control()
	})
}

// homeText shows every path in a command line under the user's home directory with ~, so the
// window never shows the user's name.
func (w *window) homeText(text string) string {
	home := w.ctrl.opts.Home
	if home == "" || text == "" {
		return text
	}
	if strings.Contains(home, `\`) {
		text = replaceHomeInText(text, home, `\`)
		return replaceHomeInText(text, strings.ReplaceAll(home, `\`, "/"), "/")
	}
	return replaceHomeInText(text, home, "/")
}

func replaceHomeInText(text, home, separator string) string {
	if text == home {
		return "~"
	}
	text = strings.ReplaceAll(text, home+separator, "~"+separator)
	if rest, ok := strings.CutSuffix(text, " "+home); ok {
		text = rest + " ~"
	}
	return text
}

// problemText says in words what keeps a draft or a dialog from being saved, by its key.
func (w *window) problemText(key string) string {
	switch key {
	case "desktop.aiWindow.library.problem.full":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.full")
	case "desktop.aiWindow.library.problem.name":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.name")
	case "desktop.aiWindow.library.problem.setText":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.setText")
	case "desktop.aiWindow.library.problem.extra":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.extra")
	case "desktop.aiWindow.library.problem.command":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.command")
	case "desktop.aiWindow.library.problem.args":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.args")
	case "desktop.aiWindow.library.problem.tooLong":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.tooLong")
	case "desktop.aiWindow.library.problem.url":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.url")
	case "desktop.aiWindow.library.problem.nameTaken":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.nameTaken")
	case "desktop.aiWindow.library.problem.event":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.event")
	case "desktop.aiWindow.library.problem.hookCommand":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.hookCommand")
	case "desktop.aiWindow.library.problem.timeout":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.timeout")
	case "desktop.aiWindow.library.problem.noSet":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.noSet")
	case "desktop.aiWindow.library.problem.variableName":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.variableName")
	case "desktop.aiWindow.library.problem.variableTaken":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.variableTaken")
	case "desktop.aiWindow.library.problem.variables":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.variables")
	case "desktop.aiWindow.library.problem.variableValue":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.variableValue")
	case "desktop.aiWindow.library.problem.note":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.note")
	case "desktop.aiWindow.library.problem.disabledTools":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.disabledTools")
	case "desktop.aiWindow.library.problem.pasteEmpty":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.pasteEmpty")
	case "desktop.aiWindow.library.problem.pasteTooLarge":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.pasteTooLarge")
	case "desktop.aiWindow.library.problem.pastedRows":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.pastedRows")
	case "desktop.aiWindow.library.problem.pastedNone":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.problem.pastedNone")
	}
	return ""
}

// transportName is the name of a server's transport.
func (w *window) transportName(transport string) string {
	switch transport {
	case "http":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.transport.http")
	case "sse":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.transport.sse")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.transport.stdio")
}

// serverIcon is the icon of a server's row: a terminal for a command, a link for a URL.
func serverIcon(transport string) gfx.Icon {
	if transport == "stdio" {
		return icons.Terminal
	}
	return icons.Link2
}

// serverLine is the line under a server's name: the command it runs, or its URL.
func (w *window) serverLine(transport, command string, args []string, url string) string {
	if transport != "stdio" {
		return url
	}
	return w.homeText(strings.TrimSpace(command + " " + strings.Join(args, " ")))
}

// firstLine is the first line of text that holds more than spaces.
func firstLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// Agent switches.

// chipShown says an agent has a switch on the rows of category: its plugin may change its files
// and names one for the category, or its files could not be read.
func chipShown(category itemCategory, agent agents.LibraryAgent) bool {
	switch {
	case !agent.MayConfigure:
		return false
	case agent.ReadError != "":
		return true
	case category == categorySkills:
		return agent.Skills != nil
	case category == categoryHooks:
		return agent.Targets != nil && agent.Targets.Hooks
	case category == categoryEnvironment:
		return variablesUsable(agent)
	}
	if documents, ok := categoryDocuments(category); ok {
		return agent.Documents(documents) != nil
	}
	return agent.Targets != nil && agent.Targets.MCPServers
}

// chipTip is what an agent's switch says in its tooltip, and whether a click changes something.
// reason is the code Core gives for an item the agent cannot take, which a hook's tip says in words.
func (w *window) chipTip(category itemCategory, agent agents.LibraryAgent, state, reason string) (string, bool) {
	name := w.libraryName(agent)
	unread := agent.ReadError != "" || (category == categorySkills && agent.Skills != nil && agent.Skills.Error != "")
	known := state == agents.ItemOn || state == agents.ItemOff || state == agents.ItemConflict || state == agents.ItemUnsupported
	switch {
	case unread || !known:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.unread", map[string]string{"agent": name}), false
	case category != categorySkills && !agent.Editable:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.notEditable", map[string]string{"agent": name}), false
	case state == agents.ItemOn:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.on", map[string]string{"agent": name}), true
	case state == agents.ItemOff:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.off", map[string]string{"agent": name}), true
	case state == agents.ItemConflict && category == categoryServers:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverConflict", map[string]string{"agent": name}), true
	case state == agents.ItemConflict:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.skillConflict", map[string]string{"agent": name}), false
	case category == categoryHooks && reason == "agentLibrary.hooksNotDeclared":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.hookNotDeclared", map[string]string{"agent": name}), false
	case category == categoryHooks && reason == "agentLibrary.unsupportedMatcher":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.hookUnsupportedMatcher", map[string]string{"agent": name}), false
	case category == categoryHooks:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.hookUnsupported", map[string]string{"agent": name}), false
	}
	return w.serverBlockedTip(name, reason), false
}

// serverBlockedTip says why the library's server cannot go into an agent, by the reason Core gives.
func (w *window) serverBlockedTip(agent, reason string) string {
	switch reason {
	case "agentLibrary.transportUnsupported":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverTransport", map[string]string{"agent": agent})
	case "agentLibrary.fieldUnsupported":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverField", map[string]string{"agent": agent})
	case "agentLibrary.valueMissing":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverValueMissing", map[string]string{"agent": agent})
	case "agentLibrary.serverOff":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverOff", map[string]string{"agent": agent})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverUnsupported", map[string]string{"agent": agent})
}

// serverChipTip is an agent's switch on a server's row: what chipTip says, why a server of the
// name the agent holds cannot be replaced, and the fields of the server the agent does not keep.
func (w *window) serverChipTip(agent agents.LibraryAgent, state string, detail agents.ItemDetail) (string, bool) {
	tip, usable := w.chipTip(categoryServers, agent, state, detail.Reason)
	if state == agents.ItemConflict && detail.Reason != "" {
		tip, usable = w.serverBlockedTip(w.libraryName(agent), detail.Reason), false
	}
	if len(detail.UnsupportedFields) > 0 && agent.ReadError == "" {
		tip += "\n" + i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverFieldsLeft", map[string]string{"fields": w.serverFieldNames(detail.UnsupportedFields)})
	}
	return tip, usable
}

// serverFieldNames names the server fields of a plugin's configuration.mcpServers.fields, in their
// order; a field Lithe has no words for is named as Core gives it.
func (w *window) serverFieldNames(fields []string) string {
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		switch field {
		case "environment":
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.variablesEnvironment"))
		case "headers":
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.variablesHeaders"))
		case "enabled":
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.fieldEnabled"))
		case "disabledTools":
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.disabledTools"))
		case "startupTimeout":
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.startupTimeout"))
		case "callTimeout":
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.callTimeout"))
		default:
			names = append(names, field)
		}
	}
	return strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator"))
}

// MCP servers.

// serversTab keeps the library's MCP servers, each with its agents' switches, then lists the
// servers agents hold that the library does not.
func (w *window) serversTab() {
	l := &w.model.library
	servers := l.view.Library.MCPServers
	w.intro(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.intro"))
	add := func() {
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.add")
		ui.Part("add")
		if w.textButton(label, icons.Plus, buttonAction, len(servers) >= maxLibraryItems) {
			ui.After(func() { w.model.openServer("") })
		}
	}
	if len(servers) == 0 {
		w.empty(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.servers.emptyText"), add)
	} else {
		shown := l.shownServers()
		w.libraryFilterBar()
		// The processes of the servers Core starts on this computer, whoever started them.
		actions := func() {
			if l.hasStdioServer() {
				label := i18n.Shared(w.lang, "desktop.aiWindow.library.processes.open")
				ui.Part("processes")
				if w.textButton(label, icons.Cpu, buttonGhost, false) {
					ui.After(w.model.openServerProcesses)
				}
			}
			if len(servers) > 1 {
				label := i18n.Shared(w.lang, "desktop.aiWindow.library.check.all")
				if l.checkingAll {
					label = i18n.Shared(w.lang, "desktop.aiWindow.library.check.checking")
				}
				ui.Part("checkAll")
				if w.textButton(label, icons.Zap, buttonGhost, l.checkingAll || !l.canCheckAll()) {
					ui.After(w.model.checkAllServers)
				}
			}
			add()
		}
		w.itemsHead(libraryServers, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(servers), l.filtered()), actions)
		if len(shown) == 0 {
			w.noMatches()
		} else {
			w.card().Children(func() {
				for i, server := range shown {
					ui.Key(server.Name)
					ui.Column().FillWidth().Children(func() {
						if i > 0 {
							w.rule()
						}
						w.serverRow(server)
					})
				}
			})
		}
	}
	w.foundServers()
}

// itemOpen is the part of a library row a click on which edits the item: its icon, name and the
// line under it.
func (w *window) itemOpen(label string) ui.Box {
	return ui.ButtonBase(label).Grow(1).Shrink(1).MinWidth(0).Height(itemRowHeight - 8).PadX(6).Gap(10).
		Items(ui.Center).Radius(8).Hover(ui.Look{}.Background(w.pal.card2)).Focus(w.focusRing())
}

// serverRow is a library server's row: a click on it or its pencil edits it, its switches put it
// in agents or take it out, and the bin removes it. The checkbox, the pencil and the bin show while
// the pointer or the keyboard is on the row; they keep their room, so the row does not move.
func (w *window) serverRow(server agents.LibraryServer) {
	l := &w.model.library
	name := server.Name
	item := "server:" + name
	row := hoverRow(ui.Row().FillWidth().Height(itemRowHeight).Shrink(0).PadSides(0, 10, 0, itemInset).Gap(10).Items(ui.Center))
	row.Children(func() {
		w.pickBox(libraryServers, name, name, false)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.edit", map[string]string{"name": name})
		ui.Part("open")
		open := w.itemOpen(name)
		open.Children(func() {
			w.itemGlyph(serverIcon(server.Transport))
			// The user's note says what the server is for better than its command line does.
			sub, mono := w.serverLine(server.Transport, server.Command, server.Args, server.URL), true
			if server.Note != "" {
				sub, mono = firstLine(server.Note), false
			}
			w.itemText(name, func() {
				w.rowTag(w.transportName(server.Transport), tagFaint)
				if server.Off() {
					w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.off"), tagFaint)
				}
				if server.ValuesMissing() {
					ui.Part("missing")
					w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valuesMissing"),
						i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valuesMissingInLibrary"), tagWarn)
				} else if check := l.checkOf(server); check != nil {
					ui.Part("checked")
					w.checkTag(check)
				}
			}, sub, mono)
		})
		on := !server.Off()
		switchLabel := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.switch", map[string]string{"name": name})
		ui.Part("switch")
		if w.toggle(&on, switchLabel, l.busy(item)) {
			ui.After(func() { w.model.switchServer(name, on) })
		}
		ui.Part("agents")
		w.chips(categoryServers, name, item, l.view.States.MCPServers[name], func(agent, state string) {
			w.serverChip(name, agent, state)
		})
		var check, edit, remove ui.Box
		ui.Part("actions")
		reveal(row).Children(func() {
			checkLabel := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.check.button", map[string]string{"name": name})
			ui.Part("check")
			check = w.rowButton(icons.Zap, checkLabel, l.busy(item) || l.checking(name))
			ui.Part("edit")
			edit = w.rowButton(icons.Pencil, label, false)
			ui.Part("remove")
			remove = w.rowButton(icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), l.busy(item))
		})
		if check.Clicked() {
			ui.After(func() { w.model.checkServer(name) })
		}
		if open.Clicked() || edit.Clicked() {
			ui.After(func() { w.model.openServer(name) })
		}
		if remove.Clicked() {
			ui.After(func() { w.askRemoveServer(name) })
		}
	})
}

// serverChip puts the library's server of name in an agent or takes it out; over a different
// server of the name it asks first, since putting it drops that server's settings.
func (w *window) serverChip(name, agent, state string) {
	m := w.model
	item := "server:" + name
	put := agents.LibraryChange{Category: "mcpServers", Op: "put", Name: name}
	switch state {
	case agents.ItemOn:
		m.apply(agent, item, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: name})
	case agents.ItemOff:
		m.apply(agent, item, put)
	case agents.ItemConflict:
		shown := w.agentLabel(agent)
		m.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.confirmReplaceTitle", map[string]string{"name": name, "agent": shown}),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.confirmReplaceText", map[string]string{"agent": shown}),
			i18n.Shared(w.lang, "desktop.aiWindow.library.replace"),
			func() { m.apply(agent, item, put) })
	}
}

// askRemoveServer asks before the library's server of name goes, saying which agents lose it.
func (w *window) askRemoveServer(name string) {
	on := w.agentLabels(agentsWith(w.model.library.view.States.MCPServers[name], agents.ItemOn))
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.confirmRemoveTitle", map[string]string{"name": name})
	w.model.ask(title, w.removeText(on), i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), func() { w.model.removeServer(name) })
}

// agentLabels are the names of the agents of keys, in the library's order.
func (w *window) agentLabels(keys []string) string {
	var names []string
	for _, agent := range w.model.library.view.Agents {
		for _, key := range keys {
			if key == agent.Agent {
				names = append(names, w.libraryName(agent))
			}
		}
	}
	return strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator"))
}

// removeText says what removing a library server or hook takes out of agents.
func (w *window) removeText(agentNames string) string {
	if agentNames == "" {
		return i18n.Shared(w.lang, "desktop.aiWindow.library.confirmRemoveTextNone")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.confirmRemoveText", map[string]string{"agents": agentNames})
}

// Instructions.

// instructionsTab edits the shared instruction sets, each with its own switch and the agents it
// applies to, lists what the latest save did to each agent's file, then lists the agents with an
// instruction file, each with whether it follows the library and the text only it gets.
func (w *window) instructionsTab() {
	l := &w.model.library
	d := &l.draft
	w.intro(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.intro"))
	chord, _ := keymap.Parse(ui.Primary, "s")
	note := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.note", map[string]string{"shortcut": shortcuts.Keycaps(chord)})
	w.sectionHead(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.shared"), note, func() {
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.newSet")
		ui.Part("newSet")
		if w.textButton(label, icons.Plus, buttonAction, len(d.sets) >= maxInstructionSets || l.saving) {
			ui.After(w.model.newSet)
		}
	})
	if len(d.sets) == 0 {
		w.empty(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.emptyText"), nil)
	} else {
		w.card().Children(func() {
			for i, set := range d.sets {
				ui.Key(set.ID)
				ui.Column().FillWidth().Children(func() {
					if i > 0 {
						w.rule()
					}
					w.setRow(set)
				})
			}
		})
	}

	if len(l.synced) > 0 {
		ui.Part("synced")
		w.syncedList()
	}

	var following []agents.LibraryAgent
	for _, agent := range l.view.Agents {
		if agent.MayConfigure && agent.Instructions != nil {
			following = append(following, agent)
		}
	}
	w.sectionHead(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.agents"),
		i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.agentsNote"), nil)
	if len(following) == 0 {
		w.aside(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.noAgents"))
		return
	}
	w.card().Children(func() {
		for i, agent := range following {
			ui.Key(agent.Agent)
			ui.Column().FillWidth().Children(func() {
				if i > 0 {
					w.rule()
				}
				w.instructionAgent(agent)
			})
		}
	})
}

// setChanged says the draft's set differs from the set of its ID last saved; a new set does.
func (l *libraryModel) setChanged(set *agents.InstructionSet) bool {
	for _, saved := range l.view.Library.Instructions.Sets {
		if saved.ID == set.ID {
			return !sameSet(saved, *set)
		}
	}
	return true
}

// scopeText is what a set's row says of the agents it applies to, and the tag's tone: every agent
// in faint, otherwise their names, or their number once there are more than two.
func (w *window) scopeText(set *agents.InstructionSet) (string, tagTone) {
	switch len(set.Agents) {
	case 0:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.scope.all"), tagFaint
	case 1, 2:
		names := make([]string, len(set.Agents))
		for i, key := range sortedKeys(set.Agents) {
			names[i] = w.agentLabel(key)
		}
		return strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator")), tagPlain
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.scope.many", map[string]string{"count": strconv.Itoa(len(set.Agents))}), tagPlain
}

// setRow is an instruction set's row: its switch, its name over its first line with the agents it
// applies to, and, open, its editor.
func (w *window) setRow(set *agents.InstructionSet) {
	p := &w.pal
	l := &w.model.library
	id := set.ID
	open := l.openSet == id
	name := strings.TrimSpace(set.Name)
	if name == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.untitled")
	}
	line := hoverRow(ui.Row().FillWidth().Height(libraryRowHeight).Shrink(0).PadSides(0, 14, 0, 16).Gap(10).Items(ui.Center))
	line.Children(func() {
		ui.Part("on")
		w.toggle(&set.On, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.turnOn", map[string]string{"name": name}), l.saving)
		ui.Part("open")
		row := ui.ButtonBase(name).Grow(1).Shrink(1).MinWidth(0).Height(libraryRowHeight - 10).PadX(8).Gap(10).
			Items(ui.Center).Radius(8).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
		row.Children(func() {
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(name).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					scope, tone := w.scopeText(set)
					w.tag(scope, tone)
					if l.setChanged(set) {
						w.tag(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.notSaved"), tagWarn)
					}
				})
				if preview := firstLine(set.Text); preview != "" {
					ui.Text(preview).FontSize(11.5).Color(p.muted).Ellipsis().FillWidth()
				} else {
					ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.emptySet")).FontSize(11.5).Color(p.faint).Ellipsis().FillWidth()
				}
			})
		})
		toggle := func() {
			if l.openSet == id {
				l.openSet = ""
			} else {
				l.openSet = id
			}
			l.removingSet = ""
		}
		if row.Clicked() {
			ui.After(toggle)
		}
		w.setRemoval(line, id, name)
		ui.Part("more")
		if w.foldButton(open) {
			ui.After(toggle)
		}
	})
	if open {
		ui.Part("editor")
		w.setEditor(set)
	}
}

// foldButton is the chevron at the end of a row that opens or folds what is under it. It reports a
// click.
func (w *window) foldButton(open bool) bool {
	p := &w.pal
	chevron, label := icons.ChevronRight, i18n.Shared(w.lang, "desktop.aiWindow.library.found.show")
	if open {
		chevron, label = icons.ChevronDown, i18n.Shared(w.lang, "desktop.aiWindow.library.found.hide")
	}
	button := ui.ButtonBase(label).Size(24, 24).Shrink(0).Items(ui.Center).Justify(ui.Center).Radius(6).Tooltip(label).
		Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
	button.Children(func() { ui.Icon(chevron).Size(14, 14).Color(p.faint) })
	return button.Clicked()
}

// setRemoval is the button before the chevron of a set's row: the bin, which shows while the pointer or the keyboard is on
// line and, once clicked, asks in its place.
func (w *window) setRemoval(line ui.Box, id, name string) {
	p := &w.pal
	l := &w.model.library
	if l.removingSet != id {
		var remove ui.Box
		ui.Part("actions")
		reveal(line).Children(func() {
			ui.Part("remove")
			remove = w.rowButton(icons.Trash2, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.removeNamedSet", map[string]string{"name": name}), l.saving)
		})
		if remove.Clicked() {
			ui.After(func() { l.removingSet = id })
		}
		return
	}
	ui.Part("ask")
	ui.Row().Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.removeSetAsk")).FontSize(12).Color(p.fg2).Shrink(0)
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			ui.After(func() { l.removingSet = "" })
		}
		ui.Part("confirmRemove")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDangerFill, l.saving) {
			ui.After(func() { w.model.removeSet(id) })
		}
	})
}

// setEditor edits an open set: its name, its text and the agents it applies to.
func (w *window) setEditor(set *agents.InstructionSet) {
	p := &w.pal
	l := &w.model.library
	ui.Column().FillWidth().PadSides(4, 14, 14, openIndent).Gap(10).Background(p.card2).Children(func() {
		nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.setName")
		w.field(nameLabel, func() {
			ui.Part("name")
			ui.TextField(&set.Name, nameLabel, "").FillWidth().Disabled(l.saving)
		})
		textLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.setText")
		w.field(textLabel, func() {
			ui.Part("text")
			ui.TextArea(&set.Text, textLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.setTextPlaceholder")).
				FillWidth().Mono().Height(220).FontSize(12.5).Disabled(l.saving)
		})
		ui.Part("scope")
		w.scopeField(set)
	})
}

// choiceButton is one choice among a few, set in a wrapping row: its words after an icon when it
// has one, lit while chosen. It reports a click.
func (w *window) choiceButton(icon gfx.Icon, label string, chosen, disabled bool) bool {
	p := &w.pal
	button := ui.ButtonBase(label).Height(28).Shrink(0).PadX(9).Gap(6).Radius(7).Items(ui.Center).
		Focus(w.focusRing()).Disabled(disabled)
	ink := p.fg2
	if chosen {
		ink = p.accent
		button = button.Background(p.accentSoft).Border(1, p.accent)
	} else {
		button = button.Background(p.card).Border(1, p.line).Hover(ui.Look{}.Background(p.pill))
	}
	if disabled {
		button = button.Opacity(0.5)
	}
	button.Children(func() {
		if hasIcon(icon) {
			ui.Icon(icon).Size(14, 14).Color(ink).Shrink(0)
		}
		ui.Text(label).FontSize(12).Color(ink)
		if chosen {
			ui.Icon(icons.Check).Size(12, 12).Color(ink).Shrink(0)
		}
	})
	return button.Clicked()
}

// scopeField is the choice of the agents an open set applies to: All agents, lit while the set
// names none, and one button for each agent with an instruction file, lit while the set names it.
// A set also keeps an agent the catalog does not have now, so that the user can take it out.
func (w *window) scopeField(set *agents.InstructionSet) {
	p := &w.pal
	l := &w.model.library
	id := set.ID
	var keys []string
	for _, agent := range l.view.Agents {
		if agent.Instructions != nil {
			keys = append(keys, agent.Agent)
		}
	}
	for _, key := range set.Agents {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Part("head")
		ui.Row().FillWidth().Gap(4).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.scope")).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2)
			ui.Part("note")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.scope.note"))
		})
		ui.Part("agents")
		ui.Flow().FillWidth().Gap(6).LineGap(6).Children(func() {
			all := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.scope.all")
			ui.Part("all")
			if w.choiceButton(gfx.Icon{}, all, len(set.Agents) == 0, l.saving) {
				ui.After(func() { w.model.applyToAllAgents(id) })
			}
			for i, key := range keys {
				chosen := slices.Contains(set.Agents, key)
				ui.KeyInt(i)
				if w.choiceButton(w.agentGlyph(key), w.agentLabel(key), chosen, l.saving) {
					ui.After(func() { w.model.toggleSetAgent(id, key) })
				}
			}
		})
	})
}

// syncedList lists what Core did to the instruction block of each agent that follows the library
// after the latest save or import: written, unchanged, skipped on purpose or failed, with why for
// the last two. Core lists only the agents that follow the library.
func (w *window) syncedList() {
	p := &w.pal
	l := &w.model.library
	w.sectionHead(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.synced"), i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.syncedNote"), func() {
		ui.Part("dismiss")
		if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.dismiss"), false) {
			ui.After(w.model.dismissSynced)
		}
	})
	w.card().Children(func() {
		for i, result := range l.synced {
			ui.KeyInt(i)
			ui.Column().FillWidth().Children(func() {
				if i > 0 {
					w.rule()
				}
				ui.Row().FillWidth().MinHeight(42).PadSides(8, 14, 8, 16).Gap(10).Items(ui.Center).Children(func() {
					ui.Icon(w.agentGlyph(result.Agent)).Size(16, 16).Color(p.fg2).Shrink(0)
					ui.Text(w.agentLabel(result.Agent)).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					w.syncTag(result.Result)
					if result.Reason != "" {
						ui.Wrap(w.failureText(result.Reason)).FontSize(12).Color(p.muted).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
					}
				})
			})
		}
	})
}

// syncTag is the tag of what Core did to an agent's instruction block.
func (w *window) syncTag(result string) {
	switch result {
	case agents.SyncWritten:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.sync.written"), tagGreen)
	case agents.SyncUnchanged:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.sync.unchanged"), tagFaint)
	case agents.SyncSkipped:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.sync.skipped"), tagWarn)
	case agents.SyncFailed:
		w.tag(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.sync.failed"), tagRed)
	}
}

// instructionAgent is an agent's row under the sets: its instruction file and the file's state,
// what the state allows (write or overwrite the block, move the user's own text into the library),
// the switch that has it follow the library, and, open, the text only it gets.
func (w *window) instructionAgent(agent agents.LibraryAgent) {
	p := &w.pal
	l := &w.model.library
	key := agent.Agent
	file := agent.Instructions
	settings := l.draft.agent(key)
	saved := l.view.Library.Instructions.Agents[key]
	open := l.openAgent == key
	item := "instructions:" + key
	busy := l.busy(item) || l.saving
	name := w.libraryName(agent)
	ui.Row().FillWidth().Height(libraryRowHeight).Shrink(0).PadSides(0, 14, 0, 6).Gap(8).Items(ui.Center).Children(func() {
		ui.Part("open")
		row := ui.ButtonBase(name).Grow(1).Shrink(1).MinWidth(0).Height(libraryRowHeight - 10).PadX(8).Gap(10).
			Items(ui.Center).Radius(8).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
		row.Children(func() {
			w.glyph(w.agentGlyph(key))
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(name).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					ui.Part("state")
					w.fileState(file.State)
					if file.OwnLines > 0 {
						w.tag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.ownLines", map[string]string{"count": strconv.FormatUint(file.OwnLines, 10)}), tagPlain)
						ui.Part("ownNote")
						w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.ownLines.note"))
					}
				})
				ui.Part("path")
				w.pathLink(file)
			})
		})
		toggleOpen := func() {
			ui.After(func() {
				if l.openAgent == key {
					l.openAgent = ""
				} else {
					l.openAgent = key
				}
			})
		}
		if row.Clicked() {
			toggleOpen()
		}
		if saved.Enabled {
			switch file.State {
			case agents.InstructionsAbsent, agents.InstructionsNoBlock, agents.InstructionsStale:
				ui.Part("write")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.write"), icons.Download, buttonAction, busy || l.dirty()) {
					ui.After(func() { w.model.writeInstructions(key, false) })
				}
			case agents.InstructionsEdited:
				ui.Part("replace")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.replace"), icons.Download, buttonAction, busy || l.dirty()) {
					ui.After(func() { w.model.askOverwriteInstructions(key) })
				}
			}
		}
		if file.OwnLines > 0 {
			ui.Part("import")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.import"), icons.Layers, buttonAction, busy || l.dirty()) {
				ui.After(func() { w.model.openImport(key) })
			}
		}
		follow := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.follow", map[string]string{"agent": name})
		ui.Part("follow")
		w.toggle(&settings.Enabled, follow, busy)
		// The chevron ends the row, after the buttons that differ from agent to agent, so that the
		// chevrons of the rows stand in one column, as the switches do.
		ui.Part("more")
		if w.foldButton(open) {
			toggleOpen()
		}
	})
	if open {
		ui.Part("own")
		ui.Column().FillWidth().PadSides(0, 14, 14, openIndent).Gap(8).Children(func() {
			own := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.own", map[string]string{"agent": name})
			ui.Wrap(own).FontSize(11.5).Color(p.muted).LineHeight(17).FillWidth()
			ui.Part("extra")
			ui.TextArea(&settings.Extra, own, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.ownPlaceholder")).
				FillWidth().Mono().Height(120).FontSize(12.5).Disabled(l.saving)
		})
	}
}

// pathLink is the path of an agent's instruction file. A click on it shows the file in the
// system's file manager, or the directory it will be in when the file is not there yet.
func (w *window) pathLink(file *agents.AgentInstructionsFile) {
	p := &w.pal
	target := file.Path
	if file.State == agents.InstructionsAbsent {
		target = filepath.Dir(target)
	}
	label := w.revealLabel()
	link := ui.ButtonBase(label).FillWidth().Height(16).Items(ui.Center).Justify(ui.Start).Radius(4).Tooltip(label).Focus(w.focusRing())
	link.Children(func() {
		text := ui.Text(w.homePath(file.Path)).Mono().FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
		text.StateFrom(link).Hover(ui.Look{}.Color(p.fg2))
	})
	if link.Clicked() {
		ui.After(func() { w.model.reveal(target) })
	}
}

// revealLabel names the system's file manager the path link opens: Finder on a Mac, File Explorer
// on Windows, a generic file manager elsewhere.
func (w *window) revealLabel() string {
	switch runtime.GOOS {
	case "windows":
		return i18n.Shared(w.lang, "desktop.welcome.menuRevealWindows")
	case "linux":
		return i18n.Shared(w.lang, "desktop.welcome.menuRevealOther")
	}
	return i18n.Shared(w.lang, "desktop.welcome.menuReveal")
}

// fileState is the tag of an instruction file's state, with the explanation of the states that
// leave the user something to do or something to know in the information glyph after it.
func (w *window) fileState(state string) {
	tag := func(label, note string, tone tagTone) {
		w.tag(label, tone)
		if note != "" {
			ui.Part("note")
			w.infoButton(note)
		}
	}
	switch state {
	case agents.InstructionsAbsent:
		tag(i18n.Shared(w.lang, "desktop.aiWindow.library.state.absent"), "", tagFaint)
	case agents.InstructionsNoBlock:
		tag(i18n.Shared(w.lang, "desktop.aiWindow.library.state.noBlock"), i18n.Shared(w.lang, "desktop.aiWindow.library.state.noBlock.note"), tagAccent)
	case agents.InstructionsCurrent:
		tag(i18n.Shared(w.lang, "desktop.aiWindow.library.state.current"), "", tagGreen)
	case agents.InstructionsStale:
		tag(i18n.Shared(w.lang, "desktop.aiWindow.library.state.stale"), i18n.Shared(w.lang, "desktop.aiWindow.library.state.stale.note"), tagAccent)
	case agents.InstructionsEdited:
		tag(i18n.Shared(w.lang, "desktop.aiWindow.library.state.edited"), i18n.Shared(w.lang, "desktop.aiWindow.library.state.edited.note"), tagWarn)
	case agents.InstructionsTooLarge:
		tag(i18n.Shared(w.lang, "desktop.aiWindow.library.state.tooLarge"), i18n.Shared(w.lang, "desktop.aiWindow.library.state.tooLarge.note"), tagWarn)
	case agents.InstructionsUnreadable:
		tag(i18n.Shared(w.lang, "desktop.aiWindow.library.state.unreadable"), i18n.Shared(w.lang, "desktop.aiWindow.library.state.unreadable.note"), tagRed)
	}
}

// importDialog moves the user's own text out of an agent's instruction file into the library: a
// new set, named here, or the end of a set the library holds. The file keeps only Lithe's block.
func (w *window) importDialog() {
	l := &w.model.library
	d := &l.importing
	p := &w.pal
	file := w.model.instructionFile(d.agent)
	path := ""
	if file != nil {
		path = w.homePath(file.Path)
	}
	saved := l.view.Library.Instructions.Sets
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.import.title", map[string]string{"agent": w.agentName(d.agent)})
	description := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.import.text", map[string]string{"path": path})
	ui.Modal(&d.open, title, ui.ModalSpec{Description: description, Width: dialogWidth}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			if len(saved) > 0 {
				options := []segment{
					{label: i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.import.new")},
					{label: i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.import.existing")},
				}
				into := 0
				if d.existing {
					into = 1
				}
				ui.Part("into")
				if picked, changed := w.segmented(options, into); changed {
					ui.After(func() { d.existing, d.problem = picked == 1, "" })
				}
			}
			if !d.existing || len(saved) == 0 {
				nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.setName")
				w.field(nameLabel, func() {
					ui.Part("name")
					ui.TextField(&d.name, nameLabel, "").FillWidth()
				})
			} else {
				w.field(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.import.set"), func() {
					ui.Part("sets")
					ui.Flow().FillWidth().Gap(6).LineGap(6).Children(func() {
						for i, set := range saved {
							id := set.ID
							name := strings.TrimSpace(set.Name)
							if name == "" {
								name = i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.untitled")
							}
							ui.KeyInt(i)
							if w.choiceButton(gfx.Icon{}, name, d.target == id, false) {
								ui.After(func() { d.target, d.problem = id, "" })
							}
						}
					})
				})
			}
			if d.problem != "" {
				ui.Wrap(w.problemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
			}
		})
	}, func() {
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			ui.After(func() { d.open = false })
		}
		ui.Part("import")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.import"), gfx.Icon{}, buttonPrimary, false) {
			ui.After(w.model.saveImport)
		}
	})
}

// libraryBar floats over the bottom of the Library page while the instructions hold changes not
// saved: what keeps them from being saved, or that they are not saved, with Discard and Save.
// The primary key and S save them too.
func (w *window) libraryBar() {
	p := &w.pal
	l := &w.model.library
	if !l.dirty() && !l.saving {
		return
	}
	if ui.Shortcut(ui.Primary, "s") {
		ui.After(w.model.saveInstructions)
	}
	problem := l.draft.problemKey()
	ui.Row().Absolute().Left(0).Right(0).Bottom(16).Justify(ui.Center).Children(func() {
		ui.Row().Shrink(0).PadSides(7, 8, 7, 14).Gap(10).Radius(11).Background(p.pop).Border(1, p.line).Shadow(gfx.ShadowMD).
			Items(ui.Center).Children(func() {
			ui.Row().Size(7, 7).Radius(3.5).Background(p.amber).Shrink(0)
			if problem != "" {
				ui.Text(w.problemText(problem)).FontSize(12).Color(p.red)
			} else {
				ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.bar.unsaved")).FontSize(12).Color(p.fg)
			}
			ui.Part("discard")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.bar.discard"), gfx.Icon{}, buttonGhost, l.saving) {
				ui.After(w.model.askDiscard)
			}
			save := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.bar.save")
			if l.saving {
				save = i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.bar.saving")
			}
			ui.Part("save")
			if w.textButton(save, gfx.Icon{}, buttonPrimary, l.saving || problem != "") {
				ui.After(w.model.saveInstructions)
			}
		})
	})
}

// Skills.

// skillsTab keeps the library's skills, each with its agents' switches, then lists the skills
// agents hold that the library does not.
func (w *window) skillsTab() {
	l := &w.model.library
	skills := l.view.Skills
	w.intro(i18n.Shared(w.lang, "desktop.aiWindow.library.skills.intro"))
	add := func() { w.skillsActions() }
	if len(skills) == 0 {
		w.empty(i18n.Shared(w.lang, "desktop.aiWindow.library.skills.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.skills.emptyText"), add)
	} else {
		shown := l.shownSkills()
		w.libraryFilterBar()
		w.itemsHead(librarySkills, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(skills), l.filtered()), add)
		if l.sources.err != "" {
			ui.Part("sourcesError")
			w.errorBanner(l.sources.err, w.model.recheckSkillSources)
		}
		if len(shown) == 0 {
			w.noMatches()
		} else {
			w.card().Children(func() {
				for i, skill := range shown {
					ui.Key(skill.Name)
					ui.Column().FillWidth().Children(func() {
						if i > 0 {
							w.rule()
						}
						w.skillRow(skill)
					})
				}
			})
		}
	}
	w.foundSkills()
}

// skillRow is a library skill's row: a click on it or its pencil edits its SKILL.md, its agents'
// switches link it into the agents' skills or unlink it, and the bin deletes it. A skill copied
// from a folder says so, and what the check of the folder found: a folder that changed offers to
// copy the skill again, as does a copy edited in the library since. The buttons show while the
// pointer or the keyboard is on the row.
func (w *window) skillRow(skill agents.LibrarySkill) {
	l := &w.model.library
	name := skill.Name
	item := "skill:" + name
	check, checked := l.sources.checked[name]
	reinstall := skill.Source != nil && checked && (check.State == agents.SkillSourceChanged || check.State == agents.SkillSourceUnchanged && check.Edited)
	row := hoverRow(ui.Row().FillWidth().Height(itemRowHeight).Shrink(0).PadSides(0, 10, 0, itemInset).Gap(10).Items(ui.Center))
	row.Children(func() {
		w.pickBox(librarySkills, name, name, false)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.edit", map[string]string{"name": name})
		ui.Part("open")
		open := w.itemOpen(label)
		open.Children(func() {
			w.itemGlyph(icons.Sparkles)
			description := skill.Description
			if description == "" {
				description = i18n.Shared(w.lang, "desktop.aiWindow.library.skills.noDescription")
			}
			w.itemText(name, func() {
				ui.Part("source")
				w.skillSourceTags(skill)
			}, description, false)
		})
		ui.Part("agents")
		w.chips(categorySkills, name, item, skill.Agents, func(agent, state string) {
			w.model.toggleSkill(name, agent, state)
		})
		var edit, again, remove ui.Box
		ui.Part("actions")
		reveal(row).Children(func() {
			if reinstall {
				ui.Part("reinstall")
				again = w.rowButton(icons.RefreshCw, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.reinstall"), l.busy(item))
			}
			ui.Part("edit")
			edit = w.rowButton(icons.Pencil, label, false)
			ui.Part("remove")
			remove = w.rowButton(icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), l.busy(item))
		})
		if open.Clicked() || edit.Clicked() {
			ui.After(func() { w.model.openSkill(name) })
		}
		if reinstall && again.Clicked() {
			edited := check.Edited
			ui.After(func() { w.model.askReinstallSkill(name, edited) })
		}
		if remove.Clicked() {
			on := w.agentLabels(agentsWith(skill.Agents, agents.ItemOn))
			ui.After(func() {
				text := i18n.Shared(w.lang, "desktop.aiWindow.library.skills.confirmRemoveTextNone")
				if on != "" {
					text = i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.confirmRemoveText", map[string]string{"agents": on})
				}
				w.model.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.confirmRemoveTitle", map[string]string{"name": name}),
					text, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), func() { w.model.removeSkill(name) })
			})
		}
	})
}

// Hooks.

// hooksTab keeps the library's hooks under the event they run on, each with its agents' switches,
// then lists the hooks agents run that the library does not hold. Hooks that all run on one event
// are one list without a heading.
func (w *window) hooksTab() {
	l := &w.model.library
	hooks := l.view.Library.Hooks
	w.intro(i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.intro"))
	add := func() {
		ui.Part("add")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.add"), icons.Plus, buttonAction, len(hooks) >= maxLibraryItems) {
			ui.After(func() { w.model.openHook("") })
		}
	}
	if len(hooks) == 0 {
		w.empty(i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.emptyText"), add)
	} else {
		shown := l.shownHooks()
		w.libraryFilterBar()
		w.itemsHead(libraryHooks, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(hooks), l.filtered()), add)
		if len(shown) == 0 {
			w.noMatches()
		} else {
			groups := hookGroups(shown)
			for _, group := range groups {
				ui.Key("hooks:" + group.event)
				ui.Column().FillWidth().Gap(6).Children(func() {
					if len(groups) > 1 {
						w.hookHeading(group.event)
					}
					ui.Part("rows")
					w.card().Children(func() {
						for i, hook := range group.hooks {
							ui.Key(hook.ID)
							ui.Column().FillWidth().Children(func() {
								if i > 0 {
									w.rule()
								}
								w.hookRow(hook, len(groups) > 1)
							})
						}
					})
				})
			}
		}
	}
	w.foundHooks()
}

// hookHeading is the line over the hooks of one event.
func (w *window) hookHeading(event string) {
	p := &w.pal
	ui.Row().FillWidth().PadSides(6, itemInset, 0, itemInset).Children(func() {
		text := ui.Text(w.hookEventText(event)).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
		if w.hookEventText(event) == event {
			text.Mono()
		}
	})
}

// hookTags are the tags after a hook's event: its matcher, a portable one in words, and its
// timeout.
func (w *window) hookTags(event, matcher string, timeoutSeconds uint32) {
	if text, portable := w.hookMatcherText(event, matcher); text != "" && portable {
		w.rowTag(text, tagPlain)
	} else if text != "" {
		w.rowCodeTag(text, tagPlain)
	}
	if timeoutSeconds > 0 {
		w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.hooks.timeoutTag", map[string]string{"seconds": strconv.FormatUint(uint64(timeoutSeconds), 10)}), tagFaint)
	}
}

// hookRow is a library hook's row: a click on it edits it, its switches put it in agents or take
// it out, and the bin removes it. Under the heading of its event (grouped) the row does not say the
// event again.
func (w *window) hookRow(hook agents.LibraryHook, grouped bool) {
	l := &w.model.library
	id := hook.ID
	item := "hook:" + id
	row := hoverRow(ui.Row().FillWidth().Height(itemRowHeight).Shrink(0).PadSides(0, 10, 0, itemInset).Gap(10).Items(ui.Center))
	row.Children(func() {
		title := w.hookTitle(hook)
		w.pickBox(libraryHooks, id, title, false)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.hooks.edit", map[string]string{"event": title})
		ui.Part("open")
		open := w.itemOpen(title)
		open.Children(func() {
			w.itemGlyph(icons.Webhook)
			// A hook with a name shows its event as a tag, and its description, when it has one, in
			// place of its command.
			sub, mono := w.homeText(hook.Command), true
			if hook.Description != "" {
				sub, mono = firstLine(hook.Description), false
			}
			shown := title
			if grouped && hook.Name == "" {
				// A hook without a name is called by what it runs, which then takes no second line.
				shown = w.homeText(hook.Command)
				if hook.Description == "" {
					sub = ""
				}
			}
			w.itemText(shown, func() {
				if hook.Name != "" && !grouped {
					w.hookEventTag(hook.Event)
				}
				w.hookTags(hook.Event, hook.Matcher, hook.TimeoutSeconds)
			}, sub, mono)
		})
		ui.Part("agents")
		w.chips(categoryHooks, id, item, l.view.States.Hooks[id], func(agent, state string) {
			w.model.toggleHook(id, agent, state)
		})
		var edit, remove ui.Box
		ui.Part("actions")
		reveal(row).Children(func() {
			ui.Part("edit")
			edit = w.rowButton(icons.Pencil, label, false)
			ui.Part("remove")
			remove = w.rowButton(icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), l.busy(item))
		})
		if open.Clicked() || edit.Clicked() {
			ui.After(func() { w.model.openHook(id) })
		}
		if remove.Clicked() {
			ui.After(func() { w.askRemoveHook(id) })
		}
	})
}

// askRemoveHook asks before the library's hook of id goes, saying which agents stop running it.
func (w *window) askRemoveHook(id string) {
	l := &w.model.library
	hook, ok := l.libraryHook(id)
	if !ok {
		return
	}
	on := w.agentLabels(agentsWith(l.view.States.Hooks[id], agents.ItemOn))
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.hooks.confirmRemoveTitle", map[string]string{"event": w.hookTitle(hook)})
	w.model.ask(title, w.removeText(on), i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), func() { w.model.removeHook(id) })
}

// hookTitle is what a library hook's row is called: its name, or else its event.
func (w *window) hookTitle(hook agents.LibraryHook) string {
	if hook.Name != "" {
		return hook.Name
	}
	return w.hookEventText(hook.Event)
}

// hookEventTag is a hook's event as a tag: a portable event in words, a CLI's own event as code.
func (w *window) hookEventTag(event string) {
	if text := w.hookEventText(event); text != event {
		w.rowTag(text, tagFaint)
		return
	}
	w.rowCodeTag(event, tagFaint)
}

// hookEventText is a hook's event as the window shows it: a portable event, which every CLI runs
// under a name of its own, in words; a CLI's own event, and a portable event this host has no
// words for, by its name.
func (w *window) hookEventText(event string) string {
	switch event {
	case "turn-end":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.portable.turnEnd")
	case "after-tool":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.portable.afterTool")
	case "before-tool":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.portable.beforeTool")
	case "prompt-submit":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.portable.promptSubmit")
	case "session-start":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.portable.sessionStart")
	}
	return event
}

// hookMatcherText is a hook's matcher as the window shows it, and whether it is a portable event's
// matcher in words; a CLI's matcher is shown as it is.
func (w *window) hookMatcherText(event, matcher string) (string, bool) {
	if matcher == "" || w.hookEventText(event) == event {
		return matcher, false
	}
	switch matcher {
	case "shell":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher.shell"), true
	case "edit":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher.edit"), true
	case "startup":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher.startup"), true
	case "resume":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher.resume"), true
	case "clear":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher.clear"), true
	case "compact":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher.compact"), true
	case "fork":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher.fork"), true
	}
	return matcher, false
}

// hookEvents are the events the agents the page may change run hooks for, sorted.
func (w *window) hookEvents() []string {
	seen := map[string]bool{}
	var events []string
	for _, agent := range w.model.library.view.Agents {
		if !agent.MayConfigure {
			continue
		}
		for _, event := range agent.HookEvents {
			if !seen[event] {
				seen[event] = true
				events = append(events, event)
			}
		}
	}
	sort.Strings(events)
	return events
}

// hookChoice is one button under a field of the hook dialog: the value a click puts in the field and
// the text it shows, an event's or a matcher's name as code when mono.
type hookChoice struct {
	value, label string
	mono         bool
}

// choiceRows packs choices into rows no wider than width, by the width a choice's button takes at
// the dialog's size; Viva lays rows out without wrapping them.
func choiceRows(choices []hookChoice, width float32) [][]hookChoice {
	var rows [][]hookChoice
	var used float32
	for _, ch := range choices {
		size := float32(18)
		for _, r := range ch.label {
			if r < utf8.RuneSelf {
				size += 6.5
			} else {
				size += 11.5
			}
		}
		if len(rows) == 0 || used+size > width {
			rows = append(rows, nil)
			used = 0
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], ch)
		used += size + 4
	}
	return rows
}

// choiceButtons are the rows of choices under a field of the hook dialog; a click puts its value in
// field. The choice field holds is lit.
func (w *window) choiceButtons(choices []hookChoice, field *string) {
	ui.Column().FillWidth().Gap(4).PadTop(2).Children(func() {
		for r, row := range choiceRows(choices, eventsWidth) {
			ui.KeyInt(r)
			ui.Row().Gap(4).Items(ui.Center).Children(func() {
				for i, ch := range row {
					ui.KeyInt(i)
					if w.eventButton(ch, strings.TrimSpace(*field) == ch.value) {
						ui.After(func() { *field = ch.value })
					}
				}
			})
		}
	})
}

// hookEventChoices are the events the hook dialog offers: the portable events Core knows, in words,
// which each agent runs under its CLI's name, then the events the agents' CLIs name themselves.
func (w *window) hookEventChoices() []hookChoice {
	var choices []hookChoice
	for _, event := range w.model.library.view.PortableHookEvents {
		choices = append(choices, hookChoice{value: event.Event, label: w.hookEventText(event.Event), mono: w.hookEventText(event.Event) == event.Event})
	}
	for _, event := range w.hookEvents() {
		choices = append(choices, hookChoice{value: event, label: event, mono: true})
	}
	return choices
}

// hookMatcherChoices are the matchers a portable event takes, in words, after the choice of none,
// which runs the hook for every tool or start.
func (w *window) hookMatcherChoices(event agents.PortableHookEvent) []hookChoice {
	choices := []hookChoice{{value: "", label: i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcherAny")}}
	for _, matcher := range event.Matchers {
		text, words := w.hookMatcherText(event.Event, matcher)
		choices = append(choices, hookChoice{value: matcher, label: text, mono: !words})
	}
	return choices
}

// Dialogs.

// libraryOverlays are the Library page's dialogs: a server's, a hook's, the one that moves the
// user's own instructions into the library, and the confirmation.
func (w *window) libraryOverlays() {
	l := &w.model.library
	if l.server.open {
		ui.Part("server")
		w.serverDialog()
	}
	if l.hook.open {
		ui.Part("hook")
		w.hookDialog()
	}
	if l.importing.open {
		ui.Part("import")
		w.importDialog()
	}
	if l.newSkill.open {
		ui.Part("newSkill")
		w.newSkillDialog()
	}
	if l.skillEdit.open {
		ui.Part("skillEdit")
		w.skillEditorDialog()
	}
	if l.check.open {
		ui.Part("check")
		w.serverCheckDialog()
	}
	if l.document.open {
		ui.Part("document")
		w.documentDialog()
	}
	if l.variable.open {
		ui.Part("variable")
		w.variableDialog()
	}
	if l.processes.open {
		ui.Part("processes")
		w.serverProcessesDialog()
	}
	if l.confirm.open {
		ui.Part("confirm")
		w.confirmDialog()
	}
}

// serverDialog adds a server to the library or edits one.
func (w *window) serverDialog() {
	p := &w.pal
	l := &w.model.library
	d := &l.server
	title := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.addTitle")
	if d.editing != "" {
		title = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.editTitle")
	}
	closed := ui.Modal(&d.open, title, ui.ModalSpec{Width: dialogWidth}, func() {
		// A server has more fields than a dialog of the window's smallest height shows: they scroll
		// under the title, and the buttons stay in view.
		ui.Part("body")
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(serverDialogBodyHeight).PadRight(10).Gap(12).Children(func() {
			// A new server is typed into the form or read from a configuration the user pastes.
			if d.editing == "" {
				views := []segment{
					{label: i18n.Shared(w.lang, "desktop.aiWindow.library.servers.viewForm"), icon: icons.Pencil},
					{label: i18n.Shared(w.lang, "desktop.aiWindow.library.servers.viewPaste"), icon: icons.Braces},
				}
				chosen := 0
				if d.pasting {
					chosen = 1
				}
				ui.Part("view")
				if picked, changed := w.segmentedDisabled(views, chosen, d.reading); changed {
					ui.After(func() { d.showPaste(picked == 1) })
				}
			}
			if d.pasting {
				ui.Part("paste")
				w.pasteBody()
				return
			}
			if d.filled {
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.filled")).FontSize(12).Color(p.accent).FillWidth()
			}
			nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.name")
			w.field(nameLabel, func() {
				ui.Part("name")
				ui.TextField(&d.name, nameLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.namePlaceholder")).FillWidth().Mono()
			})
			w.field(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.runsAs"), func() {
				options := make([]segment, len(serverTransports))
				for i, transport := range serverTransports {
					options[i] = segment{label: w.transportName(transport), icon: serverIcon(transport)}
				}
				ui.Part("transport")
				if picked, changed := w.segmented(options, d.transport); changed {
					ui.After(func() { d.transport = picked })
				}
			})
			stdio := serverTransports[d.transport] == "stdio"
			if stdio {
				commandLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.command")
				w.field(commandLabel, func() {
					ui.Part("command")
					ui.TextField(&d.command, commandLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.commandPlaceholder")).FillWidth().Mono()
				})
				argsLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.args")
				w.field(argsLabel, func() {
					ui.Part("args")
					ui.TextArea(&d.args, argsLabel, "").FillWidth().Mono().Height(64).FontSize(12.5)
				})
			} else {
				urlLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.url")
				w.field(urlLabel, func() {
					ui.Part("url")
					ui.TextField(&d.url, urlLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.urlPlaceholder")).FillWidth().Mono()
				})
			}
			ui.Part("variables")
			w.variablesField(d, !stdio)
			noteLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.note")
			w.field(noteLabel, func() {
				ui.Part("note")
				ui.TextArea(&d.note, noteLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.notePlaceholder")).FillWidth().Height(48).FontSize(12.5)
			})
			toolsLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.disabledTools")
			w.helpField(toolsLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.disabledToolsHelp"), func() {
				ui.Part("disabledTools")
				ui.TextArea(&d.disabledTools, toolsLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.disabledToolsPlaceholder")).FillWidth().Height(48).FontSize(12.5)
			})
			ui.Row().FillWidth().Gap(12).Children(func() {
				startupLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.startupTimeout")
				callLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.callTimeout")
				placeholder := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.timeoutPlaceholder")
				ui.Part("startup")
				ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
					w.helpField(startupLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.startupTimeoutHelp"), func() {
						ui.Part("startupTimeout")
						ui.TextField(&d.startupTimeout, startupLabel, placeholder).FillWidth()
					})
				})
				ui.Part("call")
				ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
					w.helpField(callLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.callTimeoutHelp"), func() {
						ui.Part("callTimeout")
						ui.TextField(&d.callTimeout, callLabel, placeholder).FillWidth()
					})
				})
			})
			if d.editing == "" {
				ui.Part("give")
				w.giveField()
			}
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valuesNote")).FontSize(11.5).Color(p.faint).LineHeight(17).FillWidth()
			if d.problem != "" {
				ui.Wrap(w.problemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
			}
		})
	}, func() {
		if d.editing != "" {
			ui.Part("remove")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDanger, false) {
				name := d.editing
				ui.After(func() {
					d.open = false
					w.askRemoveServer(name)
				})
			}
		}
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			ui.After(w.model.closeServerDialog)
		}
		switch {
		case d.pasting && len(d.found) > 0:
			picked := len(d.pastedNames())
			add := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.addPasted", map[string]string{"count": strconv.Itoa(picked)})
			ui.Part("add")
			if w.textButton(add, gfx.Icon{}, buttonPrimary, picked == 0) {
				ui.After(w.model.addPasted)
			}
		case d.pasting:
			label := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.read")
			if d.reading {
				label = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.reading")
			}
			ui.Part("read")
			if w.textButton(label, gfx.Icon{}, buttonPrimary, d.reading) {
				ui.After(w.model.readPasted)
			}
		default:
			ui.Part("save")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
				ui.After(w.model.saveServer)
			}
		}
	})
	if closed {
		ui.After(w.model.closeServerDialog)
	}
}

// variablesField edits the environment variables of a stdio server, or the headers of an http or
// sse one: a name and a value on each line. The value is typed as a password and never shown; a
// variable whose value the library holds says so in its blank field, which keeps the value.
func (w *window) variablesField(d *serverDialog, header bool) {
	p := &w.pal
	label := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.variablesEnvironment")
	add := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.addVariable")
	namePlaceholder := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.variableName")
	if header {
		label = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.variablesHeaders")
		add = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.addHeader")
		namePlaceholder = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.headerName")
	}
	variables := d.variables()
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Children(func() {
			ui.Text(label).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2).Grow(1)
			ui.Part("add")
			if w.textButton(add, icons.Plus, buttonGhost, len(*variables) >= maxServerVariables) {
				ui.After(func() { *variables = append(*variables, variableDraft{}) })
			}
		})
		if len(*variables) == 0 {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.noVariables")).FontSize(12).Color(p.faint)
			return
		}
		for i := range *variables {
			variable := &(*variables)[i]
			ui.KeyInt(i)
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Part("name")
				ui.TextField(&variable.name, namePlaceholder, namePlaceholder).Width(170).Shrink(0).Mono()
				valueLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.variableValue")
				placeholder := valueLabel
				if d.held[heldKey(header, strings.TrimSpace(variable.name))] {
					placeholder = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valueKept")
				}
				ui.Part("value")
				ui.TextField(&variable.value, valueLabel, placeholder).Secure().Grow(1).MinWidth(0)
				at := i
				ui.Part("remove")
				if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.removeVariable"), false) {
					ui.After(func() { *variables = slices.Delete(*variables, at, at+1) })
				}
			})
		}
	})
}

// hookDialog adds a hook to the library or edits one; the events the agents run are a click
// away.
func (w *window) hookDialog() {
	p := &w.pal
	l := &w.model.library
	d := &l.hook
	title := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.addTitle")
	if d.editing != "" {
		title = i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.editTitle")
	}
	events := w.hookEventChoices()
	portable, isPortable := portableEvent(l.view.PortableHookEvents, strings.TrimSpace(d.event))
	if matcher := strings.TrimSpace(d.matcher); isPortable && matcher != "" && !slices.Contains(portable.Matchers, matcher) {
		// A matcher of another event, or a CLI's, does not narrow this one: the choice starts at none.
		ui.After(func() { d.matcher = "" })
	}
	ui.Modal(&d.open, title, ui.ModalSpec{Width: dialogWidth}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.name")
			w.field(nameLabel, func() {
				ui.Part("name")
				ui.TextField(&d.name, nameLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.namePlaceholder")).FillWidth()
			})
			descriptionLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.description")
			w.field(descriptionLabel, func() {
				ui.Part("description")
				ui.TextArea(&d.description, descriptionLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.descriptionPlaceholder")).FillWidth().Height(48).FontSize(12.5)
			})
			eventLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.event")
			w.field(eventLabel, func() {
				ui.Part("event")
				ui.TextField(&d.event, eventLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.eventPlaceholder")).FillWidth().Mono()
				if len(events) > 0 {
					ui.Part("events")
					w.choiceButtons(events, &d.event)
				}
			})
			matcherLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher")
			w.field(matcherLabel, func() {
				// A portable event takes only the matchers Core knows for it, which each agent's plugin
				// translates; one without matchers runs for every turn or prompt.
				switch {
				case isPortable && len(portable.Matchers) > 0:
					ui.Part("matchers")
					w.choiceButtons(w.hookMatcherChoices(portable), &d.matcher)
				case isPortable:
					ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcherNone")).FontSize(12).Color(w.pal.muted)
				default:
					ui.Part("matcher")
					ui.TextField(&d.matcher, matcherLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcherPlaceholder")).FillWidth().Mono()
				}
			})
			commandLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.command")
			w.field(commandLabel, func() {
				ui.Part("command")
				ui.TextArea(&d.command, commandLabel, "").FillWidth().Mono().Height(72).FontSize(12.5)
			})
			timeoutLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.timeout")
			w.field(timeoutLabel, func() {
				ui.Part("timeout")
				ui.TextField(&d.timeout, timeoutLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.timeoutPlaceholder")).Width(140)
			})
			if d.problem != "" {
				ui.Wrap(w.problemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
			}
		})
	}, func() {
		if d.editing != "" {
			ui.Part("remove")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDanger, false) {
				id := d.editing
				ui.After(func() {
					d.open = false
					w.askRemoveHook(id)
				})
			}
		}
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			ui.After(func() { d.open = false })
		}
		ui.Part("save")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
			ui.After(w.model.saveHook)
		}
	})
}

// eventButton is a choice under a field of the hook dialog: a click puts its value in the field.
// The choice the field holds is lit.
func (w *window) eventButton(ch hookChoice, chosen bool) bool {
	p := &w.pal
	button := ui.ButtonBase(ch.label).Height(22).Shrink(0).PadX(7).Radius(6).Items(ui.Center).Focus(w.focusRing())
	ink := p.fg2
	if chosen {
		ink = p.accent
		button = button.Background(p.accentSoft)
	} else {
		button = button.Background(p.pill).Hover(ui.Look{}.Background(p.pillHover))
	}
	button.Children(func() {
		text := ui.Text(ch.label).FontSize(11.5).Color(ink)
		if ch.mono {
			text.Mono().FontSize(11)
		}
	})
	return button.Clicked()
}

// confirmDialog asks before a change that removes or replaces something.
func (w *window) confirmDialog() {
	d := &w.model.library.confirm
	ui.Modal(&d.open, d.title, ui.ModalSpec{Description: d.text, Width: confirmWidth}, nil, func() {
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			ui.After(func() {
				d.open = false
				d.run = nil
			})
		}
		ui.Part("confirm")
		if w.textButton(d.action, gfx.Icon{}, buttonDangerFill, false) {
			run := d.run
			ui.After(func() {
				d.open = false
				d.run = nil
				if run != nil {
					run()
				}
			})
		}
	})
}
