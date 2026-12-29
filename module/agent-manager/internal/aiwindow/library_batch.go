package aiwindow

import (
	"cmp"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// libraryPick is what the user selected on the item tabs for the batch buttons: the rows of the
// library, and the groups of items agents hold outside it. Each tab keeps its own selection, and
// the two kinds never hold anything together, so a batch button always means one thing.
type libraryPick struct {
	rows, found [libraryTabCount]map[string]bool
	// scope is the key of the agent the turn on and turn off buttons change; "" is every agent.
	scope string
}

// tabCategory is the category of the items a tab keeps.
func tabCategory(tab libraryTab) itemCategory {
	switch tab {
	case librarySkills:
		return categorySkills
	case libraryHooks:
		return categoryHooks
	case librarySubagents:
		return categorySubagents
	case libraryCommands:
		return categoryCommands
	case libraryRules:
		return categoryRules
	case libraryEnvironment:
		return categoryEnvironment
	}
	return categoryServers
}

// itemKey is the name a change of the item of tab named key marks busy.
func itemKey(tab libraryTab, key string) string {
	if documents, ok := tabDocuments(tab); ok {
		return documentItem(documents, key)
	}
	switch tab {
	case librarySkills:
		return "skill:" + key
	case libraryHooks:
		return "hook:" + key
	case libraryEnvironment:
		return variableItem(key)
	}
	return "server:" + key
}

// tabBusyKey is the name a change that touches several items of the tab at once marks busy, which
// the buttons that import found items wait for.
func tabBusyKey(tab libraryTab) string {
	if documents, ok := tabDocuments(tab); ok {
		return documents
	}
	switch tab {
	case librarySkills:
		return "skills"
	case libraryHooks:
		return "hooks"
	case libraryEnvironment:
		return "environment"
	}
	return "servers"
}

// shownServers are the library's servers the page shows: Core's matches of the filter, else all.
func (l *libraryModel) shownServers() []agents.LibraryServer {
	var keys []string
	if l.filtered() {
		keys = l.view.Matches.MCPServers
	}
	return matched(l.view.Library.MCPServers, func(server agents.LibraryServer) string { return server.Name }, keys, l.filtered())
}

// shownSkills are the library's skills the page shows.
func (l *libraryModel) shownSkills() []agents.LibrarySkill {
	var keys []string
	if l.filtered() {
		keys = l.view.Matches.Skills
	}
	return matched(l.view.Skills, func(skill agents.LibrarySkill) string { return skill.Name }, keys, l.filtered())
}

// hookLife are the portable events in the order a session meets them.
var hookLife = []string{"session-start", "prompt-submit", "before-tool", "after-tool", "turn-end"}

// hookRank is where the hooks of event stand on the page: the portable events as a session meets
// them, then the events only one CLI has.
func hookRank(event string) int {
	if i := slices.Index(hookLife, event); i >= 0 {
		return i
	}
	return len(hookLife)
}

// shownHooks are the library's hooks the page shows, those of one event together. Hooks of one event
// keep the order Core gave them, which is the one the page sorts by.
func (l *libraryModel) shownHooks() []agents.LibraryHook {
	var keys []string
	if l.filtered() {
		keys = l.view.Matches.Hooks
	}
	hooks := slices.Clone(matched(l.view.Library.Hooks, func(hook agents.LibraryHook) string { return hook.ID }, keys, l.filtered()))
	slices.SortStableFunc(hooks, func(a, b agents.LibraryHook) int {
		return cmp.Or(cmp.Compare(hookRank(a.Event), hookRank(b.Event)), strings.Compare(a.Event, b.Event))
	})
	return hooks
}

// hookGroup is the hooks of one event.
type hookGroup struct {
	event string
	hooks []agents.LibraryHook
}

// hookGroups are hooks by event, in the order shownHooks gives them.
func hookGroups(hooks []agents.LibraryHook) []hookGroup {
	var groups []hookGroup
	for _, hook := range hooks {
		if n := len(groups); n > 0 && groups[n-1].event == hook.Event {
			groups[n-1].hooks = append(groups[n-1].hooks, hook)
			continue
		}
		groups = append(groups, hookGroup{event: hook.Event, hooks: []agents.LibraryHook{hook}})
	}
	return groups
}

// shownKeys are the names (a hook's ID) of the items the tab shows, in the order it shows them.
func (l *libraryModel) shownKeys(tab libraryTab) []string {
	var keys []string
	switch tab {
	case libraryServers:
		for _, server := range l.shownServers() {
			keys = append(keys, server.Name)
		}
	case librarySkills:
		for _, skill := range l.shownSkills() {
			keys = append(keys, skill.Name)
		}
	case libraryHooks:
		for _, hook := range l.shownHooks() {
			keys = append(keys, hook.ID)
		}
	case libraryEnvironment:
		for _, variable := range l.shownVariables() {
			keys = append(keys, variable.Name)
		}
	default:
		if documents, ok := tabDocuments(tab); ok {
			for _, document := range l.shownDocuments(documents) {
				keys = append(keys, document.Name)
			}
		}
	}
	return keys
}

// itemStates are the states by agent of the item of tab named key.
func (l *libraryModel) itemStates(tab libraryTab, key string) map[string]string {
	if documents, ok := tabDocuments(tab); ok {
		return l.view.States.Documents(documents)[key]
	}
	switch tab {
	case librarySkills:
		for _, skill := range l.view.Skills {
			if skill.Name == key {
				return skill.Agents
			}
		}
		return nil
	case libraryHooks:
		return l.view.States.Hooks[key]
	case libraryEnvironment:
		return l.view.States.Environment[key]
	}
	return l.view.States.MCPServers[key]
}

// picked says the row of the item of tab named key is selected.
func (l *libraryModel) picked(tab libraryTab, key string) bool { return l.pick.rows[tab][key] }

// foundPicked says the group of found items of tab named key is selected.
func (l *libraryModel) foundPicked(tab libraryTab, key string) bool { return l.pick.found[tab][key] }

// pickCount is how many rows or groups of the tab are selected.
func (l *libraryModel) pickCount(tab libraryTab) int {
	return len(l.pick.rows[tab]) + len(l.pick.found[tab])
}

// setPicked selects or clears the row of the item of tab named key; selecting drops the selection
// of found items.
func (l *libraryModel) setPicked(tab libraryTab, key string, on bool) {
	if on {
		l.pick.found[tab] = nil
		if l.pick.rows[tab] == nil {
			l.pick.rows[tab] = map[string]bool{}
		}
		l.pick.rows[tab][key] = true
		return
	}
	delete(l.pick.rows[tab], key)
}

// setFoundPicked selects or clears the group of found items of tab named key; selecting drops the
// selection of rows.
func (l *libraryModel) setFoundPicked(tab libraryTab, key string, on bool) {
	if on {
		l.pick.rows[tab] = nil
		if l.pick.found[tab] == nil {
			l.pick.found[tab] = map[string]bool{}
		}
		l.pick.found[tab][key] = true
		return
	}
	delete(l.pick.found[tab], key)
}

// pickAll selects every item the tab shows, or clears the selection.
func (l *libraryModel) pickAll(tab libraryTab, on bool) {
	l.pick.rows[tab], l.pick.found[tab] = nil, nil
	if !on {
		return
	}
	for _, key := range l.shownKeys(tab) {
		l.setPicked(tab, key, true)
	}
}

// pickFoundAll selects every group of found items the tab can import, or clears the selection.
func (l *libraryModel) pickFoundAll(tab libraryTab, on bool) {
	l.pick.rows[tab], l.pick.found[tab] = nil, nil
	if !on {
		return
	}
	for _, key := range l.importableKeys(tab) {
		l.setFoundPicked(tab, key, true)
	}
}

// pickedKeys are the selected rows of the tab, in the order it shows them. A row the filter hides
// is not selected: prunePick drops it when the library is read again.
func (l *libraryModel) pickedKeys(tab libraryTab) []string {
	var keys []string
	for _, key := range l.shownKeys(tab) {
		if l.pick.rows[tab][key] {
			keys = append(keys, key)
		}
	}
	return keys
}

// prunePick drops what the library as last read no longer shows: an item that was removed or that
// the filter now hides, a group of found items that was imported, and an agent that is gone.
func (l *libraryModel) prunePick() {
	for tab := libraryServers; tab < libraryTabCount; tab++ {
		if len(l.pick.rows[tab]) > 0 {
			shown := map[string]bool{}
			for _, key := range l.shownKeys(tab) {
				shown[key] = true
			}
			for key := range l.pick.rows[tab] {
				if !shown[key] {
					delete(l.pick.rows[tab], key)
				}
			}
		}
		if len(l.pick.found[tab]) > 0 {
			importable := map[string]bool{}
			for _, key := range l.importableKeys(tab) {
				importable[key] = true
			}
			for key := range l.pick.found[tab] {
				if !importable[key] {
					delete(l.pick.found[tab], key)
				}
			}
		}
	}
	if l.pick.scope != "" {
		if _, ok := l.libraryAgent(l.pick.scope); !ok {
			l.pick.scope = ""
		}
	}
}

// batchChanges are the changes that turn the selected items of the tab on (put) or off, with the
// items they mark busy: for every agent of the scope that can take the item and does not have it
// as asked. An item an agent holds a different one of, one the agent cannot take and an agent
// whose files could not be read are left alone, as the row's All button leaves them.
func (m *Model) batchChanges(tab libraryTab, keys []string, put bool) (items []string, changes []agentChange) {
	l := &m.library
	category := tabCategory(tab)
	for _, key := range keys {
		change, ok := l.itemChange(category, key, put)
		if !ok {
			continue
		}
		states := l.itemStates(tab, key)
		used := false
		for _, agent := range l.view.Agents {
			if l.pick.scope != "" && agent.Agent != l.pick.scope {
				continue
			}
			state := states[agent.Agent]
			if !allUsable(category, agent, state) || (state == agents.ItemOn) == put {
				continue
			}
			changes = append(changes, agentChange{agent: agent.Agent, change: change})
			used = true
		}
		if used {
			items = append(items, itemKey(tab, key))
		}
	}
	return items, changes
}

// batchApply turns the selected items of the tab on or off for the agents of the scope.
func (m *Model) batchApply(tab libraryTab, put bool) {
	items, changes := m.batchChanges(tab, m.library.pickedKeys(tab), put)
	m.applyMany(items, changes, "aiWindow.library.batch.apply")
}

// batchBusy says a change of one of the selected items is still running.
func (m *Model) batchBusy(tab libraryTab) bool {
	for _, key := range m.library.pickedKeys(tab) {
		if m.library.busy(itemKey(tab, key)) {
			return true
		}
	}
	return false
}

// batchRemove removes the selected items of the tab from the library and from the agents that have
// them, which the confirmation asked for. The selection goes with them.
func (m *Model) batchRemove(tab libraryTab, keys []string) {
	const action = "aiWindow.library.batch.remove"
	documents, isDocuments := tabDocuments(tab)
	switch {
	case isDocuments:
		m.removeDocuments(documents, keys, action)
	case tab == librarySkills:
		m.removeSkills(keys, action)
	case tab == libraryHooks:
		m.removeHooks(keys, action)
	case tab == libraryEnvironment:
		m.removeVariables(keys, action)
	default:
		m.removeServers(keys, action)
	}
	m.library.pickAll(tab, false)
}

// batchRemoveAsk asks before the selected items of the tab are removed, saying how many go and
// which agents lose them.
func (w *window) batchRemoveAsk(tab libraryTab, keys []string) {
	l := &w.model.library
	on := map[string]bool{}
	for _, key := range keys {
		for agent, state := range l.itemStates(tab, key) {
			if state == agents.ItemOn {
				on[agent] = true
			}
		}
	}
	var holders []string
	for _, agent := range l.view.Agents {
		if on[agent.Agent] {
			holders = append(holders, agent.Agent)
		}
	}
	names := w.agentLabels(holders)
	var title, text string
	many := count(uint64(len(keys)))
	switch tab {
	case librarySkills:
		title = plural(len(keys), i18n.Shared(w.lang, "desktop.aiWindow.library.skills.confirmRemoveOneTitle"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.confirmRemoveManyTitle", map[string]string{"count": many}))
		text = i18n.Shared(w.lang, "desktop.aiWindow.library.skills.confirmRemoveManyTextNone")
		if names != "" {
			text = i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.confirmRemoveManyText", map[string]string{"agents": names})
		}
	case libraryHooks:
		title = plural(len(keys), i18n.Shared(w.lang, "desktop.aiWindow.library.hooks.confirmRemoveOneTitle"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.hooks.confirmRemoveManyTitle", map[string]string{"count": many}))
		text = w.removeManyText(names)
	case librarySubagents:
		title = plural(len(keys), i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.confirmRemoveOneTitle"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.subagents.confirmRemoveManyTitle", map[string]string{"count": many}))
		text = w.removeManyText(names)
	case libraryCommands:
		title = plural(len(keys), i18n.Shared(w.lang, "desktop.aiWindow.library.commands.confirmRemoveOneTitle"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.commands.confirmRemoveManyTitle", map[string]string{"count": many}))
		text = w.removeManyText(names)
	case libraryRules:
		title = plural(len(keys), i18n.Shared(w.lang, "desktop.aiWindow.library.rules.confirmRemoveOneTitle"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.rules.confirmRemoveManyTitle", map[string]string{"count": many}))
		text = w.removeManyText(names)
	case libraryEnvironment:
		title = plural(len(keys), i18n.Shared(w.lang, "desktop.aiWindow.library.environment.confirmRemoveOneTitle"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.environment.confirmRemoveManyTitle", map[string]string{"count": many}))
		text = w.removeManyText(names)
	default:
		title = plural(len(keys), i18n.Shared(w.lang, "desktop.aiWindow.library.servers.confirmRemoveOneTitle"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.confirmRemoveManyTitle", map[string]string{"count": many}))
		text = w.removeManyText(names)
	}
	w.model.ask(title, text, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), func() { w.model.batchRemove(tab, keys) })
}

// removeManyText says what removing several library servers or hooks takes out of agents.
func (w *window) removeManyText(agentNames string) string {
	if agentNames == "" {
		return i18n.Shared(w.lang, "desktop.aiWindow.library.confirmRemoveManyTextNone")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.confirmRemoveManyText", map[string]string{"agents": agentNames})
}

// unsaved says the instructions hold changes not written to the library yet, or are being written.
func (l *libraryModel) unsaved() bool { return l.dirty() || l.saving }

// closeAsked runs when the user asks to close the window. It allows the close at once, unless the
// instructions hold changes not saved: then it shows them with the question whether to drop them,
// and allows the close only if the user says so.
func (m *Model) closeAsked(allow func()) {
	if !m.library.unsaved() {
		allow()
		return
	}
	m.library.tab = libraryInstructions
	m.show(PageLibrary)
	m.ask(i18n.Shared(m.lang(), "desktop.aiWindow.library.instructions.leaveTitle"),
		i18n.Shared(m.lang(), "desktop.aiWindow.library.instructions.leaveText"),
		i18n.Shared(m.lang(), "desktop.aiWindow.library.instructions.leaveAction"), allow)
	if m.wake != nil {
		m.wake()
	}
}

// askDiscard asks before the instructions' unsaved changes are dropped.
func (m *Model) askDiscard() {
	m.ask(i18n.Shared(m.lang(), "desktop.aiWindow.library.instructions.discardTitle"),
		i18n.Shared(m.lang(), "desktop.aiWindow.library.instructions.discardText"),
		i18n.Shared(m.lang(), "desktop.aiWindow.library.instructions.bar.discard"), m.discardInstructions)
}

// reveal shows the file or directory at path in the system's file manager. The call can wait for
// the file manager, so it runs away from the window thread; a failure goes to the host's log by its
// code and shows over the page.
func (m *Model) reveal(path string) {
	reveal := m.opts.Reveal
	if reveal == nil {
		return
	}
	m.spawn(func() {
		if err := reveal(path); err != nil {
			m.post(func() {
				m.failed("aiWindow.reveal", err)
				m.library.notice = errorCode(err)
			})
		}
	})
}
