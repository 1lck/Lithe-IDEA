package aiwindow

import (
	"context"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/vivaui/viva/ui"
)

// What the Agents page does with the models an agent's plugin lists. The host keeps no list of its
// own: everything here is a projection of what the plugin reported through Core (the models, the
// efforts and speeds the CLI offers, and the model's switches), and every choice is still checked by
// Core, which refuses a model, an effort or a speed the plugin did not list. Without a list the model
// stays a typed field, as before.

// modelListed says the plugin of owner lists models, so that the model is chosen and not typed.
func modelListed(owner agents.ProvidersAgent) bool { return len(owner.Models) > 0 }

// listedModel is the model the plugin lists under id.
func listedModel(owner agents.ProvidersAgent, id string) (agents.ListedModel, bool) {
	if id == "" {
		return agents.ListedModel{}, false
	}
	at := slices.IndexFunc(owner.Models, func(m agents.ListedModel) bool { return m.ID == id })
	if at < 0 {
		return agents.ListedModel{}, false
	}
	return owner.Models[at], true
}

// currentModelID is the model the CLI uses, empty when the plugin reported none.
func currentModelID(owner agents.ProvidersAgent) string {
	if owner.Model == nil {
		return ""
	}
	return owner.Model.ID
}

// modelTitle is what a model is shown as: its name, else its ID.
func modelTitle(model agents.ListedModel) string {
	if model.Name != "" {
		return model.Name
	}
	return model.ID
}

// providerTitle is the name of the provider of a listed model: the provider's own name, else its ID.
func providerTitle(owner agents.ProvidersAgent, id string) string {
	for _, provider := range owner.Providers {
		if provider.ID == id && provider.Name != "" {
			return provider.Name
		}
	}
	return id
}

// modelRow is a row of a list of models: the heading of a provider, or a model.
type modelRow struct {
	// isHead says the row heads a provider's models: heading is the provider's name, or unnamed says
	// the models name no provider, for the caller to give its own words.
	isHead  bool
	heading string
	unnamed bool

	model agents.ListedModel
	// current says the CLI uses the model now.
	current bool
}

// modelRows are the rows of a list of models grouped by provider, the groups in the order the plugin
// lists their first model. onlyShown keeps the models the user did not hide, and the model the CLI
// uses even when it is hidden: the user must see where they are, and a hidden model the CLI uses
// stays in the picker until another is chosen. A model in use that the plugin does not list is added,
// under no provider. query keeps the models that hold every word of it in their ID, name, provider or
// description, without regard to case. It only narrows what was read; it asks nothing of Core.
// Headings come with the groups when any listed model names a provider.
func modelRows(owner agents.ProvidersAgent, query string, onlyShown bool) []modelRow {
	words := strings.Fields(strings.ToLower(query))
	current := currentModelID(owner)
	models := owner.Models
	if _, listed := listedModel(owner, current); onlyShown && current != "" && !listed && modelListed(owner) {
		models = append(slices.Clone(models), agents.ListedModel{ID: current, Shown: true})
	}
	type group struct {
		provider string
		rows     []modelRow
	}
	var groups []*group
	named := false
	for _, model := range models {
		if onlyShown && !model.Shown && model.ID != current {
			continue
		}
		if !modelMatches(owner, model, words) {
			continue
		}
		if model.Provider != "" {
			named = true
		}
		var into *group
		for _, g := range groups {
			if g.provider == model.Provider {
				into = g
				break
			}
		}
		if into == nil {
			into = &group{provider: model.Provider}
			groups = append(groups, into)
		}
		into.rows = append(into.rows, modelRow{model: model, current: model.ID == current})
	}
	var rows []modelRow
	for _, g := range groups {
		if named {
			rows = append(rows, modelRow{isHead: true, heading: providerTitle(owner, g.provider), unnamed: g.provider == ""})
		}
		rows = append(rows, g.rows...)
	}
	return rows
}

// modelMatches says model holds every one of words, lower case, in what the user reads of it.
func modelMatches(owner agents.ProvidersAgent, model agents.ListedModel, words []string) bool {
	if len(words) == 0 {
		return true
	}
	text := strings.ToLower(strings.Join([]string{model.ID, model.Name, providerTitle(owner, model.Provider), model.Description}, "\n"))
	for _, word := range words {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// shownModels counts the listed models the pickers show, and all of them.
func shownModels(owner agents.ProvidersAgent) (shown, total int) {
	for _, model := range owner.Models {
		if model.Shown {
			shown++
		}
	}
	return shown, len(owner.Models)
}

// optionName is what an effort or a speed is shown as: the plugin's name for it, else its ID.
func optionName(options []agents.ModelOption, id string) string {
	for _, option := range options {
		if option.ID == id {
			if option.Name != "" {
				return option.Name
			}
			break
		}
	}
	return id
}

// optionSpec is the field of the effort or the speed that op sets. It offers the ones the model in
// use takes: when the plugin lists that model, those it lists, which are none when it lists none;
// without a listing for the model, every one the CLI offers. A value the model does not take is still
// shown as the one in use.
func optionSpec(owner agents.ProvidersAgent, op string) agentFieldSpec {
	options, current := owner.Efforts, owner.Effort
	if op == agents.ProviderOpSetSpeed {
		options, current = owner.Speeds, owner.Speed
	}
	spec := agentFieldSpec{op: op, kind: fieldMenu}
	if current != nil {
		spec.chosen, spec.source, spec.value = current.ID, current.Source, optionName(options, current.ID)
	}
	model, listed := listedModel(owner, currentModelID(owner))
	takes := model.Efforts
	if op == agents.ProviderOpSetSpeed {
		takes = model.Speeds
	}
	for _, option := range options {
		if listed && !slices.Contains(takes, option.ID) {
			continue
		}
		spec.choices = append(spec.choices, valueChoice{id: option.ID, name: optionName(options, option.ID)})
	}
	return spec
}

// carriedOptions are the effort and the speed a change of the model to id carries, for the new model
// to take them: where the one in use is not among those the new model lists, the new model's own
// default, so that Core does not refuse the pair. Nothing is carried for a kind the agent has no
// change for, for a model the plugin does not list, for a model that lists none of the kind, for a
// value that follows the model (the default layer) or is set by the environment, and when the new
// model names no default; Core then decides, and its refusal is shown.
func carriedOptions(owner agents.ProvidersAgent, id string) (effort, speed string) {
	next, ok := listedModel(owner, id)
	if !ok {
		return "", ""
	}
	if owner.Supports(agents.ProviderOpSetEffort) {
		effort = carriedOption(owner.Effort, next.Efforts, next.DefaultEffort)
	}
	if owner.Supports(agents.ProviderOpSetSpeed) {
		speed = carriedOption(owner.Speed, next.Speeds, next.DefaultSpeed)
	}
	return effort, speed
}

// carriedOption is fallback when the value in use is one the new model does not take, else empty.
func carriedOption(current *agents.CurrentOption, takes []string, fallback string) string {
	switch {
	case current == nil || len(takes) == 0 || slices.Contains(takes, current.ID):
		return ""
	case current.Source != nil && (current.Source.Layer == agents.LayerDefault || current.Source.Layer == agents.LayerEnvironment):
		return ""
	case !slices.Contains(takes, fallback):
		return ""
	}
	return fallback
}

// modelsDialog is the dialog that shows or hides the models of one agent in Lithe's pickers.
type modelsDialog struct {
	open  bool
	agent string
	// query narrows the models it lists.
	query string
	list  ui.ListState
}

// modelPicker is the open model picker's own state: what is typed in its search field and the list's
// scroll and choice. It is made new each time the picker opens.
type modelPicker struct {
	query string
	list  ui.ListState
}

// modelItem names the switch of one model of agent among the changes still running.
func modelItem(agent, id string) string { return agent + "\x00model\x00" + id }

// showModelsItem names the change that shows or hides models of agent in a batch among the changes
// still running.
func showModelsItem(agent string) string { return agent + "\x00models" }

// openModels opens the dialog of agent's models, closing the model picker it may be opened from.
func (m *Model) openModels(agent string) {
	u := &m.agentsUI
	u.picking = ""
	m.providers.notice = ""
	u.models = modelsDialog{open: true, agent: agent}
}

// showModel shows or hides one listed model in the pickers, through Core, which keeps the switch. The
// switch shows what it asks for until the change ends, and the read after it shows what Core kept.
func (m *Model) showModel(agent, id string, on bool) {
	p := &m.providers
	item := modelItem(agent, id)
	if p.wanted == nil {
		p.wanted = map[string]bool{}
	}
	p.wanted[item] = on
	var show, hide []string
	if on {
		show = []string{id}
	} else {
		hide = []string{id}
	}
	action := "aiWindow.models.hide"
	if on {
		action = "aiWindow.models.show"
	}
	m.changeModels(agent, item, show, hide, action)
}

// showAllModels shows every listed model of agent that is hidden, in one change.
func (m *Model) showAllModels(agent string) {
	owner, ok := m.providers.providersAgent(agent)
	if !ok {
		return
	}
	var show []string
	for _, model := range owner.Models {
		if !model.Shown {
			show = append(show, model.ID)
		}
	}
	if len(show) == 0 {
		return
	}
	m.changeModels(agent, showModelsItem(agent), show, nil, "aiWindow.models.showAll")
}

// changeModels sends the switches to Core in the background with item marked busy, then reads the
// providers again like any other change. Success says nothing more than the switches do; a refusal is
// shown over the page by its code, as every refusal of a change is.
func (m *Model) changeModels(agent, item string, show, hide []string, action string) {
	p := &m.providers
	p.run(m, item, "agentProviders.showModels", func(ctx context.Context, source Source) error {
		_, err := source.ShowModels(ctx, agent, show, hide)
		return err
	}, func() { m.record(action) })
}
