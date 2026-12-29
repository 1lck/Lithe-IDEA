package aiwindow

import (
	"context"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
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
	isHead       bool
	isGlobalHead bool
	groupKey     string
	heading      string
	unnamed      bool
	shownCount   int
	totalCount   int
	providerIcon *agents.GlobalIcon
	iconPath     string

	model agents.ListedModel
	// globalProviderID and globalWire are set when the row comes from Lithe's global custom
	// provider list rather than the agent plugin's built-in catalog.
	providerSelected bool
	globalProviderID string
	globalWire       string
	providerName     string
	// current says the CLI uses the model now.
	current bool
}

// providerGroup is one selectable provider bucket in the two-pane model picker and curator:
// either a compatible Global Provider from aiProviders.* or one provider group from the agent
// plugin's built-in model catalog.
type providerGroup struct {
	key      string
	isGlobal bool
	id       string
	name     string
	unnamed  bool
	icon     *agents.GlobalIcon
	iconPath string
	shown    int
	total    int
	allRows  []modelRow
	rows     []modelRow
}

// modelBrowserFilter configures how agentProviderGroups builds provider buckets and model rows.
type modelBrowserFilter struct {
	query                    string
	onlyShown                bool
	includeCurrentWhenHidden bool
	onlyTickedGlobal         bool
	includeBuiltin           bool
}

// globalModelKey encodes one global provider model as "<providerId>/<modelId>", matching Core's
// models.json activeGlobal format.
func globalModelKey(providerID, modelID string) string {
	return providerID + "/" + modelID
}

// isGlobalModelActive reports whether (providerID, modelID) is activated for owner in models.json:
// global provider models join an agent's model list only once activated for it.
func isGlobalModelActive(owner agents.ProvidersAgent, providerID, modelID string) bool {
	return slices.Contains(owner.ActiveGlobalModels, globalModelKey(providerID, modelID))
}

// groupKeyForGlobal returns the stable providerGroup key for one global provider ID.
func groupKeyForGlobal(providerID string) string { return "global:" + providerID }

// groupKeyForBuiltin returns the stable providerGroup key for one built-in provider ID.
func groupKeyForBuiltin(providerID string) string { return "builtin:" + providerID }

// agentPresetWires collects the Lithe base wire protocols declared by owner's presets.
// An agent that declares no preset wire protocols or cannot addProvider never matches global
// providers: the host never guesses by agent ID.
func agentPresetWires(owner agents.ProvidersAgent) map[string]bool {
	if !owner.MayConfigure || owner.ReadError != "" || !owner.Supports(agents.ProviderOpAdd) {
		return nil
	}
	wires := map[string]bool{}
	for _, preset := range owner.Presets {
		if preset.Wire != "" {
			wires[preset.Wire] = true
		}
	}
	if len(wires) == 0 {
		return nil
	}
	return wires
}

// matchedGlobalWire returns the first compatible base wire protocol for (provider, modelID) on
// owner, or empty string when owner declares no compatible preset wire. The wire must have an
// endpoint of its own: Core reaches a provider only over a protocol it has an endpoint for, so a
// provider that merely falls back to its base URL does not serve it.
func matchedGlobalWire(owner agents.ProvidersAgent, provider agents.GlobalProvider, modelID string) string {
	wires := agentPresetWires(owner)
	if len(wires) == 0 || !provider.IsEnabled() {
		return ""
	}
	var candidates []string
	for _, mod := range provider.Models {
		if mod.ID == modelID && mod.Protocol != "" {
			candidates = []string{mod.Protocol}
			break
		}
	}
	if len(candidates) == 0 {
		candidates = append(candidates, provider.Protocol)
		for _, ep := range provider.Endpoints {
			if ep.Protocol != "" && !slices.Contains(candidates, ep.Protocol) {
				candidates = append(candidates, ep.Protocol)
			}
		}
	}
	for _, w := range candidates {
		if wires[w] && provider.EndpointForProtocol(w) != "" {
			return w
		}
	}
	return ""
}

// Core records an explicit rename; matching endpoints alone cannot distinguish accounts.
func globalEntryID(owner agents.ProvidersAgent, id string) string {
	if entry := owner.GlobalEntries[id]; entry != "" {
		return entry
	}
	return id
}

func currentGlobalID(owner agents.ProvidersAgent, globals []agents.GlobalProvider) string {
	if owner.Provider == nil || owner.Provider.ID == "" {
		return ""
	}
	for id, entry := range owner.GlobalEntries {
		if entry == owner.Provider.ID {
			return id
		}
	}
	for _, gp := range globals {
		if globalEntryID(owner, gp.ID) == owner.Provider.ID {
			return gp.ID
		}
	}
	return ""
}

// globalEntryWire is the wire Core reaches owner's CLI entry of provider over, or empty string when
// owner declares no compatible preset wire: the wire of the protocol the entry already has when the
// provider still serves it, else the first wire the provider serves that owner has a preset for. It
// is the wire whose endpoint the key handed to Core belongs to, so it is not the wire of one model:
// a model may pin a protocol the entry does not use.
func globalEntryWire(owner agents.ProvidersAgent, provider agents.GlobalProvider) string {
	wires := agentPresetWires(owner)
	if len(wires) == 0 || !provider.IsEnabled() {
		return ""
	}
	serves := func(wire string) bool {
		return wire != "" && wires[wire] && provider.EndpointForProtocol(wire) != ""
	}
	for _, entry := range owner.Providers {
		if entry.ID != globalEntryID(owner, provider.ID) || entry.Protocol == "" {
			continue
		}
		for _, preset := range owner.Presets {
			if preset.Protocol == entry.Protocol && serves(preset.Wire) {
				return preset.Wire
			}
		}
		break
	}
	if serves(provider.Protocol) {
		return provider.Protocol
	}
	for _, ep := range provider.Endpoints {
		if serves(ep.Protocol) {
			return ep.Protocol
		}
	}
	return ""
}

// hasCompatibleGlobalModels reports whether at least one enabled global provider has a model
// compatible with owner's declared preset wire protocols.
func hasCompatibleGlobalModels(owner agents.ProvidersAgent, globals []agents.GlobalProvider) bool {
	for _, gp := range globals {
		if !gp.IsEnabled() {
			continue
		}
		for _, mod := range gp.Models {
			if matchedGlobalWire(owner, gp, mod.ID) != "" {
				return true
			}
		}
	}
	return false
}

// globalModelRows returns picker rows for compatible enabled global providers grouped by provider.
// onlySelected narrows to models ticked on the Global Providers page (while keeping the currently
// active model visible when it matches). Models not activated for the agent are excluded unless
// in use.
func globalModelRows(owner agents.ProvidersAgent, globals []agents.GlobalProvider, query string, onlySelected bool) []modelRow {
	groups, _, _ := agentProviderGroups(owner, globals, modelBrowserFilter{
		query:                    query,
		onlyShown:                true,
		includeCurrentWhenHidden: true,
		onlyTickedGlobal:         onlySelected,
		includeBuiltin:           false,
	})
	var rows []modelRow
	for _, g := range groups {
		if len(g.rows) == 0 {
			continue
		}
		rows = append(rows, modelRow{
			isHead:       true,
			isGlobalHead: true,
			groupKey:     g.key,
			heading:      g.name,
			shownCount:   g.shown,
			totalCount:   g.total,
			providerIcon: g.icon,
			iconPath:     g.iconPath,
		})
		rows = append(rows, g.rows...)
	}
	return rows
}

// agentProviderGroups partitions all compatible global-provider models and (optionally) built-in
// plugin models into per-provider groups with per-group and overall shown/total counts.
func agentProviderGroups(owner agents.ProvidersAgent, globals []agents.GlobalProvider, filter modelBrowserFilter) (groups []providerGroup, shownAll, totalAll int) {
	words := strings.Fields(strings.ToLower(filter.query))
	currentProvider := ""
	if owner.Provider != nil {
		currentProvider = owner.Provider.ID
	}
	currentModel := currentModelID(owner)
	currentGlobal := currentGlobalID(owner, globals)
	foundCurrentGlobal := false

	for _, gp := range globals {
		if !gp.IsEnabled() {
			continue
		}
		name := gp.Name
		if name == "" {
			name = gp.ID
		}
		g := providerGroup{
			key:      groupKeyForGlobal(gp.ID),
			isGlobal: true,
			id:       gp.ID,
			name:     name,
			icon:     gp.Icon,
			iconPath: gp.IconPath,
		}
		for _, mod := range gp.Models {
			wire := matchedGlobalWire(owner, gp, mod.ID)
			if wire == "" {
				continue
			}
			isCurrent := currentGlobal == gp.ID && currentModel == mod.ID
			if isCurrent {
				foundCurrentGlobal = true
			}
			if filter.onlyTickedGlobal && !mod.Selected && !(filter.includeCurrentWhenHidden && isCurrent) {
				continue
			}
			shown := isGlobalModelActive(owner, gp.ID, mod.ID)
			row := modelRow{
				model: agents.ListedModel{
					ID:            mod.ID,
					Name:          mod.Name,
					Provider:      gp.ID,
					ContextWindow: int64(mod.ContextWindow),
					Shown:         shown,
				},
				providerIcon:     gp.Icon,
				iconPath:         gp.IconPath,
				globalProviderID: gp.ID,
				providerSelected: mod.Selected,
				globalWire:       wire,
				providerName:     name,
				current:          isCurrent,
			}
			g.total++
			if shown {
				g.shown++
			}
			g.allRows = append(g.allRows, row)
			if filter.onlyShown && !shown && !(filter.includeCurrentWhenHidden && isCurrent) {
				continue
			}
			if len(words) > 0 {
				hay := strings.ToLower(strings.Join([]string{mod.ID, mod.Name, name, gp.ID, wire}, "\n"))
				matched := true
				for _, w := range words {
					if !strings.Contains(hay, w) {
						matched = false
						break
					}
				}
				if !matched {
					continue
				}
			}
			g.rows = append(g.rows, row)
		}
		if g.total == 0 {
			continue
		}
		shownAll += g.shown
		totalAll += g.total
		groups = append(groups, g)
	}

	if filter.includeBuiltin && modelListed(owner) {
		models := owner.Models
		if _, listed := listedModel(owner, currentModel); filter.onlyShown && filter.includeCurrentWhenHidden && currentModel != "" && !listed && !foundCurrentGlobal {
			models = append(slices.Clone(models), agents.ListedModel{ID: currentModel, Shown: true})
		}
		var builtinGroups []*providerGroup
		for _, model := range models {
			isCurrent := model.ID == currentModel && (currentProvider == "" || currentProvider == model.Provider)
			if currentProvider == "" && model.ID == currentModel {
				isCurrent = true
			}
			key := groupKeyForBuiltin(model.Provider)
			var into *providerGroup
			for _, bg := range builtinGroups {
				if bg.key == key {
					into = bg
					break
				}
			}
			if into == nil {
				into = &providerGroup{
					key:     key,
					id:      model.Provider,
					name:    providerTitle(owner, model.Provider),
					unnamed: model.Provider == "",
				}
				builtinGroups = append(builtinGroups, into)
			}
			row := modelRow{
				model:        model,
				providerName: into.name,
				current:      isCurrent,
			}
			into.total++
			if model.Shown {
				into.shown++
			}
			into.allRows = append(into.allRows, row)
			if filter.onlyShown && !model.Shown && !(filter.includeCurrentWhenHidden && isCurrent) {
				continue
			}
			if !modelMatches(owner, model, words) {
				continue
			}
			into.rows = append(into.rows, row)
		}
		for _, bg := range builtinGroups {
			shownAll += bg.shown
			totalAll += bg.total
			groups = append(groups, *bg)
		}
	}
	return groups, shownAll, totalAll
}

// flattenProviderGroups turns provider groups into right-pane table rows: when selectedGroup is
// empty ("All providers"), each non-empty group emits a collapsible header row followed by its
// models (unless collapsed); when selectedGroup names a specific group, only that group's models
// are emitted as a flat table.
func flattenProviderGroups(groups []providerGroup, selectedGroup string, collapsed map[string]bool) []modelRow {
	var rows []modelRow
	if selectedGroup != "" {
		for _, g := range groups {
			if g.key == selectedGroup {
				return append(rows, g.rows...)
			}
		}
		return nil
	}
	showHeads := len(groups) > 1 || (len(groups) == 1 && (groups[0].isGlobal || !groups[0].unnamed))
	for _, g := range groups {
		if len(g.rows) == 0 {
			continue
		}
		if showHeads {
			rows = append(rows, modelRow{
				isHead:       true,
				isGlobalHead: g.isGlobal,
				groupKey:     g.key,
				heading:      g.name,
				unnamed:      g.unnamed,
				shownCount:   g.shown,
				totalCount:   g.total,
				providerIcon: g.icon,
				iconPath:     g.iconPath,
			})
			if collapsed[g.key] {
				continue
			}
		}
		rows = append(rows, g.rows...)
	}
	return rows
}

// globalProviderDrift reports when owner's active CLI provider ID matches a global provider in
// globals, but the CLI's configured BaseURL no longer matches any endpoint on that global provider.
func globalProviderDrift(owner agents.ProvidersAgent, globals []agents.GlobalProvider) (agents.GlobalProvider, bool) {
	if owner.Provider == nil || owner.Provider.ID == "" {
		return agents.GlobalProvider{}, false
	}
	var gp *agents.GlobalProvider
	id := currentGlobalID(owner, globals)
	for i := range globals {
		if globals[i].ID == id {
			gp = &globals[i]
			break
		}
	}
	if gp == nil || !gp.IsEnabled() {
		return agents.GlobalProvider{}, false
	}
	cliURL := ""
	for _, p := range owner.Providers {
		if p.ID == owner.Provider.ID {
			cliURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
			break
		}
	}
	if cliURL == "" {
		return agents.GlobalProvider{}, false
	}
	if strings.TrimRight(strings.TrimSpace(gp.BaseURL), "/") == cliURL {
		return agents.GlobalProvider{}, false
	}
	for _, ep := range gp.Endpoints {
		if strings.TrimRight(strings.TrimSpace(ep.BaseURL), "/") == cliURL {
			return agents.GlobalProvider{}, false
		}
	}
	return *gp, true
}

// modelRows are the rows of a list of models grouped by provider, the groups in the order the plugin
// lists their first model. onlyShown keeps the models the user did not hide, and the model the CLI
// uses even when it is hidden: the user must see where they are, and a hidden model the CLI uses
// stays in the picker until another is chosen. An agent that hides its built-in models as a whole
// keeps no listed model but the one in use, as in the two-pane picker. A model in use that the
// plugin does not list is added, under no provider. query keeps the models that hold every word of
// it in their ID, name, provider or description, without regard to case. It only narrows what was
// read; it asks nothing of Core. Headings come with the groups when any listed model names a
// provider.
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
		if (onlyShown && !model.Shown || owner.HideBuiltinModels) && model.ID != current {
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

// shownModels counts the listed models the pickers show, and all of them: an agent that hides its
// built-in models as a whole shows none of them.
func shownModels(owner agents.ProvidersAgent) (shown, total int) {
	for _, model := range owner.Models {
		if model.Shown && !owner.HideBuiltinModels {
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

// modelsDialog is the two-pane curator dialog that activates global-provider models for one agent
// and shows or hides its built-in ones, independently from other agents.
type modelsDialog struct {
	open            bool
	agent           string
	query           string
	filterShown     bool
	includeSelected bool
	byVendor        bool
	sortNames       bool
	catalog         *curatorCatalog
	selectedGroup   string
	collapsed       map[string]bool
	leftList        ui.ListState
	list            ui.ListState
}

// modelPicker is the open model picker's own state: search query, selected provider in the left
// navigation pane, collapsed right-pane groups, and list scroll state.
type modelPicker struct {
	query         string
	selectedGroup string
	collapsed     map[string]bool
	leftList      ui.ListState
	list          ui.ListState
}

// modelItem names the switch of one built-in model of agent among the changes still running.
func modelItem(agent, id string) string { return agent + "\x00model\x00" + id }

// globalModelItem names the switch of one global provider model of agent among the changes running.
func globalModelItem(agent, key string) string { return agent + "\x00globalModel\x00" + key }

// hideBuiltinItem names the switch that hides or shows an agent's built-in models.
func hideBuiltinItem(agent string) string { return agent + "\x00hideBuiltin" }

// showModelsItem names the change that shows or hides models of agent in a batch among the changes
// still running.
func showModelsItem(agent string) string { return agent + "\x00models" }

// openModels opens the two-pane model curator dialog of agent, closing any open model picker.
func (m *Model) openModels(agent string) {
	u := &m.agentsUI
	u.picking = ""
	m.providers.notice = ""
	u.models = modelsDialog{open: true, agent: agent}
}

// showModel shows or hides one listed built-in model in the pickers, through Core, which keeps the
// switch. The switch shows what it asks for until the change ends, and the read after it shows what
// Core kept.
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

// activateGlobalModel activates or deactivates one global-provider model for agent only, through
// Core, which keeps it in models.json and, where the CLI keeps its own list of providers, writes it
// into the CLI's entry of the provider too. The tick shows what it asks for until the change ends.
func (m *Model) activateGlobalModel(agent, providerID, modelID string, on bool) {
	p := &m.providers
	item := globalModelItem(agent, globalModelKey(providerID, modelID))
	if p.wanted == nil {
		p.wanted = map[string]bool{}
	}
	p.wanted[item] = on
	change := m.newGlobalActivation(agent, providerID)
	action := "aiWindow.models.deactivate"
	if on {
		change.activate = []string{modelID}
		action = "aiWindow.models.activate"
	} else {
		change.deactivate = []string{modelID}
	}
	m.activateGlobalModels(agent, []string{item}, []globalActivation{change}, action)
}

// setHideBuiltinModels hides or shows all built-in models of agent in Lithe's pickers.
func (m *Model) setHideBuiltinModels(agent string, hide bool) {
	p := &m.providers
	item := hideBuiltinItem(agent)
	if p.wanted == nil {
		p.wanted = map[string]bool{}
	}
	p.wanted[item] = !hide
	h := hide
	action := "aiWindow.models.showBuiltin"
	if hide {
		action = "aiWindow.models.hideBuiltin"
	}
	m.changeModelVisibility(agent, item, agents.ShowModelsChange{HideBuiltin: &h}, action)
}

// setGroupModelsShown shows or hides every model in group for agent.
func (m *Model) setGroupModelsShown(agent string, group providerGroup, on bool) {
	m.setGroupsModelsShown(agent, []providerGroup{group}, on)
}

// setGroupsModelsShown activates or deactivates every global-provider model and shows or hides
// every built-in model across groups for agent. Check the entire batch before sending its first part.
func (m *Model) setGroupsModelsShown(agent string, groups []providerGroup, on bool) {
	var change agents.ShowModelsChange
	var globals []globalActivation
	for _, g := range groups {
		for _, row := range g.allRows {
			if row.model.Shown == on {
				continue
			}
			if row.globalProviderID == "" {
				if on {
					change.Show = append(change.Show, row.model.ID)
				} else {
					change.Hide = append(change.Hide, row.model.ID)
				}
				continue
			}
			i := slices.IndexFunc(globals, func(a globalActivation) bool { return a.providerID == row.globalProviderID })
			if i < 0 {
				globals = append(globals, m.newGlobalActivation(agent, row.globalProviderID))
				i = len(globals) - 1
			}
			if on {
				globals[i].activate = append(globals[i].activate, row.model.ID)
			} else {
				globals[i].deactivate = append(globals[i].deactivate, row.model.ID)
			}
		}
	}
	item := showModelsItem(agent)
	if len(globals) > 0 {
		owner, ok := m.providers.providersAgent(agent)
		if !ok || (on && !m.activationBatchFits(owner, globals)) {
			m.providers.notice = "agentProviders.invalidChange"
			return
		}
		action := "aiWindow.models.deactivateAll"
		if on {
			action = "aiWindow.models.activateAll"
		}
		m.activateGlobalModels(agent, []string{item}, globals, action)
	}
	if len(change.Show)+len(change.Hide) > 0 {
		action := "aiWindow.models.hideAll"
		if on {
			action = "aiWindow.models.showAll"
		}
		m.changeModelVisibility(agent, item, change, action)
	}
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

// changeModels sends built-in model switches to Core in the background with item marked busy.
func (m *Model) changeModels(agent, item string, show, hide []string, action string) {
	p := &m.providers
	p.run(m, item, "agentProviders.showModels", func(ctx context.Context, source Source) error {
		_, err := source.ShowModels(ctx, agent, show, hide)
		return err
	}, func() { m.record(action) })
}

// changeModelVisibility sends built-in visibility switches to Core in the background with item
// marked busy, then reads providers again like any other change.
func (m *Model) changeModelVisibility(agent, item string, change agents.ShowModelsChange, action string) {
	p := &m.providers
	p.run(m, item, "agentProviders.showModels", func(ctx context.Context, source Source) error {
		_, err := source.ChangeModelVisibility(ctx, agent, change)
		return err
	}, func() { m.record(action) })
}
