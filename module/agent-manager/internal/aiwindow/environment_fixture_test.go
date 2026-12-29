package aiwindow

import (
	"fmt"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The environment variables of the synthetic data. The library keeps API_TOKEN with a value, on
// for Alpha and in conflict with Beta's own value, and PROXY_URL without one, which no agent can
// take. Alpha holds API_TOKEN as the library put it, its own GITHUB_TOKEN and an HTTP_PROXY its CLI
// brings, whose value the plugin does not report; Beta holds its own API_TOKEN and a GITHUB_TOKEN
// of another value.

// environmentFake is what Core keeps of the variables' values, which a read never gives: the
// library's by name, and each agent's by agent key and name.
type environmentFake struct {
	library map[string]string
	agents  map[string]string
}

// testEnvironment is the values of the synthetic data.
func testEnvironment() environmentFake {
	return environmentFake{
		library: map[string]string{"API_TOKEN": "library-token"},
		agents: map[string]string{
			alphaKey + "\x00API_TOKEN": "library-token", alphaKey + "\x00GITHUB_TOKEN": "alpha-github",
			betaKey + "\x00API_TOKEN": "beta-token", betaKey + "\x00GITHUB_TOKEN": "beta-github",
		},
	}
}

// addTestEnvironment puts the variables of the synthetic data into view: the library's, each
// agent's with the file that holds them, and the states and details Core reads for them.
func addTestEnvironment(view *agents.LibraryView) {
	view.Library.Environment = []agents.LibraryVariable{
		{Name: "API_TOKEN", ValueSet: true, Note: "Shared token of the docs search"},
		{Name: "PROXY_URL"},
	}
	view.States.Environment = map[string]map[string]string{
		"API_TOKEN": {alphaKey: agents.ItemOn, betaKey: agents.ItemConflict},
		"PROXY_URL": {alphaKey: agents.ItemUnsupported, betaKey: agents.ItemUnsupported},
	}
	view.StateDetails.Environment = map[string]map[string]agents.ItemDetail{
		"PROXY_URL": {alphaKey: {Reason: "agentLibrary.valueMissing"}, betaKey: {Reason: "agentLibrary.valueMissing"}},
	}
	for i := range view.Agents {
		agent := &view.Agents[i]
		switch agent.Agent {
		case alphaKey:
			agent.Targets.Environment = true
			agent.Environment = []agents.AgentVariable{
				{Name: "API_TOKEN", ValueSet: true, Origin: agents.OriginUser, InLibrary: true},
				{Name: "GITHUB_TOKEN", ValueSet: true, Origin: agents.OriginUser},
				{Name: "HTTP_PROXY", Origin: agents.OriginAgent, Provider: "Alpha Agent"},
			}
		case betaKey:
			agent.Targets.Environment = true
			agent.Environment = []agents.AgentVariable{
				{Name: "API_TOKEN", ValueSet: true, Origin: agents.OriginUser},
				{Name: "GITHUB_TOKEN", ValueSet: true, Origin: agents.OriginUser},
			}
		}
	}
}

// foundVariablesOf groups the variables agents hold outside the library as Core's found does: by
// name, the copies whose values differ as distinct variants and a copy without a reported value
// the same as no other. A group whose name the library holds is not importable; any other imports
// from the agent of the first copy with a reported value of the user's own, else the first with a
// reported value, else the first of the user's own, else the first.
func (f *fakeSource) foundVariablesOf(view agents.LibraryView) []agents.FoundVariable {
	var groups []agents.FoundVariable
	at := map[string]int{}
	values := map[string][]string{}
	type copyOf struct {
		agent    string
		variable agents.AgentVariable
	}
	held := map[string][]copyOf{}
	for _, agent := range view.Agents {
		for index, variable := range agent.Environment {
			if variable.InLibrary {
				continue
			}
			i, ok := at[variable.Name]
			if !ok {
				i = len(groups)
				at[variable.Name] = i
				_, inLibrary := (&libraryModel{view: view}).libraryVariable(variable.Name)
				groups = append(groups, agents.FoundVariable{Name: variable.Name, InLibrary: inLibrary})
			}
			variant := -1
			if variable.ValueSet {
				variant = slices.Index(values[variable.Name], f.environmentFake.agents[agent.Agent+"\x00"+variable.Name])
			}
			if variant < 0 {
				variant = len(values[variable.Name])
				value := "\x00unreported" + fmt.Sprint(variant)
				if variable.ValueSet {
					value = f.environmentFake.agents[agent.Agent+"\x00"+variable.Name]
				}
				values[variable.Name] = append(values[variable.Name], value)
			}
			group := &groups[i]
			group.Copies = append(group.Copies, agents.FoundServerCopy{Agent: agent.Agent, Index: index, Variant: variant, DiffersFromLibrary: group.InLibrary})
			group.Variants = len(values[variable.Name])
			held[variable.Name] = append(held[variable.Name], copyOf{agent.Agent, variable})
		}
	}
	for i := range groups {
		group := &groups[i]
		copies := held[group.Name]
		pick := -1
		for _, want := range []func(copyOf) bool{
			func(c copyOf) bool { return c.variable.ValueSet && c.variable.Origin == agents.OriginUser },
			func(c copyOf) bool { return c.variable.ValueSet },
			func(c copyOf) bool { return c.variable.Origin == agents.OriginUser },
			func(copyOf) bool { return true },
		} {
			if pick = slices.IndexFunc(copies, want); pick >= 0 {
				break
			}
		}
		switch {
		case group.InLibrary:
			group.Reason = "agentLibrary.itemExists"
		case len(view.Library.Environment) >= maxLibraryItems:
			group.Reason = "agentLibrary.libraryFull"
		default:
			group.Importable, group.ImportFrom = true, copies[pick].agent
			group.ValuesMissing = !copies[pick].variable.ValueSet
		}
	}
	return groups
}

// saveEnvironment keeps the variables of a saved library as Core does: a variable with a value
// takes it, one without keeps the value the library held for its name, or for the name it was
// renamed from; the library keeps no value, only whether it holds one. Each agent's state of a
// variable is then what its own file holds: the library's value is on, another value a conflict,
// and a library variable without a value goes into no agent. The caller holds the lock.
func (f *fakeSource) saveEnvironment(library *agents.Library) {
	values := map[string]string{}
	kept := make([]agents.LibraryVariable, len(library.Environment))
	for i, variable := range library.Environment {
		from := variable.Name
		if variable.RenamedFrom != "" {
			from = variable.RenamedFrom
		}
		value, ok := f.environmentFake.library[from]
		if variable.Value != nil {
			value, ok = *variable.Value, true
		}
		if ok {
			values[variable.Name] = value
		}
		kept[i] = agents.LibraryVariable{Name: variable.Name, ValueSet: ok, Note: variable.Note}
	}
	library.Environment = kept
	f.environmentFake.library = values
	states := map[string]map[string]string{}
	for _, variable := range kept {
		states[variable.Name] = map[string]string{}
	}
	for i := range f.library.Agents {
		agent := &f.library.Agents[i]
		if !variablesUsable(*agent) {
			continue
		}
		agent.Environment = slices.Clone(agent.Environment)
		for j := range agent.Environment {
			held := &agent.Environment[j]
			value, inLibrary := values[held.Name]
			held.InLibrary = inLibrary && held.ValueSet && held.Origin == agents.OriginUser && f.environmentFake.agents[agent.Agent+"\x00"+held.Name] == value
		}
		for _, variable := range kept {
			at := slices.IndexFunc(agent.Environment, func(v agents.AgentVariable) bool { return v.Name == variable.Name && v.Origin == agents.OriginUser })
			switch {
			case !variable.ValueSet:
				states[variable.Name][agent.Agent] = agents.ItemUnsupported
			case at < 0:
				states[variable.Name][agent.Agent] = agents.ItemOff
			case agent.Environment[at].InLibrary:
				states[variable.Name][agent.Agent] = agents.ItemOn
			default:
				states[variable.Name][agent.Agent] = agents.ItemConflict
			}
		}
	}
	f.library.States.Environment = states
}

// applyVariable makes a change of a variable in the agent's file as Core does: a put is refused
// into an agent whose plugin names no file for variables and for a variable the library has no
// value of, and writes the library's value; a remove takes the user's own variable out. The caller
// holds the lock.
func (f *fakeSource) applyVariable(agent string, change agents.LibraryChange) error {
	held := libraryAgentOf(&f.library, agent)
	if held == nil {
		return refusal("agentLibrary.unknownAgent")
	}
	if !variablesUsable(*held) {
		return refusal("agentLibrary.noTarget")
	}
	states := f.library.States.Environment[change.Name]
	key := agent + "\x00" + change.Name
	switch change.Op {
	case "put":
		value, ok := f.environmentFake.library[change.Name]
		if !ok {
			return refusal("agentLibrary.valueMissing")
		}
		variables := slices.DeleteFunc(slices.Clone(held.Environment), func(v agents.AgentVariable) bool {
			return v.Name == change.Name && v.Origin == agents.OriginUser
		})
		held.Environment = append(variables, agents.AgentVariable{Name: change.Name, ValueSet: true, Origin: agents.OriginUser, InLibrary: true})
		f.environmentFake.agents[key] = value
		if states != nil {
			states[agent] = agents.ItemOn
		}
	case "remove":
		before := len(held.Environment)
		held.Environment = slices.DeleteFunc(slices.Clone(held.Environment), func(v agents.AgentVariable) bool {
			return v.Name == change.Name && v.Origin == agents.OriginUser
		})
		if len(held.Environment) == before {
			return refusal("agentLibrary.notInAgent")
		}
		delete(f.environmentFake.agents, key)
		if states != nil {
			states[agent] = agents.ItemOff
		}
	}
	return nil
}

// importVariable copies the agent's variable into the library, value included, as Core does: it
// refuses a stale revision, a name the library holds, a full library and a variable the agent does
// not hold, and answers the library's next revision. A copy whose value the plugin did not report
// comes in without one. The caller holds the lock.
func (f *fakeSource) importVariable(agent, name, revision string) (agents.ItemImported, error) {
	if revision != f.library.Revision {
		return agents.ItemImported{}, refusal("agentLibrary.revisionChanged")
	}
	if _, ok := (&libraryModel{view: f.library}).libraryVariable(name); ok {
		return agents.ItemImported{}, refusal("agentLibrary.itemExists")
	}
	if len(f.library.Library.Environment) >= maxLibraryItems {
		return agents.ItemImported{}, refusal("agentLibrary.libraryFull")
	}
	held := libraryAgentOf(&f.library, agent)
	if held == nil {
		return agents.ItemImported{}, refusal("agentLibrary.notInAgent")
	}
	at := slices.IndexFunc(held.Environment, func(v agents.AgentVariable) bool { return v.Name == name })
	if at < 0 {
		return agents.ItemImported{}, refusal("agentLibrary.notInAgent")
	}
	copied := held.Environment[at]
	f.library.Library.Environment = append(slices.Clone(f.library.Library.Environment), agents.LibraryVariable{Name: name, ValueSet: copied.ValueSet})
	states := map[string]string{}
	for _, other := range f.library.Agents {
		if variablesUsable(other) {
			states[other.Agent] = agents.ItemOff
		}
	}
	if copied.ValueSet {
		f.environmentFake.library[name] = f.environmentFake.agents[agent+"\x00"+name]
		held.Environment = slices.Clone(held.Environment)
		held.Environment[at].InLibrary = true
		states[agent] = agents.ItemOn
	} else {
		for key := range states {
			states[key] = agents.ItemUnsupported
		}
	}
	if f.library.States.Environment == nil {
		f.library.States.Environment = map[string]map[string]string{}
	}
	f.library.States.Environment[name] = states
	f.itemImports++
	f.library.Revision = fmt.Sprintf("rev-import-%d", f.itemImports)
	return agents.ItemImported{Changed: true, Revision: f.library.Revision}, nil
}
