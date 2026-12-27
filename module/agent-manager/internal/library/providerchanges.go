package library

import (
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// providerChange is one change as the plugin gets it. Nothing may print one, as it may have a key.
type providerChange struct {
	Op       string           `json:"op"`
	Provider *changedProvider `json:"provider,omitempty"`
	// Active says that an updated provider is the one in use, for a CLI that holds only that one.
	Active *bool   `json:"active,omitzero"`
	Key    string  `json:"key,omitempty"`
	ID     string  `json:"id,omitempty"`
	Name   string  `json:"name,omitempty"`
	Model  string  `json:"model,omitempty"`
	Effort string  `json:"effort,omitempty"`
	Speed  string  `json:"speed,omitempty"`
	Value  *string `json:"value,omitzero"`
	// Models are the []string of a model menu or the []providerModel of a provider.
	Models any `json:"models,omitzero"`

	// keepsEffort and keepsSpeed say that the one in use was chosen for the new model too.
	keepsEffort, keepsSpeed bool
}

type changedProvider struct {
	agents.ProviderInput
	Models []string `json:"models,omitzero"`
}

// providerModel is a model as the entry of a provider in a CLI lists it.
type providerModel struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	ContextWindow uint64 `json:"contextWindow,omitempty"`
}

func modelIDs(models []providerModel) []string {
	ids := make([]string, len(models))
	for i := range models {
		ids[i] = models[i].ID
	}
	return ids
}

func sameSet(a, b []string) bool {
	in := func(all []string) func(string) bool {
		return func(id string) bool { return !slices.Contains(all, id) }
	}
	return !slices.ContainsFunc(a, in(b)) && !slices.ContainsFunc(b, in(a))
}

// changing changes the providers of an agent. Its steps are kept all or not at all.
type changing struct {
	library  *Library
	to       *target
	declared *adapter.Providers
	// now is what the plugin reports after the last step, nil before the first read.
	now *providers
	// saved are the providers Lithe keeps, for a CLI that holds only the one in use.
	saved, savedBefore []savedProvider
	models, before     agentModels
	// selecting says that a model of a global provider is chosen, whose models the entry already lists.
	selecting bool
	written   []*edited
	replaced  agents.ProvidersReplaced
}

// changeProviders runs work, and puts everything back when it fails.
func (l *Library) changeProviders(at *place, key string, work func(*changing) error) (answer agents.ProvidersApplied, err error) {
	agent, err := l.agent(key)
	if err != nil {
		return answer, err
	}
	declared, err := providersOf(agent)
	if err != nil {
		return answer, err
	}
	l.renaming.RLock()
	defer l.renaming.RUnlock()
	defer l.activation(key)()
	c := &changing{library: l, to: at.target(agent), declared: declared}
	if c.before, err = at.agentModels(key); err != nil {
		return answer, err
	}
	c.models = c.before.clone()
	if c.keepsList() {
		if c.savedBefore, err = at.savedProviders(key); err != nil {
			return answer, err
		}
		c.saved = slices.Clone(c.savedBefore)
	}
	if err = work(c); err == nil {
		err = c.commit()
	}
	if err != nil {
		l.writing.Lock()
		defer l.writing.Unlock()
		for _, file := range slices.Backward(c.written) {
			if undo := file.backup.revert(file.path, file.original); undo != nil {
				err = undo
			}
		}
		return answer, err
	}
	answer.Changed = len(c.written) > 0 || !slices.Equal(c.saved, c.savedBefore) || !c.models.same(&c.before)
	if c.replaced != (agents.ProvidersReplaced{}) {
		answer.Replaced = &c.replaced
	}
	return answer, nil
}

// commit stores what Lithe itself keeps.
func (c *changing) commit() error {
	c.library.writing.Lock()
	defer c.library.writing.Unlock()
	at, key := c.to.at, c.to.agent.Key
	listed := !slices.Equal(c.saved, c.savedBefore)
	if listed {
		if err := at.storeSaved(key, c.saved); err != nil {
			return err
		}
	}
	if c.models.same(&c.before) {
		return nil
	}
	err := at.storeModels(key, c.models)
	if err != nil && listed {
		err = errors.Join(err, at.storeSaved(key, c.savedBefore))
	}
	return err
}

// keepsList says whether Lithe keeps the providers, as the CLI holds only the one in use.
func (c *changing) keepsList() bool { return c.declared.ListKeptBy == agents.ListKeptByLithe }

func (c *changing) declares(op string) bool {
	return c.declared.Edit != "" && slices.Contains(c.declared.Operations, op)
}

// read has the plugin report the providers, unless an earlier step did.
func (c *changing) read() (err error) {
	if c.now == nil {
		c.now, err = c.library.readProviders(c.to, c.to.files)
	}
	return err
}

type applyProvidersRequest struct {
	Agent  string                `json:"agent"`
	Change agents.ProviderChange `json:"change"`
}

// applyProviders makes a change the user chose.
func (l *Library) applyProviders(at *place, asked applyProvidersRequest) (agents.ProvidersApplied, error) {
	return l.changeProviders(at, asked.Agent, func(c *changing) error {
		change := &providerChange{Op: asked.Change.Op}
		valid := false
		switch from := &asked.Change; from.Op {
		case agents.ProviderOpSetModel:
			change.Model, change.Effort, change.Speed = from.Model, from.Effort, from.Speed
			valid = validName(from.Model) && optional(from.Effort, validToken) && optional(from.Speed, validToken) && optional(from.ProviderID, validProviderID)
		case agents.ProviderOpSetEffort:
			change.Effort, valid = from.Effort, validToken(from.Effort)
		case agents.ProviderOpSetSpeed:
			change.Speed, valid = from.Speed, validToken(from.Speed)
		case agents.ProviderOpSetCurrent:
			change.ID, valid = from.ID, validProviderID(from.ID)
		case agents.ProviderOpSetProfile:
			change.Name, valid = from.Name, validName(from.Name)
		case agents.ProviderOpSetSetting:
			change.ID, change.Value, valid = from.ID, from.Value, validProviderID(from.ID) && from.Value != nil
		}
		if !valid {
			return invalidProviderChange("The change does not have the fields its op takes.")
		}
		if err := c.read(); err != nil {
			return err
		}
		var provider *providerChange
		if asked.Change.ProviderID != "" {
			provider = &providerChange{Op: agents.ProviderOpSetCurrent, ID: asked.Change.ProviderID}
			if c.now.Targets.Provider != c.now.Targets.Model {
				return unsupportedOperation()
			}
			if err := c.check(provider); err != nil {
				return err
			}
		}
		if err := c.check(change); err != nil {
			return err
		}
		return c.make(provider, change)
	})
}

func overridden(source *agents.ValueSource) error {
	if source == nil || source.Layer != agents.LayerEnvironment {
		return nil
	}
	return agents.Refuse(coreapi.CodeNotSupported, "agentProviders.overridden", "An environment variable sets this, so changing the file would not take effect.")
}

func sourceOf(option *agents.CurrentOption) *agents.ValueSource {
	if option == nil {
		return nil
	}
	return option.Source
}

// check says whether the change is one the agent takes now.
func (c *changing) check(change *providerChange) error {
	if !c.declares(change.Op) || change.Op == agents.ProviderOpSetModel &&
		(change.Effort != "" && !c.declares(agents.ProviderOpSetEffort) || change.Speed != "" && !c.declares(agents.ProviderOpSetSpeed)) {
		return unsupportedOperation()
	}
	now := c.now
	switch change.Op {
	case agents.ProviderOpSetModel:
		if now.Model != nil {
			if err := overridden(now.Model.Source); err != nil {
				return err
			}
		}
		if len(now.Models) > 0 && now.listed(change.Model) == nil {
			return unknownModel()
		}
		return c.checkModel(change)
	case agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed:
		return c.checkModel(change)
	case agents.ProviderOpSetCurrent:
		if now.find(change.ID) == nil && c.savedAs(change.ID) == nil {
			return agents.Refuse(coreapi.CodeEntryNotFound, "agentProviders.unknownProvider", "The agent has no provider with this ID.")
		}
		return c.mayChoose()
	case agents.ProviderOpSetProfile:
		if !slices.ContainsFunc(now.Profiles, func(profile agents.ProviderProfile) bool { return profile.Name == change.Name }) {
			return agents.Refuse(coreapi.CodeEntryNotFound, "agentProviders.unknownProfile", "The agent has no profile with this name.")
		}
		if now.Profile != nil {
			return overridden(now.Profile.Source)
		}
	case agents.ProviderOpSetSetting:
		setting := first(now.Settings, func(setting *agents.AgentSetting) bool { return setting.ID == change.ID })
		switch {
		case setting == nil:
			return agents.Refuse(coreapi.CodeEntryNotFound, "agentProviders.unknownSetting", "The agent has no setting with this ID.")
		case !setting.IsEditable():
			return unsupportedOperation()
		case !takesValue(setting, *change.Value):
			return invalidProviderChange("The setting does not take this value.")
		}
		return overridden(setting.Source)
	}
	return nil
}

func (c *changing) mayChoose() error {
	if c.now.Provider == nil {
		return nil
	}
	return overridden(c.now.Provider.Source)
}

func (c *changing) savedAs(id string) *savedProvider {
	return first(c.saved, func(provider *savedProvider) bool { return provider.ID == id })
}

// checkModel says whether the model takes the effort and the speed, those in use for what the change
// leaves out. A new model that does not take the one in use brings its own.
func (c *changing) checkModel(change *providerChange) error {
	model := change.Model
	if model == "" {
		model = c.now.model()
	}
	if change.Model != "" {
		c.replaced = agents.ProvidersReplaced{}
	}
	listed := c.now.listed(model)
	none := &agents.ListedModel{}
	if listed != nil {
		none = listed
	}
	for _, level := range []struct {
		set                            *string
		op, unknown, fallback, message string
		keeps                          bool
		offered                        []agents.ModelOption
		takes                          []string
		current                        *agents.CurrentOption
		replaced                       **agents.OptionReplaced
	}{
		{&change.Effort, agents.ProviderOpSetEffort, "agentProviders.unknownEffort", none.DefaultEffort, "The agent offers no reasoning effort with this ID.",
			change.keepsEffort, c.now.Efforts, none.Efforts, c.now.Effort, &c.replaced.Effort},
		{&change.Speed, agents.ProviderOpSetSpeed, "agentProviders.unknownSpeed", none.DefaultSpeed, "The agent offers no speed with this ID.",
			change.keepsSpeed, c.now.Speeds, none.Speeds, c.now.Speed, &c.replaced.Speed},
	} {
		if *level.set != "" {
			if err := overridden(sourceOf(level.current)); err != nil {
				return err
			}
			if !slices.ContainsFunc(level.offered, func(option agents.ModelOption) bool { return option.ID == *level.set }) {
				return agents.Refuse(coreapi.CodeEntryNotFound, level.unknown, level.message)
			}
			if listed != nil && !slices.Contains(level.takes, *level.set) {
				return unsupportedCombination()
			}
			continue
		}
		used := optionID(level.current)
		source := sourceOf(level.current)
		if change.Model == "" || used == "" || source != nil && source.Layer == agents.LayerDefault || len(level.takes) == 0 || slices.Contains(level.takes, used) {
			continue
		}
		if level.keeps || level.fallback == "" || !c.declares(level.op) || overridden(source) != nil {
			return unsupportedCombination()
		}
		*level.set, *level.replaced = level.fallback, &agents.OptionReplaced{From: used, To: level.fallback}
	}
	return nil
}

// make makes a checked change, in one edit of the file with the choice of a provider before it, if any.
func (c *changing) make(provider, change *providerChange) error {
	together := []*providerChange{change}
	if provider != nil {
		together = []*providerChange{provider, change}
	}
	if c.keepsList() {
		return c.makeSaved(together)
	}
	follow, err := c.followUp(together[0])
	if err != nil {
		return err
	}
	if follow != nil && !c.declares(follow.Op) {
		return unsupportedOperation()
	}
	before := c.now
	if err := c.edit(c.shows, together...); err != nil || follow == nil {
		return err
	}
	if err := c.edit(c.shows, follow); err != nil {
		return err
	}
	if models, ok := follow.Models.([]providerModel); ok {
		// A CLI may have refused to choose a provider without models, or the other way round.
		if entry := before.find(follow.ID); entry.Models != nil && (len(entry.Models) == 0) != (len(models) == 0) {
			if err := c.edit(c.shows, together[0]); err != nil {
				return err
			}
		}
	}
	if !c.shows(c.now, follow) || slices.ContainsFunc(together, func(change *providerChange) bool { return !c.shows(c.now, change) }) {
		return providerEditNotApplied()
	}
	return nil
}

// followUp is the change that has to come after, for a CLI that keeps the models of the provider in use
// in another file than the choice of it.
func (c *changing) followUp(change *providerChange) (*providerChange, error) {
	if targets := c.now.Targets; !c.declares(agents.ProviderOpSetProviderModels) || targets.ModelCatalog == "" || targets.ModelCatalog == targets.Provider {
		return nil, nil
	}
	current := c.now.current()
	switch change.Op {
	case agents.ProviderOpSetProviderModels:
		if current != nil && current.ID == change.ID {
			return &providerChange{Op: agents.ProviderOpSetCurrent, ID: change.ID}, nil
		}
	case agents.ProviderOpSetCurrent:
		entry := c.now.find(change.ID)
		if entry == nil || entry.BuiltIn || entry.Models == nil {
			return nil, nil
		}
		list, err := c.to.at.globalProviders()
		if err != nil {
			return nil, err
		}
		global := c.globalOf(list, change.ID)
		var models []providerModel
		if global != nil && !c.selecting && len(c.models.active(global.ID)) > 0 {
			if route := c.now.entryRoute(global, entry.Protocol); route != nil {
				keep := ""
				if current != nil && current.ID == entry.ID {
					keep = c.now.model()
				}
				models = orEmpty(entryModels(global, &c.models, route.wire, entry.Models, keep))
			}
		}
		if models == nil {
			models = []providerModel{}
			for _, id := range entry.Models {
				models = append(models, globalModel(global, id))
			}
		}
		return &providerChange{Op: agents.ProviderOpSetProviderModels, ID: change.ID, Models: models}, nil
	}
	return nil, nil
}

// makeSaved is make for a CLI that holds only the provider in use, with the address and the models of
// it: a choice of another one gives it that one whole.
func (c *changing) makeSaved(together []*providerChange) error {
	change := together[0]
	entry := c.savedAs(change.ID)
	if entry == nil || change.Op != agents.ProviderOpSetCurrent {
		return c.edit(c.shows, together...)
	}
	active := c.now.savedInUse(c.saved)
	change.Provider = &changedProvider{ProviderInput: entry.input()}
	return c.editSaved(entry, active != nil && active.ID == entry.ID, together)
}

func (p *savedProvider) input() agents.ProviderInput {
	return agents.ProviderInput{ID: p.ID, Name: p.Name, BaseURL: p.BaseURL, Protocol: p.Protocol, Model: p.Model}
}

// editSaved has the CLI take over entry, one of the saved providers, with the first of the changes.
func (c *changing) editSaved(entry *savedProvider, inUse bool, together []*providerChange) error {
	change := together[0]
	if c.declares(agents.ProviderOpSetProviderModels) {
		list, err := c.to.at.globalProviders()
		if err != nil {
			return err
		}
		if global := c.globalOf(list, entry.ID); global != nil {
			if change.Provider.Models, err = c.savedModels(global, entry, inUse, false); err != nil {
				return err
			}
		}
	}
	if change.Op == agents.ProviderOpUpdate && inUse {
		if change.Provider.Models == nil {
			change.Provider.Models = c.now.current().Models
		}
		if change.Provider.Models != nil && change.Provider.Model == "" {
			change.Provider.Model = c.now.model()
		}
	}
	return c.edit(func(read *providers, shown *providerChange) bool {
		switch {
		case shown != change:
			return c.shows(read, shown)
		case change.Op != agents.ProviderOpSetCurrent && !inUse:
			// The plugin only keeps the key then, which the file does not show.
			return true
		}
		active, current, models := read.savedInUse(c.saved), read.current(), change.Provider.Models
		return active != nil && active.ID == entry.ID && (models == nil || current.lists(models)) && (change.Key == "" || current.KeySet)
	}, together...)
}

// lists says whether the CLI has exactly these models for the provider.
func (p *reportedProvider) lists(models []string) bool {
	return p != nil && p.Models != nil && sameSet(p.Models, models)
}

// shows says whether read has the change.
func (c *changing) shows(read *providers, change *providerChange) bool {
	switch change.Op {
	case agents.ProviderOpAdd, agents.ProviderOpUpdate:
		found := read.find(change.Provider.ID)
		return found != nil && found.is(&change.Provider.ProviderInput) && (change.Key == "" || found.KeySet)
	case agents.ProviderOpSetModel:
		return read.model() == change.Model && (change.Effort == "" || optionID(read.Effort) == change.Effort) &&
			(change.Speed == "" || optionID(read.Speed) == change.Speed)
	case agents.ProviderOpSetEffort:
		return optionID(read.Effort) == change.Effort
	case agents.ProviderOpSetSpeed:
		return optionID(read.Speed) == change.Speed
	case agents.ProviderOpSetModelMenu:
		return read.ModelMenu != nil && sameSet(read.ModelMenu, change.Models.([]string))
	case agents.ProviderOpSetProviderModels:
		return read.find(change.ID).lists(modelIDs(change.Models.([]providerModel)))
	case agents.ProviderOpSetCurrent:
		return read.Provider != nil && read.Provider.ID == change.ID
	case agents.ProviderOpSetProfile:
		return read.Profile != nil && read.Profile.Name == change.Name
	case agents.ProviderOpSetSetting:
		return slices.ContainsFunc(read.Settings, func(setting agents.AgentSetting) bool {
			return setting.ID == change.ID && setting.Value == *change.Value
		})
	}
	return false
}

// is says whether the CLI has the provider like this.
func (p *reportedProvider) is(input *agents.ProviderInput) bool {
	return p.ID == input.ID && p.Name == input.Name && p.BaseURL == input.BaseURL && p.Protocol == input.Protocol && p.KeyVariable == input.KeyVariable &&
		(input.Enabled == nil || p.Enabled != nil && *p.Enabled == *input.Enabled)
}

// file is the ID of the file a change goes to, "" for none.
func (t *providerTargets) file(op string) string {
	switch op {
	case agents.ProviderOpAdd, agents.ProviderOpUpdate:
		return t.Providers
	case agents.ProviderOpSetCurrent:
		return t.Provider
	case agents.ProviderOpSetProfile:
		return t.Profile
	case agents.ProviderOpSetModelMenu:
		return t.ModelMenu
	case agents.ProviderOpSetProviderModels:
		if t.ModelCatalog != "" {
			return t.ModelCatalog
		}
		return t.Providers
	case agents.ProviderOpSetSetting:
		if t.Settings != "" {
			return t.Settings
		}
	}
	return t.Model
}

// edit has the plugin make changes to one file, which the file has to show together.
func (c *changing) edit(shows func(*providers, *providerChange) bool, changes ...*providerChange) error {
	to, id := c.to, c.now.Targets.file(changes[len(changes)-1].Op)
	at := slices.IndexFunc(to.files, func(file file) bool { return file.ID == id })
	if at < 0 {
		return agents.Refuse(coreapi.CodeNotSupported, "agentProviders.noTarget", "The agent keeps no editable file for this change.")
	}
	var read *providers
	done, err := c.library.edit(&edit{
		at: to.at, owner: to.agent.Key, id: to.backupID(to.files[at].Path, id), path: to.files[at].Path,
		change: func(staging string, exists bool) (did bool, err error) {
			for _, change := range changes {
				changed, err := c.callEdit(id, staging, exists || did, change)
				if err != nil {
					return false, err
				}
				did = did || changed
			}
			return did, nil
		},
		shows: func(staging string) (err error) {
			files := slices.Clone(to.files)
			files[at].Path, files[at].Exists = staging, true
			if read, err = c.library.readProviders(to, files); err != nil {
				return err
			}
			if slices.ContainsFunc(changes, func(change *providerChange) bool { return !shows(read, change) }) {
				return providerEditNotApplied()
			}
			return nil
		},
	})
	if err != nil {
		return err
	}
	if c.now = read; done != nil {
		c.written = append(c.written, done)
		to.files[at].Exists = true
	}
	return nil
}

func (c *changing) callEdit(file, staging string, exists bool, change *providerChange) (bool, error) {
	var answer struct {
		Format  string `json:"format"`
		Version *int   `json:"version"`
		Changed *bool  `json:"changed"`
	}
	known, err := c.library.ask(c.to.agent, c.declared.Edit, map[string]any{
		"agentID": c.to.agent.AgentID, "change": change,
		"file": map[string]any{"id": file, "staging": staging, "exists": exists},
	}, &answer)
	if err != nil {
		return false, unlessUnavailable(err, "agentProviders.editFailed", "The agent plugin could not change the agent's models or providers.")
	}
	if !known || answer.Format != "litheAgentProvidersEdit" || answer.Version == nil || *answer.Version != 0 || answer.Changed == nil {
		return false, agents.Refuse(coreapi.CodeParseFailed, "agentProviders.invalidEdit", "The agent plugin returned an invalid edit answer.")
	}
	return *answer.Changed, nil
}
