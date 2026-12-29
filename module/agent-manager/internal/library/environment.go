package library

import (
	"cmp"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// agentVariable is an environment variable in the files of an agent, as its plugin reports it.
type agentVariable struct {
	Name     string  `json:"name"`
	Value    *string `json:"value"`
	Origin   string  `json:"origin"`
	Provider string  `json:"provider"`
}

// validVariable says whether name is one of an environment variable.
func validVariable(name string) bool {
	return name != "" && len(name) <= maxName && only(name, "_") && (name[0] < '0' || name[0] > '9')
}

func (v *agentVariable) check() bool {
	return validVariable(v.Name) && fitsBytes(deref(v.Value), maxValue) && validOrigin(v.Origin) && validOptionalName(v.Provider)
}

// is says whether the agent has the variable with the value the library has.
func (v *agentVariable) is(variable *agents.LibraryVariable) bool {
	return v.Name == variable.Name && v.Value != nil && variable.Value != nil && *v.Value == *variable.Value
}

func (v *agentVariable) importRank() int {
	rank := 0
	if v.Value == nil {
		rank += 2
	}
	if v.Origin != agents.OriginUser {
		rank++
	}
	return rank
}

func (v *agentVariable) inLibrary(variables []agents.LibraryVariable) bool {
	return slices.ContainsFunc(variables, func(kept agents.LibraryVariable) bool { return v.is(&kept) })
}

func (v *agentVariable) answer(inLibrary bool) agents.AgentVariable {
	return agents.AgentVariable{Name: v.Name, ValueSet: v.Value != nil, Origin: v.Origin, Provider: v.Provider, InLibrary: inLibrary}
}

// keepValues gives variables without a value the one they had in kept.
func keepValues(variables, kept []agents.LibraryVariable) {
	for i := range variables {
		variable := &variables[i]
		from := cmp.Or(variable.RenamedFrom, variable.Name)
		variable.RenamedFrom, variable.ValueSet = "", false
		at := slices.IndexFunc(kept, func(old agents.LibraryVariable) bool { return old.Name == from })
		if variable.Value == nil && at >= 0 {
			variable.Value = kept[at].Value
		}
	}
}

func variableState(variable *agents.LibraryVariable, seen *view) (string, agents.ItemDetail) {
	on, held, blocked := false, false, ""
	for i := range seen.snapshot.Environment {
		if copy := &seen.snapshot.Environment[i]; copy.Name == variable.Name {
			held, on = true, on || copy.is(variable)
		}
	}
	if variable.Value == nil {
		blocked = reasonValueMissing
	}
	state, reason := itemState(on, held, seen.snapshot.Targets.Environment != "", blocked)
	return state, agents.ItemDetail{Reason: reason}
}
