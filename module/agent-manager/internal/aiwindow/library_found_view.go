package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// What agents hold outside the library, listed once for each item however many agents hold it.

// foundBanner says how many items of tab's category the agents hold that the library does not,
// and names them, in a card that lists their rows once opened: there each can be brought into the
// library, alone, with the ones selected, or all at once. names are the items' names, in the rows'
// order; rows declares the rows.
func (w *window) foundBanner(tab libraryTab, names []string, rows func()) {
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
	case librarySubagents:
		title = plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.found.subagentsOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.subagents", map[string]string{"count": strconv.Itoa(n)}))
	case libraryCommands:
		title = plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.found.commandsOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.commands", map[string]string{"count": strconv.Itoa(n)}))
	case libraryRules:
		title = plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.found.rulesOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.rules", map[string]string{"count": strconv.Itoa(n)}))
	case libraryEnvironment:
		title = plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.found.environmentOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.environment", map[string]string{"count": strconv.Itoa(n)}))
	default:
		title = plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.found.serversOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.servers", map[string]string{"count": strconv.Itoa(n)}))
	}
	importable := len(l.importableKeys(tab))
	w.card().Children(func() {
		ui.Row().FillWidth().PadSides(10, 12, 10, 14).Gap(10).Items(ui.Center).Children(func() {
			ui.Row().Size(itemGlyphSize, itemGlyphSize).Shrink(0).Radius(7).Background(p.accentSoft).Center().Children(func() {
				ui.Icon(icons.Bot).Size(14, 14).Color(p.accent).Shrink(0)
			})
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(title).FontSize(13.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
					ui.Part("note")
					w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.library.inAgentsNote"))
				})
				ui.Text(strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator"))).FontSize(12).Color(p.muted).
					Ellipsis().FillWidth()
			})
			if importable > 0 {
				busy := l.libraryFull(tab) || l.busy(tabBusyKey(tab))
				ui.Part("importAll")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.found.importAll"), icons.Download, buttonAction, busy) {
					ui.After(func() { w.model.importFound(tab, nil) })
				}
			}
			label, chevron := i18n.Shared(w.lang, "desktop.aiWindow.library.found.show"), icons.ChevronDown
			if open {
				label, chevron = i18n.Shared(w.lang, "desktop.aiWindow.library.found.hide"), icons.ChevronUp
			}
			ui.Part("toggle")
			if w.textButton(label, chevron, buttonAction, false) {
				ui.After(func() { l.foundOpen[tab] = !l.foundOpen[tab] })
			}
		})
		if open {
			rows()
		}
	})
}

// foundGroupRow is the row of an item agents hold outside the library, once for all of them: a
// box that selects it when the library can take it in, its icon, name, tags and the line under it,
// the agents that hold it, what trailing declares, and the chevron that shows each agent's own
// copy under it. detail declares those copies.
func (w *window) foundGroupRow(tab libraryTab, key string, icon gfx.Icon, title string, tags func(), sub string, mono bool,
	holders []agents.LibraryAgent, importable bool, trailing, detail func()) {
	p := &w.pal
	l := &w.model.library
	copiesKey := foundDetailKey(tab, key)
	open := l.foundDetail[copiesKey]
	ui.Column().FillWidth().Children(func() {
		row := hoverRow(ui.Row().FillWidth().Height(itemRowHeight).Shrink(0).PadSides(0, 12, 0, itemInset).Gap(10).Items(ui.Center))
		row.Children(func() {
			if importable {
				w.pickBox(tab, key, title, true)
			} else {
				ui.Part("nopick")
				ui.Row().Size(pickSlot, pickSlot).Shrink(0)
			}
			ui.Part("name")
			ui.Row().Grow(1).Shrink(1).MinWidth(140).PadX(6).Gap(10).Items(ui.Center).Children(func() {
				w.itemGlyph(icon)
				w.itemText(title, tags, sub, mono)
			})
			ui.Part("holders")
			w.holderIcons(holders)
			ui.Part("trailing")
			ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(trailing)
			tip := i18n.Shared(w.lang, "desktop.aiWindow.library.found.detail")
			chevron := icons.ChevronRight
			if open {
				tip, chevron = i18n.Shared(w.lang, "desktop.aiWindow.library.found.detailHide"), icons.ChevronDown
			}
			ui.Part("detail")
			if w.iconButton(chevron, tip, false) {
				ui.After(func() { l.foundDetail[copiesKey] = !open })
			}
		})
		if open {
			ui.Part("copies")
			ui.Column().FillWidth().Background(p.card2).Children(detail)
		}
	})
}

// foundDetailKey names the group of found items of the tab named key in the state of which groups
// show each agent's own copy.
func foundDetailKey(tab libraryTab, key string) string {
	return strconv.Itoa(int(tab)) + "\x00" + key
}

// holderIcons are the icons of the agents that hold an item, each once, on small tiles; resting
// the pointer on them names the agents.
func (w *window) holderIcons(holders []agents.LibraryAgent) {
	p := &w.pal
	names := make([]string, len(holders))
	for i, agent := range holders {
		names[i] = w.libraryName(agent)
	}
	tip := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.holders", map[string]string{
		"agents": strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator")),
	})
	ui.Row().Shrink(0).Gap(3).Items(ui.Center).Hit(ui.ID(), tip).Tooltip(tip).Children(func() {
		for i, agent := range holders {
			ui.KeyInt(i)
			ui.Row().Size(22, 22).Shrink(0).Radius(6).Background(p.pill).Center().Children(func() {
				ui.Icon(w.agentGlyph(agent.Agent)).Size(13, 13).Color(p.muted).Shrink(0)
			})
		}
	})
}

// foundRow is the row of one agent's own copy of an item it holds that the library does not: its
// icon, name and the line under it, the agent that holds it, then what trailing declares.
func (w *window) foundRow(icon gfx.Icon, title, sub string, monoSub bool, agent agents.LibraryAgent, trailing func()) {
	p := &w.pal
	ui.Row().FillWidth().Height(itemRowHeight).Shrink(0).PadSides(0, 12, 0, itemInset+pickSlot+10+6).Gap(10).Items(ui.Center).Children(func() {
		w.itemGlyph(icon)
		// The name and its line give way first, but keep enough room to be read beside the tags.
		ui.Row().Grow(1).Shrink(1).MinWidth(140).Children(func() {
			w.itemText(title, nil, sub, monoSub)
		})
		ui.Row().Shrink(0).Gap(5).Items(ui.Center).Children(func() {
			ui.Icon(w.agentGlyph(agent.Agent)).Size(13, 13).Color(p.muted).Shrink(0)
			ui.Text(w.libraryName(agent)).FontSize(11.5).Color(p.muted)
		})
		ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(trailing)
	})
}

// origin is the tag of an item the agent's CLI installed itself, by the extension that did.
func (w *window) origin(provider string) {
	if provider != "" {
		w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.installedBy", map[string]string{"provider": provider}), tagFaint)
		return
	}
	w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.installedByAgent"), tagFaint)
}

// copiesTag says an item is held in several configurations: its row lists the agents once, and
// the copies are under it.
func (w *window) copiesTag(n int) {
	if n > 1 {
		w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.copies", map[string]string{"count": strconv.Itoa(n)}), tagFaint)
	}
}

// foundServers lists the servers agents hold that the library does not, one row for each name
// with the agents that hold it. Each can be brought into the library or, when the user added it,
// removed from the agent in the copies under the row.
func (w *window) foundServers() {
	l := &w.model.library
	groups := l.foundServerGroups()
	if len(groups) == 0 {
		return
	}
	names := make([]string, len(groups))
	for i, group := range groups {
		names[i] = group.key
	}
	ui.Part("found")
	w.foundBanner(libraryServers, names, func() {
		for _, group := range groups {
			ui.Key(group.key)
			ui.Column().FillWidth().Children(func() {
				w.rule()
				w.foundServerGroup(group)
			})
		}
	})
}

// foundServerGroup is the row of a server by name, and under it, when opened, each agent's copy.
// Core says whether the library can take it in and from which agent's copy, values included, or
// why not.
func (w *window) foundServerGroup(group foundGroup[heldServer]) {
	l := &w.model.library
	first, found := group.holders[0].server, group.holders[0].group
	source, importable := l.serverImport(group)
	holders := heldAgents(group, func(held heldServer) agents.LibraryAgent { return held.agent })
	tags := func() {
		w.rowTag(w.transportName(first.Transport), tagFaint)
		w.copiesTag(len(group.holders))
		if found.Variants > 1 {
			w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.variants", map[string]string{"count": strconv.Itoa(found.Variants)}), tagFaint)
		}
	}
	trailing := func() {
		if !importable {
			ui.Part("reason")
			w.foundReason(found.Reason)
			return
		}
		if found.ValuesMissing {
			ui.Part("missing")
			w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valuesMissing"),
				i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valuesMissingTip"), tagWarn)
		}
		busy := l.busy("server:"+group.key) || l.busy(tabBusyKey(libraryServers))
		ui.Part("bring")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, busy) {
			ui.After(func() { w.model.bringServer(source.agent, source.name) })
		}
	}
	w.foundGroupRow(libraryServers, group.key, serverIcon(first.Transport), group.key, tags,
		w.serverLine(first.Transport, first.Command, first.Args, first.URL), true, holders, importable, trailing, func() {
			var keys rowkey.Keys
			taken := importedCopies(group)
			for i, held := range group.holders {
				// An agent can hold two servers of one name, from its own file and from a CLI plugin.
				base := held.agent.Agent + "\x00" + held.server.Origin + "\x00" + held.server.Provider
				ui.Key(keys.Next(base))
				ui.Column().FillWidth().Children(func() {
					w.rule()
					w.foundServer(held, importable && taken[i])
				})
			}
		})
}

// importedCopies are the places in a group of the copies an import from their agent takes: of each
// agent's copies, its first own one, or else its first. Core takes the agent's own copy before one
// a CLI plugin brings, so only the copy it takes offers the import.
func importedCopies(group foundGroup[heldServer]) map[int]bool {
	taken := map[int]bool{}
	chosen := map[string]int{}
	for i, held := range group.holders {
		at, seen := chosen[held.agent.Agent]
		own := held.server.Origin != agents.OriginAgent
		if !seen || own && group.holders[at].server.Origin == agents.OriginAgent {
			chosen[held.agent.Agent] = i
		}
	}
	for _, i := range chosen {
		taken[i] = true
	}
	return taken
}

// foundReason is why the library cannot take a found item in, as a tag: a name it holds already,
// a full library, or, in its tooltip, any other code Core gives.
func (w *window) foundReason(reason string) {
	switch reason {
	case "agentLibrary.serverExists":
		w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.nameTaken"), tagFaint)
	case "agentLibrary.libraryFull":
		w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.found.libraryFull"), tagFaint)
	default:
		w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.found.notImportable"), w.failureText(reason), tagWarn)
	}
}

// tipTag is a tag whose tooltip says more.
func (w *window) tipTag(text, tip string, tone tagTone) {
	w.rowTag(text, tone).Hit(ui.ID(), tip).Tooltip(tip)
}

// foundServer is the row of one agent's copy of a server the library does not hold: which of the
// group's distinct copies it is, whether it differs from the library's server of its name, and,
// when importable, an import of this copy from its agent.
func (w *window) foundServer(held heldServer, importable bool) {
	l := &w.model.library
	agent, server := held.agent, held.server
	line := w.serverLine(server.Transport, server.Command, server.Args, server.URL)
	w.foundRow(serverIcon(server.Transport), server.Name, line, true, agent, func() {
		if held.group.Variants > 1 {
			w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.variant", map[string]string{"number": strconv.Itoa(held.copy.Variant + 1)}), tagFaint)
		}
		// The names of the variables and headers can be many and long: the tag counts them, and its
		// tooltip names them.
		environment, headers := server.VariableNames()
		if names := environment; len(names) > 0 {
			text := plural(len(names), i18n.Shared(w.lang, "desktop.aiWindow.library.servers.envCountOne"),
				i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.envCount", map[string]string{"count": strconv.Itoa(len(names))}))
			ui.Part("env")
			w.tipTag(text, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.env", map[string]string{"names": strings.Join(names, ", ")}), tagFaint)
		}
		if names := headers; len(names) > 0 {
			text := plural(len(names), i18n.Shared(w.lang, "desktop.aiWindow.library.servers.headersCountOne"),
				i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.headersCount", map[string]string{"count": strconv.Itoa(len(names))}))
			ui.Part("headers")
			w.tipTag(text, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.headers", map[string]string{"names": strings.Join(names, ", ")}), tagFaint)
		}
		if held.copy.DiffersFromLibrary {
			w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.differsFromLibrary"), tagWarn)
		}
		if importable {
			ui.Part("bring")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction,
				l.busy("server:"+server.Name) || l.busy(tabBusyKey(libraryServers))) {
				ui.After(func() { w.model.bringServer(agent.Agent, server.Name) })
			}
		}
		if server.Origin == agents.OriginAgent {
			w.origin(server.Provider)
			return
		}
		if agent.Editable && agent.Targets != nil && agent.Targets.MCPServers {
			name, key := server.Name, agent.Agent
			item := "agentServer:" + key + "\x00" + name
			shown := w.libraryName(agent)
			label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.removeFromAgent", map[string]string{"agent": shown})
			ui.Part("removeFrom")
			if w.textButton(label, gfx.Icon{}, buttonDanger, l.busy(item)) {
				ui.After(func() {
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

// foundSkills lists the skills agents have outside the library, one row for each name: their own,
// which can be brought in, links to elsewhere, and the skills their extensions provide, which only
// show.
func (w *window) foundSkills() {
	l := &w.model.library
	groups := l.foundSkillGroups()
	var unread []string
	for _, agent := range l.view.Agents {
		if agent.Skills != nil && agent.Skills.Error != "" {
			unread = append(unread, w.libraryName(agent))
		}
	}
	for _, name := range unread {
		w.aside(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.unreadable", map[string]string{"agent": name}))
	}
	if len(groups) == 0 {
		return
	}
	names := make([]string, len(groups))
	for i, group := range groups {
		names[i] = group.key
	}
	ui.Part("found")
	w.foundBanner(librarySkills, names, func() {
		for _, group := range groups {
			ui.Key(group.key)
			ui.Column().FillWidth().Children(func() {
				w.rule()
				w.foundSkillGroup(group)
			})
		}
	})
}

// foundSkillGroup is the row of a skill by name, and under it, when opened, each agent's copy.
func (w *window) foundSkillGroup(group foundGroup[heldSkill]) {
	l := &w.model.library
	first := group.holders[0].skill
	description := first.Description
	for _, held := range group.holders {
		if description == "" {
			description = held.skill.Description
		}
	}
	target, importable := l.skillImport(group)
	holders := heldAgents(group, func(held heldSkill) agents.LibraryAgent { return held.agent })
	tags := func() { w.copiesTag(len(group.holders)) }
	trailing := func() {
		switch {
		case importable:
			ui.Part("bring")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, l.busy("skill:"+group.key) || l.busy("skills")) {
				ui.After(func() { w.model.importSkill(target) })
			}
		default:
			w.foundSkillKind(first)
		}
	}
	w.foundGroupRow(librarySkills, group.key, icons.Sparkles, group.key, tags, description, false, holders, importable, trailing, func() {
		var keys rowkey.Keys
		for _, held := range group.holders {
			ui.Key(keys.Next(held.agent.Agent + "\x00" + held.skill.Kind))
			ui.Column().FillWidth().Children(func() {
				w.rule()
				skill, agent := held.skill, held.agent
				w.foundRow(icons.Sparkles, skill.Name, skill.Description, false, agent, func() {
					switch {
					case skill.Kind == "own" && !importable:
						w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.skills.nameTaken"), tagFaint)
					case skill.Kind == "own":
						key, name := agent.Agent, skill.Name
						ui.Part("bring")
						if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, l.busy("skill:"+name) || l.busy("skills")) {
							ui.After(func() { w.model.importSkill(agents.SkillImport{Agent: key, Name: name}) })
						}
					default:
						w.foundSkillKind(skill)
					}
				})
			})
		}
	})
}

// foundSkillKind is the tag of a skill that is not the agent's own to copy: a link to elsewhere, or
// one an extension provides.
func (w *window) foundSkillKind(skill agents.AgentSkill) {
	switch {
	case skill.Kind == "own":
		w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.skills.nameTaken"), tagFaint)
	case skill.Kind == "link":
		w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.skills.link"), tagFaint)
	default:
		w.origin(strings.TrimPrefix(skill.Kind, "provided:"))
	}
}

// foundHooks lists the hooks agents run that the library does not hold, one row for each hook with
// the agents that run it. Each can be brought into the library or, when the user added it, removed
// from the agent in the copies under the row.
func (w *window) foundHooks() {
	l := &w.model.library
	groups := l.foundHookGroups()
	if len(groups) == 0 {
		return
	}
	names := make([]string, len(groups))
	for i, group := range groups {
		names[i] = w.hookEventText(group.holders[0].group.Event)
	}
	ui.Part("found")
	w.foundBanner(libraryHooks, names, func() {
		for _, group := range groups {
			ui.Key(group.key)
			ui.Column().FillWidth().Children(func() {
				w.rule()
				w.foundHookGroup(group)
			})
		}
	})
}

// foundHookGroup is the row of a hook by what it runs, and under it, when opened, each agent's copy.
func (w *window) foundHookGroup(group foundGroup[heldHook]) {
	l := &w.model.library
	first := group.holders[0].group
	target, importable := l.hookImport(group)
	holders := heldAgents(group, func(held heldHook) agents.LibraryAgent { return held.agent })
	tags := func() {
		w.hookTags(first.Event, first.Matcher, first.TimeoutSeconds)
		w.copiesTag(len(group.holders))
	}
	trailing := func() {
		ui.Part("bring")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, !importable || l.busy(tabBusyKey(libraryHooks))) {
			ui.After(func() { w.model.bringHook(target) })
		}
	}
	w.foundGroupRow(libraryHooks, group.key, icons.Webhook, w.hookEventText(first.Event), tags, w.homeText(first.Command), true, holders, true, trailing, func() {
		for _, held := range group.holders {
			ui.Key(held.agent.Agent + "\x00" + strconv.Itoa(held.at))
			ui.Column().FillWidth().Children(func() {
				w.rule()
				w.foundHook(held.agent, held.hook)
			})
		}
	})
}

// foundHook is the row of a hook an agent runs that the library does not hold.
func (w *window) foundHook(agent agents.LibraryAgent, hook agents.AgentHook) {
	l := &w.model.library
	w.foundRow(icons.Webhook, hook.Event, w.homeText(hook.Command), true, agent, func() {
		w.hookTags(hook.Event, hook.Matcher, hook.TimeoutSeconds)
		ui.Part("bring")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, l.libraryFull(libraryHooks) || l.busy(tabBusyKey(libraryHooks))) {
			ui.After(func() { w.model.bringHook(hook) })
		}
		if hook.Origin == agents.OriginAgent {
			w.origin(hook.Provider)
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
		ui.Part("removeFrom")
		if w.textButton(label, gfx.Icon{}, buttonDanger, l.busy(item)) {
			ui.After(func() {
				w.model.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.confirmRemoveFromAgentTitle", map[string]string{"name": hook.Event, "agent": shown}),
					i18n.Shared(w.lang, "desktop.aiWindow.library.confirmRemoveFromAgentText"),
					i18n.Shared(w.lang, "desktop.aiWindow.library.remove"),
					func() { w.model.apply(key, item, agents.LibraryChange{Category: "hooks", Op: "remove", Hook: spec}) })
			})
		}
	})
}
