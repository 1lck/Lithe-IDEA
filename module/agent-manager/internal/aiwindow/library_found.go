package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// foundGroup is one item agents hold outside the library, once for all the agents that hold it:
// the key that names it, and each configuration that holds it in the agents' order. An agent can
// hold two of one name, one from its own file and one from a CLI plugin.
type foundGroup[T any] struct {
	key     string
	holders []T
}

// groupFound gathers rows that key names alike into one group each, in the order their first row
// comes.
func groupFound[T any](rows []T, key func(T) string) []foundGroup[T] {
	var groups []foundGroup[T]
	at := map[string]int{}
	for _, row := range rows {
		k := key(row)
		i, ok := at[k]
		if !ok {
			i = len(groups)
			at[k] = i
			groups = append(groups, foundGroup[T]{key: k})
		}
		groups[i].holders = append(groups[i].holders, row)
	}
	return groups
}

// heldServer is a server an agent's configuration holds that the library does not, with the copy
// Core lists it as and the found group Core put it in.
type heldServer struct {
	agent  agents.LibraryAgent
	server agents.AgentServer
	copy   agents.FoundServerCopy
	group  *agents.FoundServer
}

// heldHook is a hook an agent runs that the library does not hold; at is its place among the
// agent's hooks, and group the found group Core put it in.
type heldHook struct {
	agent agents.LibraryAgent
	hook  agents.AgentHook
	at    int
	group *agents.FoundHook
}

// heldSkill is a skill an agent has outside the library: its own, a link to elsewhere, or one its
// extensions provide (kind provided:<provider>).
type heldSkill struct {
	agent agents.LibraryAgent
	skill agents.AgentSkill
}

// foundServerGroups are the servers agents hold that the library does not, as Core groups them in
// found: one group for each name. A copy whose agent or place the read does not list is left out.
func (l *libraryModel) foundServerGroups() []foundGroup[heldServer] {
	var groups []foundGroup[heldServer]
	for i := range l.view.Found.MCPServers {
		found := &l.view.Found.MCPServers[i]
		group := foundGroup[heldServer]{key: found.Name}
		for _, copy := range found.Copies {
			agent, ok := l.libraryAgent(copy.Agent)
			if !ok || copy.Index < 0 || copy.Index >= len(agent.MCPServers) {
				continue
			}
			group.holders = append(group.holders, heldServer{agent, agent.MCPServers[copy.Index], copy, found})
		}
		if len(group.holders) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

// hookGroupKey names a found hook by what it runs, in the library's terms: Core groups the agents
// that run the same command on the same event as one hook.
func hookGroupKey(group agents.FoundHook) string {
	return strings.Join([]string{group.Event, group.Matcher, group.Command, strconv.FormatUint(uint64(group.TimeoutSeconds), 10)}, "\x00")
}

// foundHookGroups are the hooks agents run that the library does not hold, as Core groups them in
// found: one group for each event, matcher, command and timeout in the library's terms, so the same
// hook in two CLIs that name its event differently is one group. A copy whose agent or place the
// read does not list is left out.
func (l *libraryModel) foundHookGroups() []foundGroup[heldHook] {
	var groups []foundGroup[heldHook]
	for i := range l.view.Found.Hooks {
		found := &l.view.Found.Hooks[i]
		group := foundGroup[heldHook]{key: hookGroupKey(*found)}
		for _, copy := range found.Copies {
			agent, ok := l.libraryAgent(copy.Agent)
			if !ok || copy.Index < 0 || copy.Index >= len(agent.Hooks) {
				continue
			}
			group.holders = append(group.holders, heldHook{agent, agent.Hooks[copy.Index], copy.Index, found})
		}
		if len(group.holders) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

// foundSkillGroups are the skills agents have outside the library, one group for each name: their
// own, links to elsewhere, then the ones their extensions provide.
func (l *libraryModel) foundSkillGroups() []foundGroup[heldSkill] {
	var rows, provided []heldSkill
	for _, agent := range l.view.Agents {
		if agent.Skills != nil {
			for _, skill := range agent.Skills.Items {
				if skill.Kind != "library" {
					rows = append(rows, heldSkill{agent, skill})
				}
			}
		}
		for _, skill := range agent.ProvidedSkills {
			provided = append(provided, heldSkill{agent, agents.AgentSkill{Name: skill.Name, Description: skill.Description, Kind: "provided:" + skill.Provider}})
		}
	}
	return groupFound(append(rows, provided...), func(row heldSkill) string { return row.skill.Name })
}

// serverSource is a server an import takes into the library: the agent's server of name, which
// Core copies with the values of its variables.
type serverSource struct {
	agent, name string
}

// serverImport is where Core takes a found server into the library from, and whether it can: the
// agent Core names, whose copy it chose.
func (l *libraryModel) serverImport(group foundGroup[heldServer]) (serverSource, bool) {
	if len(group.holders) == 0 || !group.holders[0].group.Importable || group.holders[0].group.ImportFrom == "" {
		return serverSource{}, false
	}
	return serverSource{agent: group.holders[0].group.ImportFrom, name: group.key}, true
}

// hookImport is the hook a found group brings into the library, in the library's terms, and
// whether Core says the library can take it in.
func (l *libraryModel) hookImport(group foundGroup[heldHook]) (agents.AgentHook, bool) {
	if len(group.holders) == 0 || !group.holders[0].group.Importable {
		return agents.AgentHook{}, false
	}
	found := group.holders[0].group
	return agents.AgentHook{Event: found.Event, Matcher: found.Matcher, Command: found.Command, TimeoutSeconds: found.TimeoutSeconds}, true
}

// skillImport is the agent's own copy of a found skill that the library takes in: the first one
// that is the agent's own. A link to elsewhere and a skill an extension provides are not copied,
// and neither is a name the library holds.
func (l *libraryModel) skillImport(group foundGroup[heldSkill]) (agents.SkillImport, bool) {
	for _, skill := range l.view.Skills {
		if skill.Name == group.key {
			return agents.SkillImport{}, false
		}
	}
	for _, held := range group.holders {
		if held.skill.Kind == "own" {
			return agents.SkillImport{Agent: held.agent.Agent, Name: held.skill.Name}, true
		}
	}
	return agents.SkillImport{}, false
}

// importableKeys are the keys of the groups of found items of the tab the library can take in.
func (l *libraryModel) importableKeys(tab libraryTab) []string {
	var keys []string
	switch tab {
	case libraryServers:
		for _, group := range l.foundServerGroups() {
			if _, ok := l.serverImport(group); ok {
				keys = append(keys, group.key)
			}
		}
	case libraryHooks:
		for _, group := range l.foundHookGroups() {
			if _, ok := l.hookImport(group); ok {
				keys = append(keys, group.key)
			}
		}
	case librarySkills:
		for _, group := range l.foundSkillGroups() {
			if _, ok := l.skillImport(group); ok {
				keys = append(keys, group.key)
			}
		}
	case libraryEnvironment:
		for _, group := range l.foundVariableGroups() {
			if _, ok := variableImport(group); ok {
				keys = append(keys, group.key)
			}
		}
	default:
		if documents, ok := tabDocuments(tab); ok {
			for _, group := range l.foundDocumentGroups(documents) {
				if _, ok := documentImport(group); ok {
					keys = append(keys, group.key)
				}
			}
		}
	}
	return keys
}

// libraryFull says the library holds as many items of the tab as it can.
func (l *libraryModel) libraryFull(tab libraryTab) bool {
	switch tab {
	case libraryServers:
		return len(l.view.Library.MCPServers) >= maxLibraryItems
	case libraryHooks:
		return len(l.view.Library.Hooks) >= maxLibraryItems
	case libraryEnvironment:
		return len(l.view.Library.Environment) >= maxLibraryItems
	}
	if documents, ok := tabDocuments(tab); ok {
		return len(l.view.Library.Documents(documents)) >= maxLibraryItems
	}
	return false
}

// importFound copies the groups of found items of the tab that keys name into the library, in one
// change; nil keys name every group the library can take in. The selection goes with them.
func (m *Model) importFound(tab libraryTab, keys []string) {
	l := &m.library
	var want map[string]bool
	if keys != nil {
		want = make(map[string]bool, len(keys))
		for _, key := range keys {
			want[key] = true
		}
	}
	const action = "aiWindow.library.batch.bringIn"
	switch tab {
	case libraryServers:
		var servers []serverSource
		for _, group := range l.foundServerGroups() {
			if server, ok := l.serverImport(group); ok && (want == nil || want[group.key]) {
				servers = append(servers, server)
			}
		}
		m.bringServers(servers, action)
	case libraryHooks:
		var hooks []agents.AgentHook
		for _, group := range l.foundHookGroups() {
			if hook, ok := l.hookImport(group); ok && (want == nil || want[group.key]) {
				hooks = append(hooks, hook)
			}
		}
		m.bringHooks(hooks, action)
	case librarySkills:
		var skills []agents.SkillImport
		for _, group := range l.foundSkillGroups() {
			if skill, ok := l.skillImport(group); ok && (want == nil || want[group.key]) {
				skills = append(skills, skill)
			}
		}
		if len(skills) > 0 {
			m.importSkills(skills, action)
		}
	case libraryEnvironment:
		var variables []variableSource
		for _, group := range l.foundVariableGroups() {
			if variable, ok := variableImport(group); ok && (want == nil || want[group.key]) {
				variables = append(variables, variable)
			}
		}
		m.bringVariables(variables, action)
	default:
		if category, ok := tabDocuments(tab); ok {
			var documents []documentSource
			for _, group := range l.foundDocumentGroups(category) {
				if document, ok := documentImport(group); ok && (want == nil || want[group.key]) {
					documents = append(documents, document)
				}
			}
			m.bringDocuments(category, documents, action)
		}
	}
	l.pick.found[tab] = nil
}

// heldAgents are the agents that hold the copies of a group, each once, in the order their first
// copy comes.
func heldAgents[T any](group foundGroup[T], agent func(T) agents.LibraryAgent) []agents.LibraryAgent {
	var out []agents.LibraryAgent
	seen := map[string]bool{}
	for _, holder := range group.holders {
		held := agent(holder)
		if !seen[held.Agent] {
			seen[held.Agent] = true
			out = append(out, held)
		}
	}
	return out
}

// giveTargets are the keys of the agents the add-server dialog's ticks name that can take the
// server of name now: the page may change their files, they were read, and they hold no server of
// the name that a put would replace.
func (l *libraryModel) giveTargets(name string) []string {
	var keys []string
	for _, agent := range l.view.Agents {
		if l.server.give[agent.Agent] && canGive(agent, name) {
			keys = append(keys, agent.Agent)
		}
	}
	return keys
}

// canGive says a new server of name can be put in the agent: the agent takes servers and its files
// were read and may be written, and it holds no server of the name, whose settings a put would
// replace.
func canGive(agent agents.LibraryAgent, name string) bool {
	return allUsable(categoryServers, agent, agents.ItemOff) && !holdsServer(agent, name)
}

// holdsServer says the agent's configuration holds a server of name.
func holdsServer(agent agents.LibraryAgent, name string) bool {
	for _, server := range agent.MCPServers {
		if server.Name == name {
			return true
		}
	}
	return false
}
