package library

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	categoryServers      = "mcpServers"
	categoryHooks        = "hooks"
	categorySkills       = "skills"
	categoryInstructions = "instructions"

	opPut    = "put"
	opRemove = "remove"
	opImport = "import"
	opLink   = "link"
	opUnlink = "unlink"
	opWrite  = "write"
)

type applyRequest struct {
	Agent  string               `json:"agent"`
	Change agents.LibraryChange `json:"change"`
}

// apply makes one change to the files of one agent, or takes one item of it into the library.
func (l *Library) apply(at *place, asked applyRequest) (changed, error) {
	agent, err := l.agent(asked.Agent)
	if err != nil {
		return changed{}, err
	}
	to, change := at.target(agent), &asked.Change
	if change.Op == opImport && change.Revision == "" {
		return changed{}, invalidChange("An import names the revision of the library.")
	}
	putOrRemove := change.Op == opPut || change.Op == opRemove
	only := func(done bool, err error) (changed, error) { return changed{Changed: done}, err }
	switch category := change.Category; {
	case slices.Contains(agents.DocumentCategories[:], category) && (putOrRemove || change.Op == opImport):
		return l.changeDocument(to, change)
	case putOrRemove && (category == categoryServers || category == categoryHooks || category == agents.CategoryEnvironment):
		return only(l.changeFile(to, change))
	case category == categoryServers && change.Op == opImport:
		return l.importServer(to, change)
	case category == agents.CategoryEnvironment && change.Op == opImport:
		return l.importVariable(to, change)
	case category == categorySkills && change.Op == opLink:
		return only(l.linkSkill(to, change.Name))
	case category == categorySkills && change.Op == opUnlink:
		return only(l.unlinkSkill(to, change.Name))
	case category == categoryInstructions && change.Op == opWrite:
		return only(l.writeInstructions(to, change.Replace))
	case category == categoryInstructions && change.Op == opImport:
		return l.importInstructions(to, change)
	}
	return changed{}, invalidChange("The category does not take this change.")
}

// planned is a change as the plugin is told it, and whether what it reads afterwards shows it.
type planned struct {
	// target is the ID of the file to change.
	target string
	change map[string]any
	shows  func(*snapshot) bool
}

// changeFile puts a server, a hook or a variable of the library into the file the agent has for them, or
// takes one of the user's out of it.
func (l *Library) changeFile(to *target, change *agents.LibraryChange) (bool, error) {
	if to.configuration.Edit == "" {
		return false, notEditable()
	}
	now, err := l.readAgent(to, to.files, nil, false)
	if err != nil {
		return false, err
	}
	library, _, err := to.at.load()
	if err != nil {
		return false, err
	}
	plan := planVariable
	switch change.Category {
	case categoryServers:
		plan = planServer
	case categoryHooks:
		plan = planHook
	}
	does, err := plan(to, library, now, change)
	if err != nil {
		return false, err
	}
	done, err := l.editFile(to, does)
	return done != nil, err
}

func (l *Library) editFile(to *target, does planned) (*edited, error) {
	at := slices.IndexFunc(to.files, func(file file) bool { return file.ID == does.target })
	if at < 0 {
		return nil, noTarget()
	}
	return l.edit(&edit{
		at: to.at, owner: to.agent.Key, id: to.backupID(to.files[at].Path, does.target), path: to.files[at].Path,
		change: func(staging string, exists bool) (bool, error) {
			return l.callEdit(to, map[string]any{
				"agentID": to.agent.AgentID, "change": does.change,
				"file": map[string]any{"id": does.target, "staging": staging, "exists": exists},
			})
		},
		shows: func(staging string) error {
			files := slices.Clone(to.files)
			files[at].Path, files[at].Exists = staging, true
			read, err := l.readAgent(to, files, nil, false)
			if err == nil && !does.shows(read) {
				err = editNotApplied()
			}
			return err
		},
	})
}

func noTarget() error {
	return agents.Refuse(coreapi.CodeNotSupported, reasonNoTarget, "The agent keeps no editable file for this kind of item.")
}

func planServer(to *target, library *agents.Library, now *snapshot, change *agents.LibraryChange) (does planned, err error) {
	does.target = now.Targets.MCPServers
	if does.target == "" {
		return does, noTarget()
	}
	if change.Op == opRemove {
		has := func(read *snapshot) bool {
			return slices.ContainsFunc(read.MCPServers, func(copy agentServer) bool {
				return copy.Name == change.Name && copy.Origin == agents.OriginUser
			})
		}
		return does.removes(categoryServers, "name", change.Name, now, has)
	}
	at := slices.IndexFunc(library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == change.Name })
	if at < 0 {
		return does, unknownItem()
	}
	server, support := &library.MCPServers[at], serverSupport(to.configuration)
	if blocked := serverBlocked(server, &support); blocked != "" {
		return does, serverRefused(blocked)
	}
	does.change = map[string]any{"category": categoryServers, "op": opPut, "server": restrict(server, &support)}
	does.shows = func(read *snapshot) bool {
		return slices.ContainsFunc(read.MCPServers, func(copy agentServer) bool { return holdsServer(&copy, server, &support) })
	}
	return does, nil
}

func planHook(to *target, library *agents.Library, now *snapshot, change *agents.LibraryChange) (does planned, err error) {
	does.target = now.Targets.Hooks
	if does.target == "" {
		return does, noTarget()
	}
	if change.Op == opRemove && (change.ID == "") == (change.Hook == nil) {
		return does, invalidChange("Removing a hook names the library hook or the agent's hook, not both.")
	}
	hook := change.Hook
	if change.Op == opPut || hook == nil {
		at := slices.IndexFunc(library.Hooks, func(hook agents.LibraryHook) bool { return hook.ID == change.ID })
		if at < 0 {
			return does, unknownItem()
		}
		written, blocked := writtenHook(&library.Hooks[at], to.configuration.Hooks)
		if blocked != "" {
			return does, hookRefused(blocked)
		}
		hook = &written
	}
	if change.Op == opRemove {
		has := func(read *snapshot) bool {
			return slices.ContainsFunc(read.Hooks, func(copy agents.AgentHook) bool { return sameHook(&copy, hook) && copy.Origin == agents.OriginUser })
		}
		return does.removes(categoryHooks, "hook", hook, now, has)
	}
	if !now.supportsEvent(hook.Event) {
		return does, hookRefused(reasonEvent)
	}
	does.change = map[string]any{"category": categoryHooks, "op": opPut, "hook": hook}
	does.shows = func(read *snapshot) bool {
		return slices.ContainsFunc(read.Hooks, func(copy agents.AgentHook) bool { return sameHook(&copy, hook) })
	}
	return does, nil
}

func planVariable(_ *target, library *agents.Library, now *snapshot, change *agents.LibraryChange) (does planned, err error) {
	does.target = now.Targets.Environment
	if does.target == "" {
		return does, noTarget()
	}
	if change.Op == opRemove {
		has := func(read *snapshot) bool {
			return slices.ContainsFunc(read.Environment, func(copy agentVariable) bool {
				return copy.Name == change.Name && copy.Origin == agents.OriginUser
			})
		}
		return does.removes(agents.CategoryEnvironment, "name", change.Name, now, has)
	}
	at := slices.IndexFunc(library.Environment, func(variable agents.LibraryVariable) bool { return variable.Name == change.Name })
	if at < 0 {
		return does, unknownItem()
	}
	variable := &library.Environment[at]
	if variable.Value == nil {
		return does, agents.Refuse(coreapi.CodeInvalidRequest, reasonValueMissing, "The environment variable has no value in the library.")
	}
	does.change = map[string]any{"category": agents.CategoryEnvironment, "op": opPut,
		"variable": map[string]any{"name": variable.Name, "value": *variable.Value}}
	does.shows = func(read *snapshot) bool {
		return slices.ContainsFunc(read.Environment, func(copy agentVariable) bool { return copy.is(variable) })
	}
	return does, nil
}

// removes is the removal of an item the user's files have now, named by item under key.
func (does planned) removes(category, key string, item any, now *snapshot, has func(*snapshot) bool) (planned, error) {
	if !has(now) {
		return does, notInAgent()
	}
	does.change = map[string]any{"category": category, "op": opRemove, key: item}
	does.shows = func(read *snapshot) bool { return !has(read) }
	return does, nil
}

func (l *Library) importServer(to *target, change *agents.LibraryChange) (changed, error) {
	now, err := l.readAgent(to, to.files, nil, false)
	if err != nil {
		return changed{}, err
	}
	copy := fittest(now.MCPServers, func(copy *agentServer) bool { return copy.Name == change.Name })
	if copy == nil {
		return changed{}, notInAgent()
	}
	server := restrict(copy.server(), nil)
	if !server.Off() {
		server.Enabled = nil
	}
	return l.importItem(to.at, change.Revision, func(library *agents.Library) error {
		if slices.ContainsFunc(library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == change.Name }) {
			return agents.Refuse(coreapi.CodeInvalidRequest, reasonServerExists, "The library already has an MCP server of this name.")
		}
		if len(library.MCPServers) >= maxItems {
			return libraryFull()
		}
		library.MCPServers = append(library.MCPServers, server)
		return nil
	}, nil)
}

func (l *Library) importVariable(to *target, change *agents.LibraryChange) (changed, error) {
	now, err := l.readAgent(to, to.files, nil, false)
	if err != nil {
		return changed{}, err
	}
	copy := fittest(now.Environment, func(copy *agentVariable) bool { return copy.Name == change.Name })
	if copy == nil {
		return changed{}, notInAgent()
	}
	return l.importItem(to.at, change.Revision, func(library *agents.Library) error {
		if slices.ContainsFunc(library.Environment, func(variable agents.LibraryVariable) bool { return variable.Name == change.Name }) {
			return itemExists()
		}
		if len(library.Environment) >= maxItems {
			return libraryFull()
		}
		library.Environment = append(library.Environment, agents.LibraryVariable{Name: copy.Name, Value: copy.Value})
		return nil
	}, nil)
}

// fittest is the first of the copies of an item with the lowest import rank, nil without one.
func fittest[T any, P interface {
	*T
	importRank() int
}](copies []T, is func(P) bool) P {
	var best P
	for i := range copies {
		if copy := P(&copies[i]); is(copy) && (best == nil || copy.importRank() < best.importRank()) {
			best = copy
		}
	}
	return best
}
