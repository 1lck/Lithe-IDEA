package aiwindow

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Environment variables: variables the user keeps once in the library and puts into the agents
// whose CLI gives them to the processes it starts, in the file the agent's plugin names for them.
// Their values are secrets: Core keeps them in the library file and gives the window only whether
// a value is held, so the dialog never shows one, and a save that gives none keeps the one held.
// Core tells whether an agent holds the library's variable by the value the plugin reports, so a
// variable whose value changed is a conflict where it was on until it is put again.

// variableItem is the name a change of the library's variable named name marks busy.
func variableItem(name string) string { return "variable:" + name }

// variableDialog adds a variable to the library or edits the one named editing. value is a new
// value the user typed; blank keeps the one the library holds, which held says there is.
type variableDialog struct {
	open              bool
	editing           string
	name, value, note string
	held              bool
	problem           string
}

// variablesUsable says the agent's plugin names a file for environment variables, so the library's
// variables can be put in it or taken out.
func variablesUsable(agent agents.LibraryAgent) bool {
	return agent.Targets != nil && agent.Targets.Environment
}

// shownVariables are the library's variables the page shows: Core's matches of the filter, else
// all.
func (l *libraryModel) shownVariables() []agents.LibraryVariable {
	var keys []string
	if l.filtered() {
		keys = l.view.Matches.Environment
	}
	return matched(l.view.Library.Environment, func(variable agents.LibraryVariable) string { return variable.Name }, keys, l.filtered())
}

// libraryVariable is the library's variable named name, and whether there is one.
func (l *libraryModel) libraryVariable(name string) (agents.LibraryVariable, bool) {
	for _, variable := range l.view.Library.Environment {
		if variable.Name == name {
			return variable, true
		}
	}
	return agents.LibraryVariable{}, false
}

// openVariable opens the variable dialog on the library's variable named name, or on a new one
// for "".
func (m *Model) openVariable(name string) {
	d := variableDialog{open: true, editing: name}
	if variable, ok := m.library.libraryVariable(name); ok {
		d.name, d.note, d.held = variable.Name, variable.Note, variable.ValueSet
	}
	m.library.variable = d
}

// variable is the variable the dialog describes, or the i18n key of why it is not one. A new
// variable needs a value; an edited one keeps the value held when the field is blank. The value is
// kept as typed, spaces included, since an agent's process gets it as it is.
func (d *variableDialog) variable() (agents.LibraryVariable, string) {
	variable := agents.LibraryVariable{Name: strings.TrimSpace(d.name), Note: strings.TrimSpace(d.note)}
	if !validEnvironmentName(variable.Name) {
		return variable, "desktop.aiWindow.library.environment.problem.name"
	}
	switch {
	case d.value != "":
		if len(d.value) > maxVariableValue || strings.ContainsRune(d.value, 0) {
			return variable, "desktop.aiWindow.library.environment.problem.value"
		}
		value := d.value
		variable.Value = &value
	case d.editing == "":
		return variable, "desktop.aiWindow.library.environment.problem.valueRequired"
	default:
		variable.ValueSet = d.held
	}
	if utf8.RuneCountInString(variable.Note) > maxDescriptionRune || strings.ContainsRune(variable.Note, 0) {
		return variable, "desktop.aiWindow.library.environment.problem.note"
	}
	return variable, ""
}

// validEnvironmentName says name may name a library variable: 1 to 128 ASCII letters, digits and
// "_", not starting with a digit, as a shell names a variable.
func validEnvironmentName(name string) bool {
	if name == "" || len(name) > maxVariableName || (name[0] >= '0' && name[0] <= '9') {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// saveVariable saves the dialog's variable in the library and puts it again into the agents that
// held the variable it edits when its value or its name changed: Core tells the library's variable
// in an agent by its value, so a changed one is a conflict until it is put again. A renamed
// variable leaves those agents under its old name and goes in under its new one. The library is
// saved first, so a failure part way leaves it saved and the next read shows each agent as it is.
func (m *Model) saveVariable() {
	l := &m.library
	d := &l.variable
	old := d.editing
	variable, problem := d.variable()
	library := l.savedLibrary()
	variables := library.Environment
	at := -1
	for i, other := range variables {
		switch {
		case other.Name == old && old != "":
			at = i
		case other.Name == variable.Name && problem == "":
			problem = "desktop.aiWindow.library.environment.problem.nameTaken"
		}
	}
	if problem == "" && at < 0 && len(variables) >= maxLibraryItems {
		problem = "desktop.aiWindow.library.environment.problem.full"
	}
	if d.problem = problem; problem != "" {
		return
	}
	renamed := old != "" && old != variable.Name
	rewrite := false
	if at >= 0 {
		rewrite = variable.Value != nil || renamed
		variable = variables[at].Edit(variable)
		variables[at] = variable
	} else {
		variables = append(variables, variable)
	}
	library.Environment = variables
	var on []string
	if rewrite {
		on = agentsWith(l.view.States.Environment[old], agents.ItemOn)
	}
	revision := l.view.Revision
	d.open = false
	name := variable.Name
	m.change("agentLibrary.save", []string{variableItem(old), variableItem(name)}, func(ctx context.Context, source Source) error {
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			return err
		}
		for _, key := range on {
			if renamed {
				if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "remove", Name: old}); err != nil {
					return err
				}
			}
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "put", Name: name}); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record("aiWindow.library.environment.save")
			m.savedToast()
		}
	})
}

// removeVariables takes the library's variables named names out of the agents that hold them with
// the library's value, then out of the library, which one save does for all of them. A name the
// library does not hold is left out; action is what the host's log records.
func (m *Model) removeVariables(names []string, action string) {
	l := &m.library
	gone := make(map[string]bool, len(names))
	var items []string
	var removals []agentChange
	for _, name := range names {
		if _, ok := l.libraryVariable(name); !ok {
			continue
		}
		gone[name] = true
		items = append(items, variableItem(name))
		for _, key := range agentsWith(l.view.States.Environment[name], agents.ItemOn) {
			removals = append(removals, agentChange{agent: key, change: agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "remove", Name: name}})
		}
	}
	if len(items) == 0 {
		return
	}
	library := l.savedLibrary()
	library.Environment = slices.DeleteFunc(library.Environment, func(variable agents.LibraryVariable) bool { return gone[variable.Name] })
	revision := l.view.Revision
	l.variable.open = false
	m.change("agentLibrary.save", items, func(ctx context.Context, source Source) error {
		for _, removal := range removals {
			if _, err := source.ApplyLibrary(ctx, removal.agent, removal.change); err != nil {
				return err
			}
		}
		_, err := source.SaveLibrary(ctx, revision, library)
		return err
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.removedToast()
		}
	})
}

// toggleVariable puts the library's variable named name into an agent or takes it out, by the
// agent's state of it.
func (m *Model) toggleVariable(name, agent, state string) {
	change := agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "put", Name: name}
	switch state {
	case agents.ItemOn:
		change.Op = "remove"
	case agents.ItemOff, agents.ItemConflict:
	default:
		return
	}
	m.apply(agent, variableItem(name), change)
}

// variableSource is a variable an import takes into the library: the agent's variable of name.
type variableSource struct {
	agent, name string
}

// bringVariables has Core copy the agents' variables into the library, values included, one after
// the other: each import names the revision the one before it left, and the first failure stops
// the rest. action is what the host's log records.
func (m *Model) bringVariables(found []variableSource, action string) {
	l := &m.library
	if len(found) == 0 {
		return
	}
	items := []string{tabBusyKey(libraryEnvironment)}
	for _, variable := range found {
		items = append(items, variableItem(variable.name))
	}
	revision := l.view.Revision
	m.change("agentLibrary.apply", items, func(ctx context.Context, source Source) error {
		for _, variable := range found {
			imported, err := source.ImportItem(ctx, variable.agent, agents.CategoryEnvironment, variable.name, revision)
			if err != nil {
				return err
			}
			revision = imported.Revision
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.savedToast()
		}
	})
}

// heldVariable is a variable an agent holds that the library does not hold with its value, with the
// copy Core lists it as and the found group Core put it in.
type heldVariable struct {
	agent    agents.LibraryAgent
	variable agents.AgentVariable
	copy     agents.FoundServerCopy
	group    *agents.FoundVariable
}

// foundVariableGroups are the variables agents hold that the library does not, as Core groups them
// in found: one group for each name. A copy whose agent or place the read does not list is left
// out.
func (l *libraryModel) foundVariableGroups() []foundGroup[heldVariable] {
	var groups []foundGroup[heldVariable]
	found := l.view.Found.Environment
	for i := range found {
		group := foundGroup[heldVariable]{key: found[i].Name}
		for _, copy := range found[i].Copies {
			agent, ok := l.libraryAgent(copy.Agent)
			if !ok || copy.Index < 0 || copy.Index >= len(agent.Environment) {
				continue
			}
			group.holders = append(group.holders, heldVariable{agent, agent.Environment[copy.Index], copy, &found[i]})
		}
		if len(group.holders) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

// variableImport is where Core takes a found variable into the library from, and whether it can:
// the agent Core names, whose copy it takes by its order of copies.
func variableImport(group foundGroup[heldVariable]) (variableSource, bool) {
	if len(group.holders) == 0 || !group.holders[0].group.Importable || group.holders[0].group.ImportFrom == "" {
		return variableSource{}, false
	}
	return variableSource{agent: group.holders[0].group.ImportFrom, name: group.key}, true
}

// variableRemovable says the agent's copy of a variable can be removed from it: it is in one of the
// user's own files, and the page may change the agent's files.
func variableRemovable(agent agents.LibraryAgent, variable agents.AgentVariable) bool {
	return variable.Origin == agents.OriginUser && agent.Editable && agent.ReadError == "" && variablesUsable(agent)
}
