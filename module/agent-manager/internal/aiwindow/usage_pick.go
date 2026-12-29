package aiwindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// holds says the filter keeps exactly the group of key in the dimensions split divides by, so a
// second click on its row takes the filter off.
func (f usageFilter) holds(key agents.GroupKey, split usageSplit) bool {
	only := func(names []string, name string) bool { return len(names) == 1 && names[0] == name }
	switch split {
	case splitAgent:
		return only(f.agents, key.Agent)
	case splitProvider:
		return only(f.providers, key.Provider)
	case splitPurpose:
		return only(f.purposes, key.Purpose)
	case splitModelProvider:
		return only(f.models, key.Model) && only(f.providers, key.Provider)
	}
	return only(f.models, key.Model)
}

// narrowedTo is the filter with the dimensions split divides by set to the group of key alone; the
// other parts are as they were.
func (f usageFilter) narrowedTo(key agents.GroupKey, split usageSplit) usageFilter {
	switch split {
	case splitAgent:
		f.agents = []string{key.Agent}
	case splitProvider:
		f.providers = []string{key.Provider}
	case splitPurpose:
		f.purposes = []string{key.Purpose}
	case splitModelProvider:
		f.models, f.providers = []string{key.Model}, []string{key.Provider}
	default:
		f.models = []string{key.Model}
	}
	return f
}

// without is the filter with the dimensions split divides by emptied; the other parts are as they
// were.
func (f usageFilter) without(split usageSplit) usageFilter {
	switch split {
	case splitAgent:
		f.agents = nil
	case splitProvider:
		f.providers = nil
	case splitPurpose:
		f.purposes = nil
	case splitModelProvider:
		f.models, f.providers = nil, nil
	default:
		f.models = nil
	}
	return f
}

// toggleGroup narrows the page to the group of a row of a list, or takes the narrowing off when the
// page is narrowed to that group already.
func (m *Model) toggleGroup(key agents.GroupKey, split usageSplit) {
	filter := m.usage.filter
	if filter.holds(key, split) {
		m.setFilter(filter.without(split))
		return
	}
	m.setFilter(filter.narrowedTo(key, split))
}

// toggleModel narrows the page to one model, or takes the narrowing off when the page is narrowed to
// that model already.
func (m *Model) toggleModel(model string) {
	m.toggleGroup(agents.GroupKey{Model: model}, splitModel)
}

// keepsModel says the filter keeps this model alone, among the models.
func (f usageFilter) keepsModel(model string) bool {
	return slices.Equal(f.models, []string{model})
}

// clearNarrowing shows every request of the period again: it takes off the filters, the search and
// the narrowing to a bar, and reads once.
func (m *Model) clearNarrowing() {
	u := &m.usage
	u.searchText, u.searchTyped = "", ""
	u.searchSeq++
	if u.filter.none() && u.focus == nil {
		return
	}
	u.filter, u.focus = usageFilter{}, nil
	m.queryChanged()
}
