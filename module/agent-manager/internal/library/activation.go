package library

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const maxKey = 1024

// route is how an agent reaches a global provider: over a protocol both speak.
type route struct {
	wire, address string
	preset        *agents.ProviderPreset
}

func (r *providers) route(global *agents.GlobalProvider, wire string) *route {
	address := global.EndpointForProtocol(wire)
	preset := first(r.Presets, func(preset *agents.ProviderPreset) bool { return preset.Wire == wire })
	if address == "" || preset == nil {
		return nil
	}
	return &route{wire, address, preset}
}

func (r *providers) anyRoute(global *agents.GlobalProvider, wires []string) *route {
	for _, wire := range wires {
		if found := r.route(global, wire); found != nil {
			return found
		}
	}
	return nil
}

// entryRoute keeps to protocol, what the CLI calls the one of its entry, while there is a route over it.
func (r *providers) entryRoute(global *agents.GlobalProvider, protocol string) *route {
	var wires []string
	for _, preset := range r.Presets {
		if protocol != "" && preset.Protocol == protocol && preset.Wire != "" {
			wires = append(wires, preset.Wire)
		}
	}
	return r.anyRoute(global, append(wires, wiresOf(global)...))
}

// wiresOf are the protocols of a provider, its main one first.
func wiresOf(global *agents.GlobalProvider) []string {
	wires := []string{global.Protocol}
	for _, endpoint := range global.Endpoints {
		wires = append(wires, endpoint.Protocol)
	}
	return wires
}

func globalModelOf(global *agents.GlobalProvider, id string) *agents.GlobalModel {
	return first(global.Models, func(model *agents.GlobalModel) bool { return model.ID == id })
}

// wiresFor are the protocols the provider serves a model over.
func wiresFor(global *agents.GlobalProvider, id string) []string {
	if model := globalModelOf(global, id); model != nil && model.Protocol != "" {
		return []string{model.Protocol}
	}
	return wiresOf(global)
}

func servesOver(global *agents.GlobalProvider, id, wire string) bool {
	return globalModelOf(global, id) != nil && slices.Contains(wiresFor(global, id), wire)
}

// globalModel is a model as an entry lists it. global is nil for a provider that is not a global one.
func globalModel(global *agents.GlobalProvider, id string) providerModel {
	if global != nil {
		if model := globalModelOf(global, id); model != nil {
			return providerModel{id, model.Name, model.ContextWindow}
		}
	}
	return providerModel{ID: id}
}

// globalOf is the global provider that has the entry id in the agent, or nil.
func (c *changing) globalOf(list []agents.GlobalProvider, id string) *agents.GlobalProvider {
	return first(list, func(global *agents.GlobalProvider) bool { return c.models.entry(global.ID) == id })
}

// entryModels are the active models of a provider served over wire. The model in use stays if the entry
// listed it, so that the CLI can go on with it.
func entryModels(global *agents.GlobalProvider, chosen *agentModels, wire string, listed []string, inUse string) []providerModel {
	models := []providerModel{}
	for _, id := range chosen.active(global.ID) {
		if servesOver(global, id, wire) {
			models = append(models, globalModel(global, id))
		}
	}
	if inUse != "" && slices.Contains(listed, inUse) && !slices.Contains(modelIDs(models), inUse) {
		models = append(models, globalModel(global, inUse))
	}
	return models
}

// savedModels are the models a CLI that holds only the provider in use gets with entry, nil when it does
// not speak the provider's protocols. adding says that models were activated.
func (c *changing) savedModels(global *agents.GlobalProvider, entry *savedProvider, inUse, adding bool) ([]string, error) {
	var way *route
	for _, wire := range wiresOf(global) {
		if found := c.now.route(global, wire); found != nil && found.address == entry.BaseURL && found.preset.Protocol == entry.Protocol {
			way = found
			break
		}
	}
	if way == nil {
		if way = c.now.entryRoute(global, entry.Protocol); way == nil {
			return nil, nil
		}
	}
	var listed []string
	if current := c.now.current(); inUse && current != nil && servesOver(global, c.now.model(), way.wire) {
		listed = current.Models
	}
	models := entryModels(global, &c.models, way.wire, listed, c.now.model())
	// The provider may have stopped to list the model the user chose.
	if entry.Model != "" && globalModelOf(global, entry.Model) == nil && slices.Contains(c.models.active(global.ID), entry.Model) {
		models = append(models, globalModel(global, entry.Model))
	}
	return modelIDs(models), c.checkCount(global, way.wire, len(models), adding)
}

// checkCount refuses more models than an entry lists, over wire or any other protocol the agent could
// go to later.
func (c *changing) checkCount(global *agents.GlobalProvider, wire string, count int, adding bool) error {
	for _, other := range wiresOf(global) {
		if adding && other != wire && c.now.route(global, other) != nil {
			count = max(count, len(entryModels(global, &c.models, other, nil, "")))
		}
	}
	if count > maxListedModels {
		return invalidProviderChange("A CLI entry lists at most %d models.", maxListedModels)
	}
	return nil
}

func incompatibleProtocol() error {
	return agents.Refuse(coreapi.CodeNotSupported, "agentProviders.incompatibleProtocol", "This agent declares no preset compatible with the provider's wire protocol.")
}

func disabledProvider() error { return invalidProviderChange("The global provider is disabled.") }

func validKey(key string) error {
	if len(key) <= maxKey && !hasControl(key) {
		return nil
	}
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentProviders.invalidKey", "A key is 1 to 1024 bytes without control characters or line breaks.")
}

// input is the provider as the CLI gets it. It has a found entry of the CLI on again.
func (c *changing) input(global *agents.GlobalProvider, way *route, found *reportedProvider) agents.ProviderInput {
	input := agents.ProviderInput{ID: c.models.entry(global.ID), Name: global.Name, BaseURL: way.address, Protocol: way.preset.Protocol}
	if !c.keepsList() {
		input.KeyVariable = way.preset.KeyVariable
		if found != nil && found.Enabled != nil && !*found.Enabled {
			input.Enabled = new(true)
		}
	}
	return input
}

// checkProvider says whether putProvider may be called.
func (c *changing) checkProvider(input *agents.ProviderInput) error {
	op, found := agents.ProviderOpAdd, c.now.find(input.ID)
	if c.keepsList() {
		if c.savedAs(input.ID) != nil {
			op = agents.ProviderOpUpdate
		} else if found != nil {
			return providerExists()
		}
		if slices.ContainsFunc(c.saved, func(other savedProvider) bool { return other.ID != input.ID && other.BaseURL == input.BaseURL }) {
			return agents.Refuse(coreapi.CodeInvalidRequest, "agentProviders.endpointExists", "Lithe already keeps a provider with this endpoint for the agent.")
		}
	} else if found != nil {
		if op = agents.ProviderOpUpdate; found.BuiltIn {
			return agents.Refuse(coreapi.CodeNotSupported, "agentProviders.builtInProvider", "A provider built into the CLI cannot be changed or removed.")
		}
	}
	if !c.declares(op) {
		return unsupportedOperation()
	}
	return nil
}

// putProvider adds or updates a provider of the agent. Without a key it keeps the one it has.
func (c *changing) putProvider(input agents.ProviderInput, key string) error {
	change := &providerChange{Op: agents.ProviderOpAdd, Provider: &changedProvider{ProviderInput: input}, Key: key}
	if !c.keepsList() {
		if c.now.find(input.ID) != nil {
			change.Op = agents.ProviderOpUpdate
		}
		return c.make(nil, change)
	}
	next := savedProvider{input.ID, input.Name, input.BaseURL, input.Protocol, input.Model, key != ""}
	active := c.now.savedInUse(c.saved)
	inUse := active != nil && active.ID == input.ID
	if entry := c.savedAs(input.ID); entry != nil {
		change.Op, change.Active = agents.ProviderOpUpdate, &inUse
		next.KeySet = next.KeySet || entry.KeySet
		*entry = next
	} else {
		c.saved = append(c.saved, next)
	}
	if key == "" && !inUse {
		return nil
	}
	return c.editSaved(&next, inUse, []*providerChange{change})
}

// selection is a model of a global provider, with an effort and a speed or "" for none in particular.
type selection struct {
	provider, model, effort, speed, key string
}

type useGlobalRequest struct {
	Agent      string `json:"agent"`
	ProviderID string `json:"providerId"`
	ModelID    string `json:"modelId"`
	Key        string `json:"key"`
}

func (l *Library) useGlobalModel(at *place, asked useGlobalRequest) (agents.ProvidersApplied, error) {
	if !validProviderID(asked.ProviderID) || !validGlobalModel(asked.ModelID) {
		return agents.ProvidersApplied{}, invalidProviderChange("The provider or the model is invalid.")
	}
	if err := validKey(asked.Key); err != nil {
		return agents.ProvidersApplied{}, err
	}
	return l.changeProviders(at, asked.Agent, func(c *changing) error {
		return c.selectGlobal(selection{provider: asked.ProviderID, model: asked.ModelID, key: asked.Key})
	})
}

// selectGlobal has the agent use a model of a global provider, and gives it the provider if it has to.
func (c *changing) selectGlobal(chosen selection) error {
	global, err := c.to.at.globalProvider(chosen.provider)
	if err != nil {
		return err
	}
	if !global.IsEnabled() {
		return disabledProvider()
	}
	if err := c.read(); err != nil {
		return err
	}
	c.selecting = true
	way := c.now.anyRoute(global, wiresFor(global, chosen.model))
	if way == nil {
		return incompatibleProtocol()
	}
	key := modelKey(global.ID, chosen.model)
	added := !slices.Contains(c.models.ActiveGlobal, key)
	if added {
		c.models.ActiveGlobal = append(c.models.ActiveGlobal, key)
	}
	if err := c.models.checkActive(global.ID); err != nil {
		return err
	}
	entry := c.models.entry(global.ID)
	found := c.now.find(entry)
	input := c.input(global, way, found)

	// listed are the models a CLI has to show with a provider Lithe keeps.
	var listed []string
	var inUse, put bool
	if c.keepsList() {
		input.Model = chosen.model
		next := savedProvider{input.ID, input.Name, input.BaseURL, input.Protocol, input.Model, false}
		active, saved := c.now.savedInUse(c.saved), c.savedAs(entry)
		inUse = active != nil && active.ID == entry
		if c.declares(agents.ProviderOpSetProviderModels) {
			if listed, err = c.savedModels(global, &next, inUse, added); err != nil {
				return err
			}
		}
		next.KeySet = saved != nil && saved.KeySet
		put = saved == nil || *saved != next || inUse && listed != nil && !c.now.current().lists(listed)
	} else {
		inUse = c.now.Provider != nil && c.now.Provider.ID == entry
		put = found == nil || !found.is(&input)
	}
	put = put || chosen.key != ""

	// Everything is checked before anything is written.
	set := providerChange{Op: agents.ProviderOpSetModel, Model: chosen.model, Effort: chosen.effort, Speed: chosen.speed}
	model := c.now.model() != set.Model || set.Effort != "" || set.Speed != ""
	if model && !c.declares(set.Op) || !inUse && !c.declares(agents.ProviderOpSetCurrent) {
		return unsupportedOperation()
	}
	if model {
		if c.now.Model != nil {
			if err := overridden(c.now.Model.Source); err != nil {
				return err
			}
		}
		// It is checked again later, with what the agent has then.
		tried := set
		if err := c.checkModel(&tried); err != nil {
			return err
		}
	}
	if !inUse {
		if err := c.mayChoose(); err != nil {
			return err
		}
	}
	if put {
		if err := c.checkProvider(&input); err != nil {
			return err
		}
	}
	var models []providerModel
	fills := !c.keepsList() && c.declares(agents.ProviderOpSetProviderModels)
	if fills {
		var before []string
		used := ""
		if found != nil {
			before = found.Models
		}
		if inUse {
			used = c.now.model()
		}
		models = entryModels(global, &c.models, way.wire, before, used)
		if !slices.Contains(modelIDs(models), chosen.model) {
			models = append(models, globalModel(global, chosen.model))
		}
		if err := c.checkCount(global, way.wire, len(models), added); err != nil {
			return err
		}
		fills = put || !found.lists(modelIDs(models))
	}

	if put {
		if err := c.putProvider(input, chosen.key); err != nil {
			return err
		}
	}
	if fills {
		if err := c.make(nil, &providerChange{Op: agents.ProviderOpSetProviderModels, ID: entry, Models: models}); err != nil {
			return err
		}
	}
	if !inUse {
		if err := c.make(nil, &providerChange{Op: agents.ProviderOpSetCurrent, ID: entry}); err != nil {
			return err
		}
	}
	if model {
		if err := c.checkModel(&set); err != nil {
			return err
		}
		if err := c.make(nil, &set); err != nil {
			return err
		}
	}
	uses := c.now.Provider != nil && c.now.Provider.ID == entry
	if c.keepsList() {
		active := c.now.savedInUse(c.saved)
		uses = active != nil && active.ID == entry && (listed == nil || c.now.current().lists(listed))
	}
	if !uses || c.now.model() != chosen.model {
		return providerEditNotApplied()
	}
	return nil
}

type activateRequest struct {
	Agent      string   `json:"agent"`
	ProviderID string   `json:"providerId"`
	Activate   []string `json:"activate"`
	Deactivate []string `json:"deactivate"`
	Key        string   `json:"key"`
}

// activateGlobalModels chooses which models of a global provider the agent offers.
func (l *Library) activateGlobalModels(at *place, asked activateRequest) (agents.ProvidersApplied, error) {
	both := slices.Concat(asked.Activate, asked.Deactivate)
	if !validProviderID(asked.ProviderID) || len(both) == 0 || repeats(both) || max(len(asked.Activate), len(asked.Deactivate)) > maxListedModels ||
		slices.ContainsFunc(both, func(id string) bool { return !validGlobalModel(id) }) {
		return agents.ProvidersApplied{}, invalidProviderChange("A change activates or deactivates models of one provider.")
	}
	if err := validKey(asked.Key); err != nil {
		return agents.ProvidersApplied{}, err
	}
	return l.changeProviders(at, asked.Agent, func(c *changing) error { return c.activate(&asked) })
}

func (c *changing) activate(asked *activateRequest) error {
	global, err := c.to.at.globalProvider(asked.ProviderID)
	if len(asked.Activate) > 0 {
		switch {
		case err != nil:
			return err
		case !global.IsEnabled():
			return disabledProvider()
		case slices.ContainsFunc(asked.Activate, func(id string) bool { return globalModelOf(global, id) == nil }):
			return unknownModel()
		}
	}
	c.models.ActiveGlobal = slices.DeleteFunc(c.models.ActiveGlobal, func(key string) bool {
		return slices.ContainsFunc(asked.Deactivate, func(id string) bool { return key == modelKey(asked.ProviderID, id) })
	})
	for _, id := range asked.Activate {
		if key := modelKey(asked.ProviderID, id); !slices.Contains(c.models.ActiveGlobal, key) {
			c.models.ActiveGlobal = append(c.models.ActiveGlobal, key)
		}
	}
	if err := c.models.checkActive(asked.ProviderID); err != nil {
		return err
	}
	// Models of a provider that is gone can still be deactivated.
	if err != nil || !c.declares(agents.ProviderOpSetProviderModels) {
		return nil
	}
	if err := c.read(); err != nil {
		return err
	}
	entry, adding := c.models.entry(global.ID), len(asked.Activate) > 0
	if c.keepsList() {
		return c.activateSaved(global, entry, adding)
	}
	found := c.now.find(entry)
	var protocol, used string
	var before []string
	if found != nil {
		protocol, before = found.Protocol, found.Models
	}
	way := c.now.entryRoute(global, protocol)
	if way == nil {
		if len(c.models.active(global.ID)) > 0 {
			return incompatibleProtocol()
		}
		return nil
	}
	if c.now.Provider != nil && c.now.Provider.ID == entry {
		used = c.now.model()
	}
	models := entryModels(global, &c.models, way.wire, before, used)
	if err := c.checkCount(global, way.wire, len(models), adding); err != nil {
		return err
	}
	written := len(c.written)
	if input := c.input(global, way, found); len(models) > 0 && (found == nil || !found.is(&input) || asked.Key != "") {
		if err := c.checkProvider(&input); err != nil {
			return err
		}
		if err := c.putProvider(input, asked.Key); err != nil {
			return err
		}
	}
	if found == nil && len(models) == 0 || len(c.written) == written && found.lists(modelIDs(models)) {
		return nil
	}
	return c.make(nil, &providerChange{Op: agents.ProviderOpSetProviderModels, ID: entry, Models: models})
}

// activateSaved tells a CLI that holds only the provider in use, if that is this one.
func (c *changing) activateSaved(global *agents.GlobalProvider, id string, adding bool) error {
	entry := c.savedAs(id)
	if entry == nil {
		return nil
	}
	active := c.now.savedInUse(c.saved)
	inUse := active != nil && active.ID == id
	models, err := c.savedModels(global, entry, inUse, adding)
	if err != nil || models == nil || !inUse || c.now.current().lists(models) {
		return err
	}
	if !c.declares(agents.ProviderOpUpdate) {
		return unsupportedOperation()
	}
	// The model in use may be another than the one that was saved with the provider.
	input := entry.input()
	input.Model = ""
	return c.editSaved(entry, true, []*providerChange{{Op: agents.ProviderOpUpdate, Provider: &changedProvider{ProviderInput: input}, Active: &inUse}})
}

type showModelsRequest struct {
	Agent       string   `json:"agent"`
	Show        []string `json:"show"`
	Hide        []string `json:"hide"`
	HideBuiltin *bool    `json:"hideBuiltin"`
}

// showModels chooses which of its own models an agent offers.
func (l *Library) showModels(at *place, asked showModelsRequest) (agents.ProvidersApplied, error) {
	both := slices.Concat(asked.Show, asked.Hide)
	if repeats(both) || !validModelIDs(asked.Show, maxListedModels) || !validModelIDs(asked.Hide, maxListedModels) || len(both) == 0 && asked.HideBuiltin == nil {
		return agents.ProvidersApplied{}, invalidProviderChange("A change shows or hides at least one model, and none twice.")
	}
	return l.changeProviders(at, asked.Agent, func(c *changing) error {
		if asked.HideBuiltin != nil {
			c.models.HideBuiltin = *asked.HideBuiltin
		}
		if len(both) == 0 {
			return nil
		}
		listed, err := c.listed()
		if err != nil {
			return err
		}
		if slices.ContainsFunc(both, func(id string) bool { return !slices.Contains(listed, id) }) {
			return unknownModel()
		}
		hidden := slices.DeleteFunc(slices.Clone(c.models.Hidden), func(id string) bool { return slices.Contains(asked.Show, id) })
		for _, id := range asked.Hide {
			if !slices.Contains(hidden, id) {
				hidden = append(hidden, id)
			}
		}
		// The oldest of the models the CLI does not list any more go first.
		excess := len(hidden) - maxChosen
		hidden = slices.DeleteFunc(hidden, func(id string) bool {
			drop := excess > 0 && !slices.Contains(listed, id)
			if drop {
				excess--
			}
			return drop
		})
		return c.hide(hidden)
	})
}

// listed are the models of the agent. Only a CLI whose own menu follows has to be asked each time.
func (c *changing) listed() ([]string, error) {
	models, known := c.library.models.Load(c.to.agent.Key)
	if !known || c.now != nil || c.declares(agents.ProviderOpSetModelMenu) {
		if err := c.read(); err != nil {
			return nil, err
		}
		models = c.now.Models
	}
	var ids []string
	for _, model := range models.([]agents.ListedModel) {
		ids = append(ids, model.ID)
	}
	return ids, nil
}

// hide hides these models, in the menu of the CLI too when its plugin changes that.
func (c *changing) hide(hidden []string) error {
	c.models.Hidden = hidden
	if !c.declares(agents.ProviderOpSetModelMenu) {
		return nil
	}
	listed, err := c.listed()
	if err != nil {
		return err
	}
	shown := slices.DeleteFunc(orEmpty(listed), func(id string) bool { return slices.Contains(hidden, id) })
	if c.now.ModelMenu != nil && sameSet(c.now.ModelMenu, shown) {
		return nil
	}
	return c.edit(c.shows, &providerChange{Op: agents.ProviderOpSetModelMenu, Models: shown})
}

// useModel has the agent use a model with an effort and a speed, "" for what may stay as it is. A model
// the CLI does not list comes from the one global provider it is active from, or from provider.
func (c *changing) useModel(model, effort, speed, provider string) error {
	if err := c.read(); err != nil {
		return err
	}
	differs := func(wanted, now string) string {
		if wanted == now {
			return ""
		}
		return wanted
	}
	set := &providerChange{Model: model, Effort: differs(effort, optionID(c.now.Effort)), Speed: differs(speed, optionID(c.now.Speed)),
		keepsEffort: effort != "", keepsSpeed: speed != ""}
	if model != "" && c.now.listed(model) == nil {
		if global := c.activeFrom(model, provider); global != "" {
			return c.selectGlobal(selection{provider: global, model: model, effort: set.Effort, speed: set.Speed})
		}
	}
	var changes []*providerChange
	if differs(model, c.now.model()) != "" {
		set.Op = agents.ProviderOpSetModel
		changes = append(changes, set)
	} else {
		if set.Effort != "" {
			changes = append(changes, &providerChange{Op: agents.ProviderOpSetEffort, Effort: set.Effort})
		}
		if set.Speed != "" {
			changes = append(changes, &providerChange{Op: agents.ProviderOpSetSpeed, Speed: set.Speed})
		}
	}
	for _, change := range changes {
		if err := c.check(change); err != nil {
			return err
		}
	}
	for _, change := range changes {
		if err := c.make(nil, change); err != nil {
			return err
		}
	}
	return nil
}

// activeFrom is the global provider the model is active from, "" when that is none or not clear.
func (c *changing) activeFrom(model, wanted string) string {
	list, err := c.to.at.globalProviders()
	if err != nil {
		return ""
	}
	var found []string
	for i := range list {
		global := &list[i]
		if global.IsEnabled() && globalModelOf(global, model) != nil && slices.Contains(c.models.active(global.ID), model) &&
			(wanted == "" || wanted == global.ID || wanted == c.models.entry(global.ID)) {
			found = append(found, global.ID)
		}
	}
	if len(found) != 1 {
		return ""
	}
	return found[0]
}
