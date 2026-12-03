package aiwindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// fieldKind is how a row's model, provider or profile is shown.
type fieldKind uint8

const (
	// fieldText is typed: the model, which Core takes as any name.
	fieldText fieldKind = iota
	// fieldMenu is chosen among the values the plugin reported: the provider and the profile.
	fieldMenu
	// fieldFixed is shown and cannot be changed here: the plugin does not declare the change, it has
	// nothing to choose among, or an environment variable sets the value.
	fieldFixed
)

// valueChoice is one value of a menu field: the ID Core is sent, its name, and what a note
// beside the name says about it.
type valueChoice struct {
	id, name string
	// disabled says the provider is switched off in the CLI, savedOnly that only the list Lithe keeps
	// holds it.
	disabled, savedOnly bool
	// model is the model a profile sets, shown beside the profile's name.
	model string
}

// agentFieldSpec is one of the fields a row carries: the model, the provider or the profile the
// agent's CLI uses, as its plugin reported them.
type agentFieldSpec struct {
	// op is the operation that sets the value: it names the field and the change.
	op   string
	kind fieldKind
	// value is what the CLI uses now, shown as it is read; chosen is the ID of the choice it is.
	value, chosen string
	choices       []valueChoice
	// source says where the value comes from.
	source *agents.ValueSource
	// overridden says an environment variable sets the value, so a change of the file would not
	// reach the CLI.
	overridden bool
}

// agentFieldSpecs decides which fields the row of an agent carries, and how each is shown. A field
// whose plugin declares its change and that has something to set is a control: the model is typed,
// the provider and the profile are chosen among those the plugin listed. A value with nothing to
// choose among, or whose change the plugin does not declare, is shown without a control; one that is
// not set and cannot be set leaves its field out. An agent whose configuration is not granted or
// could not be read has none.
func agentFieldSpecs(owner agents.ProvidersAgent) []agentFieldSpec {
	if !owner.MayConfigure || owner.ReadError != "" {
		return nil
	}
	var specs []agentFieldSpec

	model := agentFieldSpec{op: agents.ProviderOpSetModel, kind: fieldText}
	if owner.Model != nil {
		model.value, model.source = owner.Model.ID, owner.Model.Source
	}
	if owner.Supports(agents.ProviderOpSetModel) {
		specs = append(specs, model.settled())
	} else if model.value != "" {
		model.kind = fieldFixed
		specs = append(specs, model.settled())
	}

	provider := agentFieldSpec{op: agents.ProviderOpSetCurrent, kind: fieldMenu}
	if owner.Provider != nil {
		provider.value, provider.chosen, provider.source = providerName(*owner.Provider), owner.Provider.ID, owner.Provider.Source
	}
	for _, item := range owner.Providers {
		name := item.Name
		if name == "" {
			name = item.ID
		}
		provider.choices = append(provider.choices, valueChoice{
			id: item.ID, name: name, disabled: item.Enabled != nil && !*item.Enabled, savedOnly: item.Origin == agents.OriginLithe,
		})
	}
	specs = appendMenu(specs, owner, provider)

	profile := agentFieldSpec{op: agents.ProviderOpSetProfile, kind: fieldMenu}
	if owner.Profile != nil {
		profile.value, profile.chosen, profile.source = owner.Profile.Name, owner.Profile.Name, owner.Profile.Source
	}
	for _, item := range owner.Profiles {
		profile.choices = append(profile.choices, valueChoice{id: item.Name, name: item.Name, model: item.Model})
	}
	return appendMenu(specs, owner, profile)
}

// settled marks the field fixed when an environment variable sets its value.
func (s agentFieldSpec) settled() agentFieldSpec {
	if s.source != nil && s.source.Layer == agents.LayerEnvironment {
		s.overridden, s.kind = true, fieldFixed
	}
	return s
}

// appendMenu adds a provider or profile field: a menu when its change is declared and there is
// something to choose, else fixed text when it has a value, else nothing.
func appendMenu(specs []agentFieldSpec, owner agents.ProvidersAgent, field agentFieldSpec) []agentFieldSpec {
	switch {
	case owner.Supports(field.op) && len(field.choices) > 0:
		return append(specs, field.settled())
	case field.value != "":
		field.kind, field.choices = fieldFixed, nil
		return append(specs, field.settled())
	}
	return specs
}

// agentColumns are the columns the rows of the list share, so that a column starts at the same place
// in every row: the fields some agent in the list carries, in the order model, provider, profile, and
// whether some agent has the button that updates its CLI. An agent without a field leaves its place
// empty.
type agentColumns struct {
	fields []string
	update bool
}

// fieldOrder is where the field that op sets stands among the fields of a row.
func fieldOrder(op string) int {
	switch op {
	case agents.ProviderOpSetModel:
		return 0
	case agents.ProviderOpSetCurrent:
		return 1
	}
	return 2
}

// agentColumns decides the columns of the rows of list.
func (m *Model) agentColumns(list []Agent) agentColumns {
	var cols agentColumns
	for _, agent := range list {
		if m.agentActions(agent).update != actionAbsent {
			cols.update = true
		}
		owner, ok := m.providers.providersAgent(agent.Key)
		if !ok {
			continue
		}
		for _, spec := range agentFieldSpecs(owner) {
			if !slices.Contains(cols.fields, spec.op) {
				cols.fields = append(cols.fields, spec.op)
			}
		}
	}
	slices.SortFunc(cols.fields, func(a, b string) int { return fieldOrder(a) - fieldOrder(b) })
	return cols
}
