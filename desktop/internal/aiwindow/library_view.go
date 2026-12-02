package aiwindow

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

// The Library page's metrics, after the design.
const (
	// libraryRowHeight is the height of an item's row.
	libraryRowHeight = 60
	// glyphSize is the side of the tile an item's icon sits on.
	glyphSize = 32
	// chipSize is the side of an agent's switch on an item's row.
	chipSize = 24
	// openIndent is how far an open row's editor sits from the card's edge: under the row's
	// name, past its icon.
	openIndent = 56
	// dialogWidth is the width of the server and hook dialogs, confirmWidth of a confirmation.
	dialogWidth  = 520
	confirmWidth = 420
	// eventsWidth is the widest a row of the hook dialog's event names grows.
	eventsWidth = 470
)

// itemCategory is the kind of library item a row's agent switches turn on.
type itemCategory uint8

const (
	categoryServers itemCategory = iota
	categoryHooks
	categorySkills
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
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.instructions")
}

// libraryPage is the Library page: what keeps agents out of it, then the category the sidebar
// shows.
func (w *window) libraryPage(c ui.C) {
	l := &w.model.library
	if l.err != "" {
		w.errorBanner(c.Part("error"), l.err, w.model.loadLibrary)
	}
	if l.notice != "" {
		w.noticeBanner(c.Part("notice"), l.notice, func() { l.notice = "" })
	}
	if !l.answered {
		if l.loading {
			w.skeleton(c, 4, libraryRowHeight)
		}
		return
	}
	if len(l.view.Agents) == 0 {
		w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.library.noAgents"))
	} else {
		w.agentNotes(c)
	}
	switch l.tab {
	case libraryServers:
		w.serversTab(c)
	case librarySkills:
		w.skillsTab(c)
	case libraryHooks:
		w.hooksTab(c)
	default:
		w.instructionsTab(c)
	}
}

// noticeBanner says why the latest change failed, by its code, with a button that puts it away.
func (w *window) noticeBanner(c ui.C, code string, dismiss func()) {
	p := &w.pal
	ui.Row(c).FillWidth().PadSides(6, 6, 6, 12).Gap(8).Radius(10).Background(p.redSoft).Items(ui.Center).Children(func() {
		ui.Icon(c, icons.CircleAlert).Size(14, 14).Color(p.red).Shrink(0)
		ui.Wrap(c, w.failureText(code)).FontSize(12).Color(p.fg).Grow(1).Shrink(1).MinWidth(0)
		if w.iconButton(c.Part("dismiss"), icons.X, i18n.Shared(w.lang, "desktop.aiWindow.dismiss"), false) {
			c.After(dismiss)
		}
	})
}

// agentNotes name the agents the page cannot change: those whose plugin does not ask to, and
// those whose files could not be read.
func (w *window) agentNotes(c ui.C) {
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
		w.aside(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.notGranted", map[string]string{"agents": strings.Join(ungranted, separator)}))
	}
	if len(unread) > 0 {
		w.aside(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.unread", map[string]string{"agents": strings.Join(unread, separator)}))
	}
}

// aside is a faint sentence between the page's sections.
func (w *window) aside(c ui.C, text string) {
	ui.Wrap(c, text).FontSize(11.5).Color(w.pal.faint).LineHeight(17).FillWidth().PadX(2)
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
func (w *window) glyph(c ui.C, icon gfx.Icon) {
	p := &w.pal
	ui.Row(c).Size(glyphSize, glyphSize).Shrink(0).Radius(8).Background(p.pill).Center().Children(func() {
		ui.Icon(c, icon).Size(16, 16).Color(p.fg2).Shrink(0)
	})
}

// itemText is an item's name over the line under it: the name in the page's type, set off by
// weight, then the tags tags declares, and the line, a command or a path in a fixed-width type when
// mono.
func (w *window) itemText(c ui.C, name string, tags func(), sub string, mono bool) {
	p := &w.pal
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
		ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(14).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			if tags != nil {
				tags()
			}
		})
		if sub != "" {
			line := ui.Text(c, sub).FontSize(12).Color(p.muted).Ellipsis().FillWidth()
			if mono {
				line.Mono().FontSize(11.5)
			}
		}
	})
}

// field is a labelled control of a dialog or an editor: the label over what control declares.
func (w *window) field(c ui.C, label string, control func()) {
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Text(c, label).FontSize(11.5).Weight(gfx.WeightMedium).Color(w.pal.fg2)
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
	if text == home {
		return "~"
	}
	separator := string(filepath.Separator)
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

// chips are the switches of an item's row in one rounded group, one for each agent the item can
// go in: on, off, in conflict with the agent's own, or not usable, with why in its tooltip; then
// All, which puts the item in every agent that can take it, or takes it out of all of them once
// every one has it. An agent whose plugin does not ask to change its files has none; the note over
// the page names it. name is what the item is named by in a change (a hook's ID).
func (w *window) chips(c ui.C, category itemCategory, name, item string, states map[string]string, click func(agent, state string)) {
	p := &w.pal
	l := &w.model.library
	shown := 0
	for _, agent := range l.view.Agents {
		if chipShown(category, agent) {
			shown++
		}
	}
	if shown == 0 {
		return
	}
	ui.Row(c).Shrink(0).Height(chipSize+6).PadX(3).Gap(2).Radius(9).Border(1, p.line).Background(p.card2).Items(ui.Center).Children(func() {
		for i, agent := range l.view.Agents {
			if !chipShown(category, agent) {
				continue
			}
			state := states[agent.Agent]
			tip, usable := w.chipTip(category, agent, state)
			chip := w.chip(c.KeyInt(i), agent.Agent, state, tip, !usable || l.busy(item))
			if chip.Clicked() {
				key := agent.Agent
				c.After(func() { click(key, state) })
			}
		}
		if shown < 2 {
			return
		}
		ui.Row(c).Width(1).Height(14).Shrink(0).Background(p.line)
		changes := w.model.allChanges(category, name, states)
		tip := i18n.Shared(w.lang, "desktop.aiWindow.library.all.on")
		if w.model.allOn(category, states) {
			tip = i18n.Shared(w.lang, "desktop.aiWindow.library.all.off")
		}
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.all")
		disabled := len(changes) == 0 || l.busy(item)
		all := ui.ButtonBase(c.Part("all"), tip).Height(chipSize).Shrink(0).PadX(7).Radius(7).Center().Tooltip(tip).
			Focus(w.focusRing()).Disabled(disabled).
			Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover))
		all.Children(func() {
			text := ui.Text(c, label).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2)
			if disabled {
				text.Color(p.faint)
			}
		})
		if all.Clicked() {
			c.After(func() { w.model.applyAll(item, changes) })
		}
	})
}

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
	}
	return agent.Targets != nil && agent.Targets.MCPServers
}

// chipTip is what an agent's switch says in its tooltip, and whether a click changes something.
func (w *window) chipTip(category itemCategory, agent agents.LibraryAgent, state string) (string, bool) {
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
	case category == categoryHooks:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.hookUnsupported", map[string]string{"agent": name}), false
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverUnsupported", map[string]string{"agent": name}), false
}

// chip is one agent's switch: its icon raised on a card when the item is on for it, faded when
// it is off, ringed in amber when the agent holds a different item of the name. It returns the
// switch, whose click and state the row reads.
func (w *window) chip(c ui.C, key, state, tip string, disabled bool) ui.Box {
	p := &w.pal
	on := state == agents.ItemOn
	button := ui.ButtonBase(c, tip).Size(chipSize, chipSize).Shrink(0).Radius(7).Center().Tooltip(tip).
		Focus(w.focusRing()).Disabled(disabled)
	switch {
	case on:
		button = button.Background(p.card).Border(1, p.line).Shadow(gfx.ShadowXS)
	case state == agents.ItemConflict:
		button = button.Border(1, p.amber)
	}
	if !on && !disabled {
		button = button.Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover))
	}
	button.Children(func() {
		icon := ui.Icon(c, w.agentGlyph(key)).Size(14, 14).Shrink(0)
		switch {
		case on:
			icon.Color(p.fg)
		case disabled:
			icon.Color(p.muted).Opacity(0.2)
		default:
			icon.Color(p.muted).Opacity(0.4)
		}
	})
	return button
}

// foundRow is the row of an item an agent holds that the library does not: its icon, name and
// the line under it, the agent that holds it, then what trailing declares.
func (w *window) foundRow(c ui.C, icon gfx.Icon, title, sub string, monoSub bool, agent agents.LibraryAgent, trailing func()) {
	p := &w.pal
	ui.Row(c).FillWidth().Height(libraryRowHeight).Shrink(0).PadSides(0, 12, 0, 14).Gap(10).Items(ui.Center).Children(func() {
		w.glyph(c, icon)
		// The name and its line give way first, but keep enough room to be read beside the tags.
		ui.Row(c).Grow(1).Shrink(1).MinWidth(140).Children(func() {
			w.itemText(c, title, nil, sub, monoSub)
		})
		ui.Row(c).Shrink(0).Gap(5).Items(ui.Center).Children(func() {
			ui.Icon(c, w.agentGlyph(agent.Agent)).Size(13, 13).Color(p.muted).Shrink(0)
			ui.Text(c, w.libraryName(agent)).FontSize(11.5).Color(p.muted)
		})
		ui.Row(c).Shrink(0).Gap(6).Items(ui.Center).Children(trailing)
	})
}

// origin is the tag of an item the agent's CLI installed itself, by the extension that did.
func (w *window) origin(c ui.C, provider string) {
	if provider != "" {
		w.tag(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.installedBy", map[string]string{"provider": provider}), tagFaint)
		return
	}
	w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.installedByAgent"), tagFaint)
}

// MCP servers.

// serversTab keeps the library's MCP servers, each with its agents' switches, then lists the
// servers agents hold that the library does not.
func (w *window) serversTab(c ui.C) {
	l := &w.model.library
	servers := l.view.Library.MCPServers
	w.intro(c, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.intro"))
	add := func() {
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.add")
		if w.textButton(c.Part("add"), label, icons.Plus, buttonAction, len(servers) >= maxLibraryItems) {
			c.After(func() { w.model.openServer("") })
		}
	}
	if len(servers) == 0 {
		w.empty(c, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.servers.emptyText"), add)
	} else {
		var keys []string
		if l.filtered() {
			keys = l.view.Matches.MCPServers
		}
		shown := matched(servers, func(server agents.LibraryServer) string { return server.Name }, keys, l.filtered())
		w.libraryFilterBar(c)
		w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(servers), l.filtered()), add)
		if len(shown) == 0 {
			w.noMatches(c)
		} else {
			w.card(c).Children(func() {
				for i, server := range shown {
					ui.Column(c.Key(server.Name)).FillWidth().Children(func() {
						if i > 0 {
							w.rule(c)
						}
						w.serverRow(c, server)
					})
				}
			})
		}
	}
	w.foundServers(c)
}

// itemOpen is the part of a library row a click on which edits the item: its icon, name and the
// line under it.
func (w *window) itemOpen(c ui.C, label string) ui.Box {
	return ui.ButtonBase(c, label).Grow(1).Shrink(1).MinWidth(0).Height(libraryRowHeight - 10).PadX(8).Gap(12).
		Items(ui.Center).Radius(8).Hover(ui.Look{}.Background(w.pal.card2)).Focus(w.focusRing())
}

// serverRow is a library server's row: a click on it or its pencil edits it, its switches put it
// in agents or take it out, and the bin removes it. The pencil and the bin show while the pointer
// or the keyboard is on the row; they keep their room, so the row does not move.
func (w *window) serverRow(c ui.C, server agents.LibraryServer) {
	l := &w.model.library
	name := server.Name
	item := "server:" + name
	row := hoverRow(c, ui.Row(c).FillWidth().Height(libraryRowHeight).Shrink(0).PadSides(0, 10, 0, 6).Gap(8).Items(ui.Center))
	row.Children(func() {
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.edit", map[string]string{"name": name})
		open := w.itemOpen(c.Part("open"), name)
		open.Children(func() {
			w.glyph(c, serverIcon(server.Transport))
			w.itemText(c, name, func() { w.tag(c, w.transportName(server.Transport), tagFaint) },
				w.serverLine(server.Transport, server.Command, server.Args, server.URL), true)
		})
		w.chips(c.Part("agents"), categoryServers, name, item, l.view.States.MCPServers[name], func(agent, state string) {
			w.serverChip(name, agent, state)
		})
		var edit, remove ui.Box
		reveal(c.Part("actions"), row).Children(func() {
			edit = w.rowButton(c.Part("edit"), icons.Pencil, label, false)
			remove = w.rowButton(c.Part("remove"), icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), l.busy(item))
		})
		if open.Clicked() || edit.Clicked() {
			c.After(func() { w.model.openServer(name) })
		}
		if remove.Clicked() {
			c.After(func() { w.askRemoveServer(name) })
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

// foundServers lists the servers agents hold that the library does not, each of which can be
// brought into the library or, when the user added it, removed from the agent.
func (w *window) foundServers(c ui.C) {
	l := &w.model.library
	type found struct {
		agent  agents.LibraryAgent
		server agents.AgentServer
	}
	var rows []found
	for _, agent := range l.view.Agents {
		for _, server := range agent.MCPServers {
			if !server.InLibrary {
				rows = append(rows, found{agent, server})
			}
		}
	}
	if len(rows) == 0 {
		return
	}
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.server.Name
	}
	w.foundBanner(c.Part("found"), libraryServers, names, func() {
		keys := rowKeys{}
		for _, row := range rows {
			// An agent can hold two servers of one name, from its own file and from a CLI plugin.
			base := row.agent.Agent + "\x00" + row.server.Origin + "\x00" + row.server.Provider + "\x00" + row.server.Name
			ui.Column(c.Key(keys.next(base))).FillWidth().Children(func() {
				w.rule(c)
				w.foundServer(c, row.agent, row.server)
			})
		}
	})
}

// foundBanner says how many items of tab's category the agents hold that the library does not,
// and names them, in a card that lists their rows once opened: there each can be brought into the
// library. names are the items' names, in the rows' order; rows declares the rows.
func (w *window) foundBanner(c ui.C, tab libraryTab, names []string, rows func()) {
	p := &w.pal
	l := &w.model.library
	open := l.foundOpen[tab]
	n := len(names)
	var title string
	switch tab {
	case librarySkills:
		title = plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.found.skillsOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.skills", map[string]string{"count": strconv.Itoa(n)}))
	case libraryHooks:
		title = plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.found.hooksOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.hooks", map[string]string{"count": strconv.Itoa(n)}))
	default:
		title = plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.found.serversOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.servers", map[string]string{"count": strconv.Itoa(n)}))
	}
	w.card(c).Children(func() {
		ui.Row(c).FillWidth().PadSides(10, 12, 10, 14).Gap(12).Items(ui.Center).Children(func() {
			ui.Row(c).Size(glyphSize, glyphSize).Shrink(0).Radius(8).Background(p.accentSoft).Center().Children(func() {
				ui.Icon(c, icons.Bot).Size(16, 16).Color(p.accent).Shrink(0)
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(13.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					w.infoButton(c.Part("note"), i18n.Shared(w.lang, "desktop.aiWindow.library.inAgentsNote"))
				})
				ui.Text(c, strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator"))).FontSize(12).Color(p.muted).
					Ellipsis().FillWidth()
			})
			label, chevron := i18n.Shared(w.lang, "desktop.aiWindow.library.found.show"), icons.ChevronDown
			if open {
				label, chevron = i18n.Shared(w.lang, "desktop.aiWindow.library.found.hide"), icons.ChevronUp
			}
			if w.textButton(c.Part("toggle"), label, chevron, buttonAction, false) {
				c.After(func() { l.foundOpen[tab] = !l.foundOpen[tab] })
			}
		})
		if open {
			rows()
		}
	})
}

// foundServer is the row of a server an agent holds that the library does not.
func (w *window) foundServer(c ui.C, agent agents.LibraryAgent, server agents.AgentServer) {
	l := &w.model.library
	line := w.serverLine(server.Transport, server.Command, server.Args, server.URL)
	w.foundRow(c, serverIcon(server.Transport), server.Name, line, true, agent, func() {
		// The names of the variables and headers can be many and long: the tag counts them, and its
		// tooltip names them.
		if names := server.EnvironmentNames; len(names) > 0 {
			text := plural(len(names), i18n.Shared(w.lang, "desktop.aiWindow.library.servers.envCountOne"),
				i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.envCount", map[string]string{"count": strconv.Itoa(len(names))}))
			tip := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.env", map[string]string{"names": strings.Join(names, ", ")})
			env := c.Part("env")
			w.tag(env, text, tagFaint).Hit(ui.ID(env), tip).Tooltip(tip)
		}
		if names := server.HeaderNames; len(names) > 0 {
			text := plural(len(names), i18n.Shared(w.lang, "desktop.aiWindow.library.servers.headersCountOne"),
				i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.headersCount", map[string]string{"count": strconv.Itoa(len(names))}))
			tip := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.headers", map[string]string{"names": strings.Join(names, ", ")})
			headers := c.Part("headers")
			w.tag(headers, text, tagFaint).Hit(ui.ID(headers), tip).Tooltip(tip)
		}
		taken := false
		for _, other := range l.view.Library.MCPServers {
			taken = taken || other.Name == server.Name
		}
		switch {
		case len(server.EnvironmentNames) > 0 || len(server.HeaderNames) > 0:
			w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.hasSecrets"), tagWarn)
		case taken:
			w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.nameTaken"), tagFaint)
		default:
			full := len(l.view.Library.MCPServers) >= maxLibraryItems
			if w.textButton(c.Part("bring"), i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, full || l.busy("server:"+server.Name)) {
				c.After(func() { w.model.bringServer(server) })
			}
		}
		if server.Origin == agents.OriginAgent {
			w.origin(c, server.Provider)
			return
		}
		if agent.Editable && agent.Targets != nil && agent.Targets.MCPServers {
			name, key := server.Name, agent.Agent
			item := "agentServer:" + key + "\x00" + name
			shown := w.libraryName(agent)
			label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.removeFromAgent", map[string]string{"agent": shown})
			if w.textButton(c.Part("removeFrom"), label, gfx.Icon{}, buttonDanger, l.busy(item)) {
				c.After(func() {
					w.model.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.confirmRemoveFromAgentTitle", map[string]string{"name": name, "agent": shown}),
						i18n.Shared(w.lang, "desktop.aiWindow.library.confirmRemoveFromAgentText"),
						i18n.Shared(w.lang, "desktop.aiWindow.library.remove"),
						func() {
							w.model.apply(key, item, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: name})
						})
				})
			}
		}
	})
}

// Instructions.

// instructionsTab edits the shared instruction sets, then lists the agents with an instruction
// file, each with whether it follows the library and the text only it gets.
func (w *window) instructionsTab(c ui.C) {
	l := &w.model.library
	d := &l.draft
	w.intro(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.intro"))
	chord, _ := keymap.Parse(ui.Primary, "s")
	note := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.note", map[string]string{"shortcut": shortcuts.Keycaps(chord)})
	w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.shared"), note, func() {
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.newSet")
		if w.textButton(c.Part("newSet"), label, icons.Plus, buttonAction, len(d.sets) >= maxInstructionSets || l.saving) {
			c.After(w.model.newSet)
		}
	})
	if len(d.sets) == 0 {
		w.empty(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.emptyText"), nil)
	} else {
		w.card(c).Children(func() {
			for i, set := range d.sets {
				ui.Column(c.Key(set.ID)).FillWidth().Children(func() {
					if i > 0 {
						w.rule(c)
					}
					w.setRow(c, set)
				})
			}
		})
	}

	var following []agents.LibraryAgent
	for _, agent := range l.view.Agents {
		if agent.MayConfigure && agent.Instructions != nil {
			following = append(following, agent)
		}
	}
	w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.agents"),
		i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.agentsNote"), nil)
	if len(following) == 0 {
		w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.noAgents"))
		return
	}
	w.card(c).Children(func() {
		for i, agent := range following {
			ui.Column(c.Key(agent.Agent)).FillWidth().Children(func() {
				if i > 0 {
					w.rule(c)
				}
				w.instructionAgent(c, agent)
			})
		}
	})
}

// setChanged says the draft's set differs from the set of its ID last saved; a new set does.
func (l *libraryModel) setChanged(set *agents.InstructionSet) bool {
	for _, saved := range l.view.Library.Instructions.Sets {
		if saved.ID == set.ID {
			return saved != *set
		}
	}
	return true
}

// setRow is an instruction set's row: the radio that makes it the one agents get, its name over
// its first line, and, open, its editor.
func (w *window) setRow(c ui.C, set *agents.InstructionSet) {
	p := &w.pal
	l := &w.model.library
	d := &l.draft
	id := set.ID
	active := d.active == id
	open := l.openSet == id
	name := strings.TrimSpace(set.Name)
	if name == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.untitled")
	}
	ui.Row(c).FillWidth().Height(libraryRowHeight).Shrink(0).PadSides(0, 10, 0, 10).Gap(6).Items(ui.Center).Children(func() {
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.use", map[string]string{"name": name})
		radio := ui.ButtonBase(c.Part("use"), label).Size(30, 30).Shrink(0).Radius(8).Center().Tooltip(label).
			Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing()).Disabled(l.saving)
		radio.Children(func() {
			ring := p.line
			if active {
				ring = p.accent
			}
			ui.Row(c).Size(16, 16).Shrink(0).Radius(8).Border(1.5, ring).Center().Children(func() {
				if active {
					ui.Row(c).Size(8, 8).Radius(4).Background(p.accent)
				}
			})
		})
		if radio.Clicked() && !active {
			c.After(func() { d.active = id })
		}
		row := ui.ButtonBase(c.Part("open"), name).Grow(1).Shrink(1).MinWidth(0).Height(libraryRowHeight - 10).PadX(8).Gap(10).
			Items(ui.Center).Radius(8).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
		row.Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(c, name).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					if active {
						w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.inUse"), tagAccent)
					}
					if l.setChanged(set) {
						w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.notSaved"), tagWarn)
					}
				})
				if preview := firstLine(set.Text); preview != "" {
					ui.Text(c, preview).FontSize(11.5).Color(p.muted).Ellipsis().FillWidth()
				} else {
					ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.emptySet")).FontSize(11.5).Color(p.faint).Ellipsis().FillWidth()
				}
			})
			chevron := icons.ChevronRight
			if open {
				chevron = icons.ChevronDown
			}
			ui.Icon(c, chevron).Size(14, 14).Color(p.faint).Shrink(0)
		})
		if row.Clicked() {
			c.After(func() {
				if l.openSet == id {
					l.openSet = ""
				} else {
					l.openSet = id
				}
				l.removingSet = ""
			})
		}
	})
	if open {
		w.setEditor(c.Part("editor"), set)
	}
}

// setEditor edits an open set: its name, its text, and the buttons that make it the one in use
// and remove it, the removal asking once more in place.
func (w *window) setEditor(c ui.C, set *agents.InstructionSet) {
	p := &w.pal
	l := &w.model.library
	id := set.ID
	ui.Column(c).FillWidth().PadSides(4, 14, 14, openIndent).Gap(10).Background(p.card2).Children(func() {
		nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.setName")
		w.field(c, nameLabel, func() {
			ui.TextField(c.Part("name"), &set.Name, nameLabel, "").FillWidth()
		})
		textLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.setText")
		w.field(c, textLabel, func() {
			ui.TextArea(c.Part("text"), &set.Text, textLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.setTextPlaceholder")).
				FillWidth().Height(220).FontSize(12.5)
		})
		ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			if l.draft.active != id {
				if w.textButton(c.Part("activate"), i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.activate"), gfx.Icon{}, buttonAction, l.saving) {
					c.After(func() { l.draft.active = id })
				}
			}
			ui.Spacer(c)
			if l.removingSet != id {
				if w.textButton(c.Part("remove"), i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.removeSet"), icons.Trash2, buttonDanger, l.saving) {
					c.After(func() { l.removingSet = id })
				}
				return
			}
			ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.removeSetAsk")).FontSize(12).Color(p.fg2).Shrink(1).Ellipsis()
			if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
				c.After(func() { l.removingSet = "" })
			}
			if w.textButton(c.Part("confirmRemove"), i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDangerFill, l.saving) {
				c.After(func() { w.model.removeSet(id) })
			}
		})
	})
}

// instructionAgent is an agent's row under the sets: its instruction file and the file's state,
// the button that writes the file when it lags the library, the switch that has it follow the
// library, and, open, the text only it gets.
func (w *window) instructionAgent(c ui.C, agent agents.LibraryAgent) {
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
	ui.Row(c).FillWidth().Height(libraryRowHeight).Shrink(0).PadSides(0, 14, 0, 6).Gap(8).Items(ui.Center).Children(func() {
		row := ui.ButtonBase(c.Part("open"), name).Grow(1).Shrink(1).MinWidth(0).Height(libraryRowHeight - 10).PadX(8).Gap(10).
			Items(ui.Center).Radius(8).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
		row.Children(func() {
			w.glyph(c, w.agentGlyph(key))
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(c, name).FontSize(13).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					w.fileState(c, file.State)
				})
				ui.Text(c, w.homePath(file.Path)).Mono().FontSize(11.5).Color(p.faint).Ellipsis().FillWidth()
			})
			chevron := icons.ChevronRight
			if open {
				chevron = icons.ChevronDown
			}
			ui.Icon(c, chevron).Size(14, 14).Color(p.faint).Shrink(0)
		})
		if row.Clicked() {
			c.After(func() {
				if l.openAgent == key {
					l.openAgent = ""
				} else {
					l.openAgent = key
				}
			})
		}
		if saved.Enabled {
			switch file.State {
			case "written", "empty", "absent":
				if w.textButton(c.Part("write"), i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.write"), icons.Download, buttonAction, busy || l.dirty()) {
					c.After(func() { w.model.writeInstructions(key, false) })
				}
			case "other":
				if w.textButton(c.Part("replace"), i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.replace"), icons.Download, buttonAction, busy || l.dirty()) {
					path := w.homePath(file.Path)
					c.After(func() {
						w.model.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.confirmReplaceTitle", map[string]string{"agent": name}),
							i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.confirmReplaceText", map[string]string{"path": path}),
							i18n.Shared(w.lang, "desktop.aiWindow.library.replace"),
							func() { w.model.writeInstructions(key, true) })
					})
				}
			}
		}
		follow := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.follow", map[string]string{"agent": name})
		w.toggle(c.Part("follow"), &settings.Enabled, follow, busy)
	})
	if open {
		ui.Column(c.Part("own")).FillWidth().PadSides(0, 14, 14, openIndent).Gap(8).Children(func() {
			own := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.instructions.own", map[string]string{"agent": name})
			ui.Wrap(c, own).FontSize(11.5).Color(p.muted).LineHeight(17).FillWidth()
			ui.TextArea(c.Part("extra"), &settings.Extra, own, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.ownPlaceholder")).
				FillWidth().Height(120).FontSize(12.5).Disabled(l.saving)
		})
	}
}

// fileState is the tag of an instruction file's state.
func (w *window) fileState(c ui.C, state string) {
	switch state {
	case "absent":
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.state.absent"), tagFaint)
	case "empty":
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.state.empty"), tagFaint)
	case "current":
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.state.current"), tagGreen)
	case "written":
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.state.written"), tagAccent)
	case "other":
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.state.other"), tagWarn)
	case "tooLarge":
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.state.tooLarge"), tagWarn)
	case "unreadable":
		w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.state.unreadable"), tagRed)
	}
}

// libraryBar floats over the bottom of the Library page while the instructions hold changes not
// saved: what keeps them from being saved, or that they are not saved, with Discard and Save.
// The primary key and S save them too.
func (w *window) libraryBar(c ui.C) {
	p := &w.pal
	l := &w.model.library
	if !l.dirty() && !l.saving {
		return
	}
	if ui.Shortcut(c, ui.Primary, "s") {
		c.After(w.model.saveInstructions)
	}
	problem := l.draft.problemKey()
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(16).Justify(ui.Center).Children(func() {
		ui.Row(c).Shrink(0).PadSides(7, 8, 7, 14).Gap(10).Radius(11).Background(p.pop).Border(1, p.line).Shadow(gfx.ShadowMD).
			Items(ui.Center).Children(func() {
			ui.Row(c).Size(7, 7).Radius(3.5).Background(p.amber).Shrink(0)
			if problem != "" {
				ui.Text(c, w.problemText(problem)).FontSize(12).Color(p.red)
			} else {
				ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.bar.unsaved")).FontSize(12).Color(p.fg)
			}
			if w.textButton(c.Part("discard"), i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.bar.discard"), gfx.Icon{}, buttonGhost, l.saving) {
				c.After(w.model.discardInstructions)
			}
			save := i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.bar.save")
			if l.saving {
				save = i18n.Shared(w.lang, "desktop.aiWindow.library.instructions.bar.saving")
			}
			if w.textButton(c.Part("save"), save, gfx.Icon{}, buttonPrimary, l.saving || problem != "") {
				c.After(w.model.saveInstructions)
			}
		})
	})
}

// Skills.

// skillsTab keeps the library's skills, each with its agents' switches, then lists the skills
// agents hold that the library does not.
func (w *window) skillsTab(c ui.C) {
	l := &w.model.library
	skills := l.view.Skills
	w.intro(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.intro"))
	add := func() {
		if w.textButton(c.Part("import"), i18n.Shared(w.lang, "desktop.aiWindow.library.skills.import"), icons.FolderInput, buttonAction, l.busy("skills")) {
			c.After(w.model.chooseSkill)
		}
	}
	if len(skills) == 0 {
		w.empty(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.skills.emptyText"), add)
	} else {
		var keys []string
		if l.filtered() {
			keys = l.view.Matches.Skills
		}
		shown := matched(skills, func(skill agents.LibrarySkill) string { return skill.Name }, keys, l.filtered())
		w.libraryFilterBar(c)
		w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(skills), l.filtered()), add)
		if len(shown) == 0 {
			w.noMatches(c)
		} else {
			w.card(c).Children(func() {
				for i, skill := range shown {
					ui.Column(c.Key(skill.Name)).FillWidth().Children(func() {
						if i > 0 {
							w.rule(c)
						}
						w.skillRow(c, skill)
					})
				}
			})
		}
	}
	w.foundSkills(c)
}

// skillRow is a library skill's row: its name and description, its agents' switches, which link
// it into the agents' skills or unlink it, and the bin that deletes it, which shows while the
// pointer or the keyboard is on the row.
func (w *window) skillRow(c ui.C, skill agents.LibrarySkill) {
	l := &w.model.library
	name := skill.Name
	item := "skill:" + name
	row := hoverRow(c, ui.Row(c).FillWidth().Height(libraryRowHeight).Shrink(0).PadSides(0, 10, 0, 14).Gap(12).Items(ui.Center))
	row.Children(func() {
		w.glyph(c, icons.Sparkles)
		description := skill.Description
		if description == "" {
			description = i18n.Shared(w.lang, "desktop.aiWindow.library.skills.noDescription")
		}
		w.itemText(c, name, nil, description, false)
		w.chips(c.Part("agents"), categorySkills, name, item, skill.Agents, func(agent, state string) {
			w.model.toggleSkill(name, agent, state)
		})
		var remove ui.Box
		reveal(c.Part("actions"), row).Children(func() {
			remove = w.rowButton(c.Part("remove"), icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), l.busy(item))
		})
		if remove.Clicked() {
			on := w.agentLabels(agentsWith(skill.Agents, agents.ItemOn))
			c.After(func() {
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

// foundSkills lists the skills agents hold outside the library: their own, which can be brought
// in, links to elsewhere, and the skills their extensions provide, which only show.
func (w *window) foundSkills(c ui.C) {
	l := &w.model.library
	inLibrary := make(map[string]bool, len(l.view.Skills))
	for _, skill := range l.view.Skills {
		inLibrary[skill.Name] = true
	}
	type found struct {
		agent agents.LibraryAgent
		skill agents.AgentSkill
	}
	var rows []found
	var provided []found
	var unread []string
	for _, agent := range l.view.Agents {
		if agent.Skills != nil {
			if agent.Skills.Error != "" {
				unread = append(unread, w.libraryName(agent))
			}
			for _, skill := range agent.Skills.Items {
				if skill.Kind != "library" {
					rows = append(rows, found{agent, skill})
				}
			}
		}
		for _, skill := range agent.ProvidedSkills {
			provided = append(provided, found{agent, agents.AgentSkill{Name: skill.Name, Description: skill.Description, Kind: "provided:" + skill.Provider}})
		}
	}
	rows = append(rows, provided...)
	for _, name := range unread {
		w.aside(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.unreadable", map[string]string{"agent": name}))
	}
	if len(rows) == 0 {
		return
	}
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.skill.Name
	}
	w.foundBanner(c.Part("found"), librarySkills, names, func() {
		keys := rowKeys{}
		for _, row := range rows {
			ui.Column(c.Key(keys.next(row.agent.Agent + "\x00" + row.skill.Kind + "\x00" + row.skill.Name))).FillWidth().Children(func() {
				w.rule(c)
				skill := row.skill
				w.foundRow(c, icons.Sparkles, skill.Name, skill.Description, false, row.agent, func() {
					switch {
					case skill.Kind == "own" && inLibrary[skill.Name]:
						w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.nameTaken"), tagFaint)
					case skill.Kind == "own":
						key, name := row.agent.Agent, skill.Name
						if w.textButton(c.Part("bring"), i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, l.busy("skill:"+name) || l.busy("skills")) {
							c.After(func() { w.model.importSkill(agents.SkillImport{Agent: key, Name: name}) })
						}
					case skill.Kind == "link":
						w.tag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.link"), tagFaint)
					default:
						w.origin(c, strings.TrimPrefix(skill.Kind, "provided:"))
					}
				})
			})
		}
	})
}

// Hooks.

// hooksTab keeps the library's hooks, each with its agents' switches, then lists the hooks
// agents run that the library does not hold.
func (w *window) hooksTab(c ui.C) {
	l := &w.model.library
	hooks := l.view.Library.Hooks
	w.intro(c, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.intro"))
	add := func() {
		if w.textButton(c.Part("add"), i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.add"), icons.Plus, buttonAction, len(hooks) >= maxLibraryItems) {
			c.After(func() { w.model.openHook("") })
		}
	}
	if len(hooks) == 0 {
		w.empty(c, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.emptyTitle"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.emptyText"), add)
	} else {
		var keys []string
		if l.filtered() {
			keys = l.view.Matches.Hooks
		}
		shown := matched(hooks, func(hook agents.LibraryHook) string { return hook.ID }, keys, l.filtered())
		w.libraryFilterBar(c)
		w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(hooks), l.filtered()), add)
		if len(shown) == 0 {
			w.noMatches(c)
		} else {
			w.card(c).Children(func() {
				for i, hook := range shown {
					ui.Column(c.Key(hook.ID)).FillWidth().Children(func() {
						if i > 0 {
							w.rule(c)
						}
						w.hookRow(c, hook)
					})
				}
			})
		}
	}
	w.foundHooks(c)
}

// hookTags are the tags after a hook's event: its matcher and its timeout.
func (w *window) hookTags(c ui.C, matcher string, timeoutSeconds uint32) {
	if matcher != "" {
		w.codeTag(c, matcher, tagPlain)
	}
	if timeoutSeconds > 0 {
		w.tag(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.hooks.timeoutTag", map[string]string{"seconds": strconv.FormatUint(uint64(timeoutSeconds), 10)}), tagFaint)
	}
}

// hookRow is a library hook's row: a click on it edits it, its switches put it in agents or take
// it out, and the bin removes it.
func (w *window) hookRow(c ui.C, hook agents.LibraryHook) {
	l := &w.model.library
	id := hook.ID
	item := "hook:" + id
	row := hoverRow(c, ui.Row(c).FillWidth().Height(libraryRowHeight).Shrink(0).PadSides(0, 10, 0, 6).Gap(8).Items(ui.Center))
	row.Children(func() {
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.hooks.edit", map[string]string{"event": hook.Event})
		open := w.itemOpen(c.Part("open"), hook.Event)
		open.Children(func() {
			w.glyph(c, icons.Webhook)
			w.itemText(c, hook.Event, func() { w.hookTags(c, hook.Matcher, hook.TimeoutSeconds) }, w.homeText(hook.Command), true)
		})
		w.chips(c.Part("agents"), categoryHooks, id, item, l.view.States.Hooks[id], func(agent, state string) {
			w.model.toggleHook(id, agent, state)
		})
		var edit, remove ui.Box
		reveal(c.Part("actions"), row).Children(func() {
			edit = w.rowButton(c.Part("edit"), icons.Pencil, label, false)
			remove = w.rowButton(c.Part("remove"), icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), l.busy(item))
		})
		if open.Clicked() || edit.Clicked() {
			c.After(func() { w.model.openHook(id) })
		}
		if remove.Clicked() {
			c.After(func() { w.askRemoveHook(id) })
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
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.hooks.confirmRemoveTitle", map[string]string{"event": hook.Event})
	w.model.ask(title, w.removeText(on), i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), func() { w.model.removeHook(id) })
}

// foundHooks lists the hooks agents run that the library does not hold, each of which can be
// brought into the library or, when the user added it, removed from the agent.
func (w *window) foundHooks(c ui.C) {
	l := &w.model.library
	type found struct {
		agent agents.LibraryAgent
		hook  agents.AgentHook
		at    int
	}
	var rows []found
	for _, agent := range l.view.Agents {
		for i, hook := range agent.Hooks {
			if !hook.InLibrary {
				rows = append(rows, found{agent, hook, i})
			}
		}
	}
	if len(rows) == 0 {
		return
	}
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.hook.Event
	}
	w.foundBanner(c.Part("found"), libraryHooks, names, func() {
		for _, row := range rows {
			ui.Column(c.Key(row.agent.Agent + "\x00" + strconv.Itoa(row.at))).FillWidth().Children(func() {
				w.rule(c)
				w.foundHook(c, row.agent, row.hook)
			})
		}
	})
}

// foundHook is the row of a hook an agent runs that the library does not hold.
func (w *window) foundHook(c ui.C, agent agents.LibraryAgent, hook agents.AgentHook) {
	l := &w.model.library
	w.foundRow(c, icons.Webhook, hook.Event, w.homeText(hook.Command), true, agent, func() {
		w.hookTags(c, hook.Matcher, hook.TimeoutSeconds)
		full := len(l.view.Library.Hooks) >= maxLibraryItems
		if w.textButton(c.Part("bring"), i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, full) {
			c.After(func() { w.model.bringHook(hook) })
		}
		if hook.Origin == agents.OriginAgent {
			w.origin(c, hook.Provider)
			return
		}
		if !agent.Editable || agent.Targets == nil || !agent.Targets.Hooks {
			return
		}
		key := agent.Agent
		spec := &agents.HookSpec{Event: hook.Event, Matcher: hook.Matcher, Command: hook.Command, TimeoutSeconds: hook.TimeoutSeconds}
		item := "agentHook:" + key + "\x00" + hook.Event + "\x00" + hook.Matcher + "\x00" + hook.Command
		shown := w.libraryName(agent)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.removeFromAgent", map[string]string{"agent": shown})
		if w.textButton(c.Part("removeFrom"), label, gfx.Icon{}, buttonDanger, l.busy(item)) {
			c.After(func() {
				w.model.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.confirmRemoveFromAgentTitle", map[string]string{"name": hook.Event, "agent": shown}),
					i18n.Shared(w.lang, "desktop.aiWindow.library.confirmRemoveFromAgentText"),
					i18n.Shared(w.lang, "desktop.aiWindow.library.remove"),
					func() { w.model.apply(key, item, agents.LibraryChange{Category: "hooks", Op: "remove", Hook: spec}) })
			})
		}
	})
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

// eventRows packs event names into rows no wider than width, by the width a name's button takes
// at the dialog's size; Viva lays rows out without wrapping them.
func eventRows(events []string, width float32) [][]string {
	var rows [][]string
	var used float32
	for _, event := range events {
		size := 6.5*float32(len(event)) + 18
		if len(rows) == 0 || used+size > width {
			rows = append(rows, nil)
			used = 0
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], event)
		used += size + 4
	}
	return rows
}

// Dialogs.

// libraryOverlays are the Library page's dialogs: a server's, a hook's and the confirmation.
func (w *window) libraryOverlays(c ui.C) {
	l := &w.model.library
	if l.server.open {
		w.serverDialog(c.Part("server"))
	}
	if l.hook.open {
		w.hookDialog(c.Part("hook"))
	}
	if l.confirm.open {
		w.confirmDialog(c.Part("confirm"))
	}
}

// serverDialog adds a server to the library or edits one.
func (w *window) serverDialog(c ui.C) {
	p := &w.pal
	l := &w.model.library
	d := &l.server
	title := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.addTitle")
	if d.editing != "" {
		title = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.editTitle")
	}
	ui.Modal(c, &d.open, title, ui.ModalSpec{Width: dialogWidth}, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.name")
			w.field(c, nameLabel, func() {
				ui.TextField(c.Part("name"), &d.name, nameLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.namePlaceholder")).FillWidth().Mono()
			})
			w.field(c, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.runsAs"), func() {
				options := make([]segment, len(serverTransports))
				for i, transport := range serverTransports {
					options[i] = segment{label: w.transportName(transport), icon: serverIcon(transport)}
				}
				if picked, changed := w.segmented(c.Part("transport"), options, d.transport); changed {
					c.After(func() { d.transport = picked })
				}
			})
			if serverTransports[d.transport] == "stdio" {
				commandLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.command")
				w.field(c, commandLabel, func() {
					ui.TextField(c.Part("command"), &d.command, commandLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.commandPlaceholder")).FillWidth().Mono()
				})
				argsLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.args")
				w.field(c, argsLabel, func() {
					ui.TextArea(c.Part("args"), &d.args, argsLabel, "").FillWidth().Height(90).FontSize(12.5)
				})
			} else {
				urlLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.servers.url")
				w.field(c, urlLabel, func() {
					ui.TextField(c.Part("url"), &d.url, urlLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.urlPlaceholder")).FillWidth().Mono()
				})
			}
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.secretsNote")).FontSize(11.5).Color(p.faint).LineHeight(17).FillWidth()
			if d.problem != "" {
				ui.Wrap(c, w.problemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
			}
		})
	}, func() {
		if d.editing != "" {
			if w.textButton(c.Part("remove"), i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDanger, false) {
				name := d.editing
				c.After(func() {
					d.open = false
					w.askRemoveServer(name)
				})
			}
		}
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			c.After(func() { d.open = false })
		}
		if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
			c.After(w.model.saveServer)
		}
	})
}

// hookDialog adds a hook to the library or edits one; the events the agents run are a click
// away.
func (w *window) hookDialog(c ui.C) {
	p := &w.pal
	l := &w.model.library
	d := &l.hook
	title := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.addTitle")
	if d.editing != "" {
		title = i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.editTitle")
	}
	events := w.hookEvents()
	ui.Modal(c, &d.open, title, ui.ModalSpec{Width: dialogWidth}, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			eventLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.event")
			w.field(c, eventLabel, func() {
				ui.TextField(c.Part("event"), &d.event, eventLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.eventPlaceholder")).FillWidth().Mono()
				if len(events) == 0 {
					return
				}
				ui.Column(c).FillWidth().Gap(4).PadTop(2).Children(func() {
					for r, row := range eventRows(events, eventsWidth) {
						ui.Row(c.KeyInt(r)).Gap(4).Items(ui.Center).Children(func() {
							for i, event := range row {
								if w.eventButton(c.KeyInt(i), event, strings.TrimSpace(d.event) == event) {
									c.After(func() { d.event = event })
								}
							}
						})
					}
				})
			})
			matcherLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcher")
			w.field(c, matcherLabel, func() {
				ui.TextField(c.Part("matcher"), &d.matcher, matcherLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.matcherPlaceholder")).FillWidth().Mono()
			})
			commandLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.command")
			w.field(c, commandLabel, func() {
				ui.TextArea(c.Part("command"), &d.command, commandLabel, "").FillWidth().Height(72).FontSize(12.5)
			})
			timeoutLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.timeout")
			w.field(c, timeoutLabel, func() {
				ui.TextField(c.Part("timeout"), &d.timeout, timeoutLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.timeoutPlaceholder")).Width(140)
			})
			if d.problem != "" {
				ui.Wrap(c, w.problemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
			}
		})
	}, func() {
		if d.editing != "" {
			if w.textButton(c.Part("remove"), i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDanger, false) {
				id := d.editing
				c.After(func() {
					d.open = false
					w.askRemoveHook(id)
				})
			}
		}
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			c.After(func() { d.open = false })
		}
		if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
			c.After(w.model.saveHook)
		}
	})
}

// eventButton is an event's name under the hook dialog's event field: a click puts it in the
// field. The event the field holds is lit.
func (w *window) eventButton(c ui.C, event string, chosen bool) bool {
	p := &w.pal
	button := ui.ButtonBase(c, event).Height(22).Shrink(0).PadX(7).Radius(6).Items(ui.Center).Focus(w.focusRing())
	ink := p.fg2
	if chosen {
		ink = p.accent
		button = button.Background(p.accentSoft)
	} else {
		button = button.Background(p.pill).Hover(ui.Look{}.Background(p.pillHover))
	}
	button.Children(func() {
		ui.Text(c, event).Mono().FontSize(11).Color(ink)
	})
	return button.Clicked()
}

// confirmDialog asks before a change that removes or replaces something.
func (w *window) confirmDialog(c ui.C) {
	d := &w.model.library.confirm
	ui.Modal(c, &d.open, d.title, ui.ModalSpec{Description: d.text, Width: confirmWidth}, nil, func() {
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			c.After(func() {
				d.open = false
				d.run = nil
			})
		}
		if w.textButton(c.Part("confirm"), d.action, gfx.Icon{}, buttonDangerFill, false) {
			run := d.run
			c.After(func() {
				d.open = false
				d.run = nil
				if run != nil {
					run()
				}
			})
		}
	})
}

// rowKeys names the rows of one list for Key, which must be unique among siblings: a row by its
// base, and a base already used by how many rows took it before, so the names stay put while
// the list holds the same rows.
type rowKeys map[string]int

func (k rowKeys) next(base string) string {
	n := k[base]
	k[base] = n + 1
	if n == 0 {
		return base
	}
	return base + "\x00" + strconv.Itoa(n)
}
