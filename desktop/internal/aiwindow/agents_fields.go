package aiwindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// fieldKind is how a row's model, effort, speed, provider or profile is shown.
type fieldKind uint8

const (
	// fieldText is typed: the model of an agent whose plugin lists none, which Core takes as any name.
	fieldText fieldKind = iota
	// fieldMenu is chosen among the values the plugin reported: the effort, the speed, the provider
	// and the profile.
	fieldMenu
	// fieldPicker is the model of an agent whose plugin lists its models, chosen in the picker.
	fieldPicker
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

// agentFieldSpec is one of the fields a row carries: the model, its effort and speed, the provider
// or the profile the agent's CLI uses, as its plugin reported them.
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
// whose plugin declares its change and that has something to set is a control: the model is chosen in
// the picker when the plugin lists models and typed when it lists none, the effort, the speed, the
// provider and the profile are chosen among those the plugin listed. A value with nothing to choose
// among, or whose change the plugin does not declare, is shown without a control; one that is not set
// and cannot be set leaves its field out. An agent whose configuration is not granted or could not be
// read has none.
func agentFieldSpecs(owner agents.ProvidersAgent) []agentFieldSpec {
	return agentFieldSpecsWithGlobals(owner, nil)
}

func agentFieldSpecsWithGlobals(owner agents.ProvidersAgent, globals []agents.GlobalProvider) []agentFieldSpec {
	if !owner.MayConfigure || owner.ReadError != "" {
		return nil
	}
	var specs []agentFieldSpec

	model := agentFieldSpec{op: agents.ProviderOpSetModel, kind: fieldText}
	if modelListed(owner) || hasCompatibleGlobalModels(owner, globals) {
		model.kind = fieldPicker
	}
	if owner.Model != nil {
		model.value, model.source, model.chosen = owner.Model.ID, owner.Model.Source, owner.Model.ID
	}
	if owner.Supports(agents.ProviderOpSetModel) {
		specs = append(specs, model.settled())
	} else if model.value != "" {
		model.kind = fieldFixed
		specs = append(specs, model.settled())
	}

	// The effort and the speed of the model: a menu of those the model in use takes when the plugin
	// declares the change, else just the value in use.
	specs = appendMenu(specs, owner, optionSpec(owner, agents.ProviderOpSetEffort))
	specs = appendMenu(specs, owner, optionSpec(owner, agents.ProviderOpSetSpeed))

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

// appendMenu adds an effort, speed, provider or profile field: a menu when its change is declared and there is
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
// in every row: the fields some agent in the list carries, in the order model, effort, speed, provider,
// profile, whether some agent has the button that updates its CLI or installs it, and whether some has
// the release notes of a newer version to open. An agent without a field leaves its place empty.
//
// folded are the fields a narrow page moved from the rows into the details, where each keeps its
// control.
type agentColumns struct {
	fields        []string
	update, notes bool
	folded        []string
}

// The widths fit reckons a row with, beside those of the fields and of the column at its end.
const (
	// agentRowPad is the padding of a row, left and right together, and agentRowGap the space between
	// two of its parts.
	agentRowPad, agentRowGap = 22, 8
	// agentDetailsWidth is the room of the button that opens the details, in the longer language.
	agentDetailsWidth = 68
)

// foldOrder are the fields a narrow page folds into the details, the first to go first: the
// profile, the speed and the effort. The model and the provider stay in the row.
var foldOrder = []string{agents.ProviderOpSetProfile, agents.ProviderOpSetSpeed, agents.ProviderOpSetEffort}

// nameRoom is the width a row room wide leaves the agent's name with every field at its full
// width.
func (cols agentColumns) nameRoom(room float32) float32 {
	room -= agentRowPad + agentRowGap + agentDetailsWidth
	if len(cols.fields) > 0 {
		room -= agentRowGap
	}
	for i, op := range cols.fields {
		if i > 0 {
			room -= agentFieldGap
		}
		room -= fieldWidth(op)
	}
	if cols.update || cols.notes {
		room -= agentRowGap
	}
	if cols.update {
		room -= agentUpdateWidth
	}
	if cols.notes {
		room -= agentNotesWidth + 4
	}
	return room
}

// fit are the columns for a page room wide. While the fields at their full width leave the name less
// than its least, one more of foldOrder goes from the rows into the details; what cannot be folded
// shrinks as before.
func (cols agentColumns) fit(room float32) agentColumns {
	cols.fields, cols.folded = slices.Clone(cols.fields), nil
	for _, op := range foldOrder {
		if cols.nameRoom(room) >= agentNameMin {
			break
		}
		if at := slices.Index(cols.fields, op); at >= 0 {
			cols.fields = slices.Delete(cols.fields, at, at+1)
			cols.folded = append(cols.folded, op)
		}
	}
	return cols
}

// fieldOrder is where the field that op sets stands among the fields of a row.
func fieldOrder(op string) int {
	switch op {
	case agents.ProviderOpSetModel:
		return 0
	case agents.ProviderOpSetEffort:
		return 1
	case agents.ProviderOpSetSpeed:
		return 2
	case agents.ProviderOpSetCurrent:
		return 3
	}
	return 4
}

// agentColumns decides the columns of the rows of list.
func (m *Model) agentColumns(list []Agent) agentColumns {
	var cols agentColumns
	cols.update, cols.notes = m.cliColumns(list)
	for _, agent := range list {
		owner, ok := m.providers.providersAgent(agent.Key)
		if !ok {
			continue
		}
		for _, spec := range agentFieldSpecsWithGlobals(owner, m.globalProviders.providers) {
			if !slices.Contains(cols.fields, spec.op) {
				cols.fields = append(cols.fields, spec.op)
			}
		}
	}
	slices.SortFunc(cols.fields, func(a, b string) int { return fieldOrder(a) - fieldOrder(b) })
	return cols
}
