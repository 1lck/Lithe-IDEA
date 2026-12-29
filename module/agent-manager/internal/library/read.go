package library

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const maxQuery = 256

// view is an agent as one read sees it.
type view struct {
	entry agents.LibraryAgent
	// snapshot is nil when the plugin could not read the files, skills when the directory could not be.
	snapshot    *snapshot
	skills      []agents.AgentSkill
	support     agents.ServerSupport
	hooks       *agents.HookSupport
	directories map[string]*directory
	records     map[string]documentRecord
}

func checkQuery(asked agents.LibraryQuery) error {
	message := ""
	switch {
	case !fits(asked.Query, maxQuery):
		message = "The query is at most 256 characters."
	case (asked.Agent == "") != (asked.Presence == ""):
		message = "An agent filter names both the agent and the presence."
	case asked.Presence != "" && asked.Presence != agents.PresencePresent && asked.Presence != agents.PresenceMissing:
		message = "The presence is present or missing."
	case asked.Sort != "" && asked.Sort != agents.SortByName && asked.Sort != agents.SortByAgents:
		message = "The sort is name or agentCount."
	default:
		return nil
	}
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidFilter", message)
}

func (l *Library) read(at *place, asked agents.LibraryQuery) (answer agents.LibraryView, err error) {
	if err := checkQuery(asked); err != nil {
		return answer, err
	}
	if asked.Agent != "" {
		if _, err := l.agent(asked.Agent); err != nil {
			return answer, err
		}
	}
	library, revision, err := at.load()
	if err != nil {
		return answer, err
	}
	views := l.views(at, library)
	answer = agents.LibraryView{
		Directory: at.directory, Revision: revision, Library: hidden(library), PortableHookEvents: adapter.PortableEvents,
		Skills: at.skills(), Found: found(library, views), Agents: []agents.LibraryAgent{},
	}
	for _, seen := range views {
		answer.Agents = append(answer.Agents, seen.entry)
	}
	sources := at.loadSources()
	for i := range answer.Skills {
		skill := &answer.Skills[i]
		skill.Agents = map[string]string{}
		if source, ok := sources[skill.Name]; ok {
			skill.Source = &agents.SkillSource{Path: source.Path, InstalledAtMs: source.InstalledAtMs}
		}
		for _, seen := range views {
			if seen.skills != nil {
				skill.Agents[seen.entry.Agent] = skillState(skill.Name, seen.skills)
			}
		}
	}

	states, details := &answer.States, &answer.StateDetails
	states.MCPServers, details.MCPServers = statesOf(views, library.MCPServers, func(server *agents.LibraryServer) string { return server.Name }, serverState)
	states.Hooks, details.Hooks = statesOf(views, library.Hooks, func(hook *agents.LibraryHook) string { return hook.ID }, hookState)
	states.Environment, details.Environment = statesOf(views, library.Environment, func(variable *agents.LibraryVariable) string { return variable.Name }, variableState)
	documents := func(category string) (map[string]map[string]string, map[string]map[string]agents.ItemDetail) {
		return statesOf(views, library.Documents(category), func(document *agents.LibraryDocument) string { return document.Name },
			func(document *agents.LibraryDocument, seen *view) (string, agents.ItemDetail) {
				return documentState(document, category, seen)
			})
	}
	states.Subagents, details.Subagents = documents(agents.CategorySubagents)
	states.Commands, details.Commands = documents(agents.CategoryCommands)
	states.Rules, details.Rules = documents(agents.CategoryRules)
	if asked.Filtered() {
		answer.Matches = matches(asked, library, &answer)
	}
	return answer, nil
}

// views looks at every agent at once, as each waits for its plugin.
func (l *Library) views(at *place, library *agents.Library) []*view {
	configurable, held := l.configurable(), at.loadState()
	views := make([]*view, len(configurable))
	var looking sync.WaitGroup
	for i, agent := range configurable {
		looking.Go(func() { views[i] = l.view(at.target(agent), library, held) })
	}
	looking.Wait()
	return views
}

func (l *Library) view(to *target, library *agents.Library, held *state) *view {
	agent, declared := to.agent, to.configuration
	seen := &view{
		entry: agents.LibraryAgent{
			Agent: agent.Key, PluginID: agent.PluginID, AgentID: agent.AgentID, DisplayName: agent.DisplayName,
			MayConfigure: agent.MayConfigure, Editable: declared.Edit != "",
		},
		support: serverSupport(declared), hooks: declared.Hooks, records: held.Documents[agent.Key],
	}
	if !agent.MayConfigure {
		return seen
	}
	entry := &seen.entry
	entry.HookSupport, entry.Backup = declared.Hooks, to.backup()
	if to.instructions != "" {
		entry.Instructions = instructionsFile(to.instructions, block(library, agent.Key), held.Instructions[agent.Key])
	}
	if to.skills != "" {
		found, err := to.agentSkills()
		if entry.Skills = (&agents.AgentSkills{Path: to.skills, Items: found}); err != nil {
			entry.Skills.Error = reasonUnreadable
		} else {
			seen.skills = orEmpty(found)
		}
	}
	seen.directories = to.directories()
	if declared.Read != "" {
		entry.ServerSupport = &seen.support
		var listed []documentFile
		for _, category := range agents.DocumentCategories {
			if in := seen.directories[category]; in != nil {
				listed = append(listed, in.files()...)
			}
		}
		read, err := l.readAgent(to, to.files, listed, false)
		if err != nil {
			entry.ReadError = refusalCode(err)
		} else {
			seen.snapshot = read
			seen.show(library)
		}
	}
	for category, in := range seen.directories {
		documents := seen.showDocuments(in, library.Documents(category))
		switch category {
		case agents.CategorySubagents:
			entry.Subagents = documents
		case agents.CategoryCommands:
			entry.Commands = documents
		case agents.CategoryRules:
			entry.Rules = documents
		}
	}
	return seen
}

// show puts what the plugin read into the entry.
func (v *view) show(library *agents.Library) {
	entry, read := &v.entry, v.snapshot
	for i := range read.MCPServers {
		copy := &read.MCPServers[i]
		entry.MCPServers = append(entry.MCPServers, copy.answer(serverInLibrary(copy, library.MCPServers, &v.support)))
	}
	for _, hook := range read.Hooks {
		hook.InLibrary, hook.Portable = hookInLibrary(&hook, library.Hooks, v.hooks), portableHook(&hook, v.hooks)
		entry.Hooks = append(entry.Hooks, hook)
	}
	for i := range read.Environment {
		copy := &read.Environment[i]
		entry.Environment = append(entry.Environment, copy.answer(copy.inLibrary(library.Environment)))
	}
	entry.HookEvents, entry.ProvidedSkills = read.HookEvents, read.Skills
	entry.Targets = &agents.AgentConfigurationFiles{
		MCPServers: read.Targets.MCPServers != "", Hooks: read.Targets.Hooks != "", Environment: read.Targets.Environment != "",
	}
}

func (v *view) showDocuments(in *directory, documents []agents.LibraryDocument) *agents.AgentDocuments {
	shown := &agents.AgentDocuments{Path: in.path, Fields: in.declared.Fields}
	if in.digests == nil {
		shown.Error = reasonUnreadable
		return shown
	}
	if v.snapshot == nil {
		return shown
	}
	copies := v.snapshot.documents(in.category)
	for i := range copies {
		copy := &copies[i]
		shown.Items = append(shown.Items, agents.AgentDocument{
			Name: copy.Name, Origin: copy.Origin, File: copy.File, Description: copy.Description, Provider: copy.Provider,
			InLibrary: v.documentInLibrary(copy, documents, in),
		})
	}
	return shown
}

// refusalCode is the stable name of a refusal.
func refusalCode(err error) string {
	var refused *coreapi.Error
	if errors.As(err, &refused) && refused.Details != "" {
		return refused.Details
	}
	return "agentLibrary.writeFailed"
}

// statesOf are the states of items in the agents that could be read, by the item's key and the
// agent's, and the details of those that have some. A state of "" is not known.
func statesOf[T any](views []*view, items []T, key func(*T) string, state func(*T, *view) (string, agents.ItemDetail)) (map[string]map[string]string, map[string]map[string]agents.ItemDetail) {
	states, details := map[string]map[string]string{}, map[string]map[string]agents.ItemDetail{}
	for i := range items {
		item, name := &items[i], key(&items[i])
		states[name] = map[string]string{}
		for _, seen := range views {
			if seen.snapshot == nil {
				continue
			}
			is, detail := state(item, seen)
			if is == "" {
				continue
			}
			states[name][seen.entry.Agent] = is
			if detail.Reason != "" || len(detail.UnsupportedFields) > 0 {
				if details[name] == nil {
					details[name] = map[string]agents.ItemDetail{}
				}
				details[name][seen.entry.Agent] = detail
			}
		}
	}
	return states, details
}

// candidate is an item a filtered read may keep.
type candidate struct {
	key, name string
	texts     []string
	states    map[string]string
}

func matches(asked agents.LibraryQuery, library *agents.Library, answer *agents.LibraryView) *agents.LibraryMatches {
	var servers, hooks, skills, variables []candidate
	for _, server := range library.MCPServers {
		servers = append(servers, candidate{server.Name, server.Name, []string{server.Name, server.Note}, answer.States.MCPServers[server.Name]})
	}
	for _, hook := range library.Hooks {
		hooks = append(hooks, candidate{hook.ID, cmp.Or(hook.Name, hook.ID),
			[]string{hook.ID, hook.Event, hook.Command, hook.Matcher, hook.Name, hook.Description}, answer.States.Hooks[hook.ID]})
	}
	for _, skill := range answer.Skills {
		skills = append(skills, candidate{skill.Name, skill.Name, []string{skill.Name, skill.Description}, skill.Agents})
	}
	for _, variable := range library.Environment {
		variables = append(variables, candidate{variable.Name, variable.Name, []string{variable.Name, variable.Note}, answer.States.Environment[variable.Name]})
	}
	documents := func(category string) []string {
		var documents []candidate
		for _, document := range library.Documents(category) {
			documents = append(documents, candidate{document.Name, document.Name, []string{document.Name, document.Description},
				answer.States.Documents(category)[document.Name]})
		}
		return matching(asked, documents)
	}
	return &agents.LibraryMatches{
		MCPServers: matching(asked, servers), Hooks: matching(asked, hooks), Skills: matching(asked, skills),
		Subagents: documents(agents.CategorySubagents), Commands: documents(agents.CategoryCommands), Rules: documents(agents.CategoryRules),
		Environment: matching(asked, variables),
	}
}

// matching are the keys of the candidates the query keeps, in its order.
func matching(asked agents.LibraryQuery, candidates []candidate) []string {
	kept := slices.DeleteFunc(candidates, func(item candidate) bool {
		if !slices.ContainsFunc(item.texts, func(text string) bool { return containsFold(text, asked.Query) }) {
			return true
		}
		state, known := item.states[asked.Agent]
		return asked.Agent != "" && (!known || (state == agents.ItemOn) != (asked.Presence == agents.PresencePresent))
	})
	on := func(item candidate) (count int) {
		for _, state := range item.states {
			if state == agents.ItemOn {
				count++
			}
		}
		return count
	}
	if asked.Sort != "" {
		slices.SortFunc(kept, func(a, b candidate) int {
			more := 0
			if asked.Sort == agents.SortByAgents {
				more = on(b) - on(a)
			}
			return cmp.Or(more, strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), strings.Compare(a.name, b.name), strings.Compare(a.key, b.key))
		})
	}
	keys := []string{}
	for _, item := range kept {
		keys = append(keys, item.key)
	}
	return keys
}
