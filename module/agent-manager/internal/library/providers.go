package library

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	maxProviders     = 64
	maxPresets       = 128
	maxPresetHeaders = 16
	maxListedModels  = 512
	maxLevels        = 16
	maxSettings      = 32
	maxOptions       = 64
	maxSettingText   = 256
	maxURL           = 2048
	maxContextWindow = 1_000_000_000
)

// providers is what the plugin of an agent reports of the model and the providers its CLI uses.
type providers struct {
	Format           string                   `json:"format"`
	Version          *int                     `json:"version"`
	CLIVersion       string                   `json:"cliVersion"`
	Model            *agents.CurrentModel     `json:"model"`
	Provider         *agents.CurrentProvider  `json:"provider"`
	Providers        []reportedProvider       `json:"providers"`
	Profiles         []agents.ProviderProfile `json:"profiles"`
	Profile          *agents.CurrentProfile   `json:"profile"`
	Account          *agents.ProviderAccount  `json:"account"`
	EnvironmentNames []string                 `json:"environmentNames"`
	Models           []agents.ListedModel     `json:"models"`
	Efforts          []agents.ModelOption     `json:"efforts"`
	Speeds           []agents.ModelOption     `json:"speeds"`
	Effort           *agents.CurrentOption    `json:"effort"`
	Speed            *agents.CurrentOption    `json:"speed"`
	// ModelMenu is the models in the menu of the CLI, nil when the plugin does not say.
	ModelMenu []string                `json:"modelMenu"`
	Presets   []agents.ProviderPreset `json:"presets"`
	Settings  []agents.AgentSetting   `json:"settings"`
	Targets   providerTargets         `json:"targets"`
}

type reportedProvider struct {
	agents.ModelProvider
	// Models is the list the CLI has for the provider, nil when it has none.
	Models []string `json:"models"`
}

// providerTargets are the IDs of the files that hold each kind of setting, "" for one Lithe cannot change.
type providerTargets struct {
	Providers    string `json:"providers"`
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	Profile      string `json:"profile"`
	ModelMenu    string `json:"modelMenu"`
	Settings     string `json:"settings"`
	ModelCatalog string `json:"modelCatalog"`
}

func (r *providers) find(id string) *reportedProvider {
	return first(r.Providers, func(provider *reportedProvider) bool { return provider.ID == id })
}

func (r *providers) listed(id string) *agents.ListedModel {
	return first(r.Models, func(model *agents.ListedModel) bool { return model.ID == id })
}

// first is the first of items that matches, or nil.
func first[T any](items []T, matches func(*T) bool) *T {
	for i := range items {
		if matches(&items[i]) {
			return &items[i]
		}
	}
	return nil
}

func (r *providers) model() string {
	if r.Model == nil {
		return ""
	}
	return r.Model.ID
}

// current is the provider in use, nil when it is not among those the plugin reports.
func (r *providers) current() *reportedProvider {
	if r.Provider == nil {
		return nil
	}
	return r.find(r.Provider.ID)
}

// optionID is the ID of the effort or the speed in use, "" for none.
func optionID(option *agents.CurrentOption) string {
	if option == nil {
		return ""
	}
	return option.ID
}

// sources are all the places the plugin names.
func (r *providers) sources() []*agents.ValueSource {
	var all []*agents.ValueSource
	if r.Model != nil {
		all = append(all, r.Model.Source)
	}
	if r.Provider != nil {
		all = append(all, r.Provider.Source)
	}
	if r.Profile != nil {
		all = append(all, r.Profile.Source)
	}
	for _, option := range []*agents.CurrentOption{r.Effort, r.Speed} {
		if option != nil {
			all = append(all, option.Source)
		}
	}
	for i := range r.Providers {
		all = append(all, r.Providers[i].Source)
	}
	for i := range r.Profiles {
		all = append(all, r.Profiles[i].Source)
	}
	for i := range r.Settings {
		all = append(all, r.Settings[i].Source)
	}
	return slices.DeleteFunc(all, func(source *agents.ValueSource) bool { return source == nil })
}

func validProviderID(id string) bool { return id != "" && len(id) <= 128 && only(id, "-_.") }

func validToken(token string) bool { return token != "" && len(token) <= 64 && only(token, "-_.+") }

// validEndpoint says whether address is an http address without a user, a query or a fragment.
func validEndpoint(address string) bool {
	rest, ok := strings.CutPrefix(address, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(address, "http://")
	}
	host, _, _ := strings.Cut(rest, "/")
	return ok && len(address) <= maxURL && !hasSpace(address) && !strings.ContainsAny(address, "?#") &&
		host != "" && !strings.Contains(host, "@") && host[0] != ':'
}

func hasSpace(text string) bool { return strings.ContainsFunc(text, isSpaceOrControl) }

// optional says whether text is empty or valid.
func optional(text string, valid func(string) bool) bool { return text == "" || valid(text) }

// distinct says whether there are at most limit items, all valid and with different keys.
func distinct[T any](items []T, limit int, key func(*T) string, valid func(*T) bool) bool {
	seen := map[string]bool{}
	for i := range items {
		name := key(&items[i])
		if seen[name] || !valid(&items[i]) {
			return false
		}
		seen[name] = true
	}
	return len(items) <= limit
}

func validModelIDs(ids []string, limit int) bool {
	return distinct(ids, limit, func(id *string) string { return *id }, func(id *string) bool { return validName(*id) })
}

// options are the IDs of offered choices, and whether they may be offered.
func options(offered []agents.ModelOption, limit int) (map[string]bool, bool) {
	ids := map[string]bool{}
	valid := distinct(offered, limit, func(option *agents.ModelOption) string { return option.ID }, func(option *agents.ModelOption) bool {
		ids[option.ID] = true
		return validToken(option.ID) && validOptionalName(option.Name)
	})
	return ids, valid
}

// takes says whether a model may take these of the offered choices, and start with fallback.
func takes(taken []string, fallback string, offered map[string]bool) bool {
	return !repeats(taken) && !slices.ContainsFunc(taken, func(id string) bool { return !offered[id] }) &&
		(fallback == "" || slices.Contains(taken, fallback))
}

// check says whether the plugin may answer this for the files the agent declares.
func (r *providers) check(configuration *adapter.Configuration) bool {
	declares := func(file string) bool {
		for _, declared := range configuration.Files {
			if declared.ID == file {
				return true
			}
		}
		return file == ""
	}
	for _, target := range []string{r.Targets.Providers, r.Targets.Model, r.Targets.Provider, r.Targets.Profile, r.Targets.ModelMenu, r.Targets.Settings, r.Targets.ModelCatalog} {
		if !declares(target) {
			return false
		}
	}
	for _, source := range r.sources() {
		if !validSource(source) || !declares(source.File) {
			return false
		}
	}
	return r.Format == "litheAgentProviders" && r.Version != nil && *r.Version == 0 && optional(r.CLIVersion, validToken) &&
		(r.Model == nil || validName(r.Model.ID)) &&
		(r.Provider == nil || validProviderID(r.Provider.ID) && validOptionalName(r.Provider.Name)) &&
		(r.Profile == nil || validName(r.Profile.Name)) &&
		(r.Account == nil || validName(r.Account.Label)) &&
		optional(optionID(r.Effort), validToken) && optional(optionID(r.Speed), validToken) &&
		distinct(r.EnvironmentNames, maxSmallList, func(name *string) string { return *name }, func(name *string) bool { return validVariable(*name) }) &&
		distinct(r.Providers, maxProviders, func(provider *reportedProvider) string { return provider.ID }, (*reportedProvider).check) &&
		distinct(r.Profiles, maxProviders, func(profile *agents.ProviderProfile) string { return profile.Name }, func(profile *agents.ProviderProfile) bool {
			return validName(profile.Name) && validOptionalName(profile.Model) && optional(profile.Provider, validProviderID)
		}) &&
		r.checkModels() &&
		distinct(r.Settings, maxSettings, func(setting *agents.AgentSetting) string { return setting.ID }, validSetting) &&
		distinct(r.Presets, maxPresets, func(preset *agents.ProviderPreset) string { return preset.ID }, func(preset *agents.ProviderPreset) bool {
			return validPreset(preset, configuration.Providers.ListKeptBy)
		})
}

func (p *reportedProvider) check() bool {
	names := func(names []string) bool {
		return distinct(names, maxSmallList, func(name *string) string { return *name }, func(name *string) bool { return validProviderID(*name) })
	}
	return validProviderID(p.ID) && validName(p.Name) && optional(p.BaseURL, validEndpoint) && optional(p.Protocol, validToken) &&
		optional(p.KeyVariable, validVariable) && validOptionalName(p.Model) && validModelIDs(p.Models, maxListedModels) &&
		names(p.HeaderNames) && names(p.QueryParameterNames) && (len(p.Headers) == 0 || len(p.HeaderNames) == 0) &&
		distinct(p.Headers, maxSmallList, func(header *agents.ProviderHeader) string { return strings.ToLower(header.Name) }, func(header *agents.ProviderHeader) bool {
			return validProviderID(header.Name) && optional(header.Variable, validVariable)
		})
}

func (r *providers) checkModels() bool {
	efforts, validEfforts := options(r.Efforts, maxLevels)
	speeds, validSpeeds := options(r.Speeds, maxLevels)
	return validEfforts && validSpeeds &&
		distinct(r.Models, maxListedModels, func(model *agents.ListedModel) string { return model.ID }, func(model *agents.ListedModel) bool {
			return validName(model.ID) && validOptionalName(model.Name) && (model.Provider == "" || r.find(model.Provider) != nil) &&
				takes(model.Efforts, model.DefaultEffort, efforts) && takes(model.Speeds, model.DefaultSpeed, speeds) &&
				0 <= model.ContextWindow && model.ContextWindow <= maxContextWindow && fits(model.Description, maxDescription)
		}) &&
		!repeats(r.ModelMenu) && !slices.ContainsFunc(r.ModelMenu, func(id string) bool { return r.listed(id) == nil })
}

func validSource(source *agents.ValueSource) bool {
	switch source.Layer {
	case agents.LayerUser, agents.LayerDefault, agents.LayerProfile, agents.LayerEnvironment:
	default:
		return false
	}
	return (source.Path == "" || source.File == "" && len(source.Path) <= maxText && !hasControl(source.Path) && filepath.IsAbs(source.Path)) &&
		(source.Layer == agents.LayerEnvironment) == (source.Variable != "") && optional(source.Variable, validVariable) &&
		(source.Layer == agents.LayerProfile) == (source.Profile != "") && validOptionalName(source.Profile)
}

func validSetting(setting *agents.AgentSetting) bool {
	if !validProviderID(setting.ID) || !validName(setting.Label) || !fits(setting.Description, maxDescription) {
		return false
	}
	_, valid := options(setting.Options, maxOptions)
	return valid && (setting.Kind == agents.AgentSettingSelect) == (len(setting.Options) > 0) && (setting.Value == "" || takesValue(setting, setting.Value))
}

// takesValue says whether setting may be set to value.
func takesValue(setting *agents.AgentSetting, value string) bool {
	switch setting.Kind {
	case agents.AgentSettingToggle:
		return value == "true" || value == "false"
	case agents.AgentSettingSelect:
		return slices.ContainsFunc(setting.Options, func(option agents.ModelOption) bool { return option.ID == value })
	case agents.AgentSettingText:
		return fits(value, maxSettingText) && !hasControl(value)
	}
	return false
}

func validPreset(preset *agents.ProviderPreset, keptBy string) bool {
	return validProviderID(preset.ID) && validName(preset.Name) && fits(preset.Description, maxDescription) &&
		slices.Contains([]string{"", agents.PresetVendor, agents.PresetRelay, agents.PresetLocal}, preset.Kind) &&
		optional(preset.BaseURL, validEndpoint) && optional(preset.KeysURL, validEndpoint) && optional(preset.Protocol, validToken) &&
		(preset.Wire == "" || slices.Contains(agents.WireProtocols, preset.Wire)) && validOptionalName(preset.Model) &&
		(preset.KeyVariable == "" || keptBy == agents.ListKeptByCLI && validVariable(preset.KeyVariable)) &&
		distinct(preset.HeaderNames, maxPresetHeaders, func(name *string) string { return strings.ToLower(*name) }, func(name *string) bool { return validProviderID(*name) })
}

// providersOf is what the agent's plugin declares about providers, or that it declares nothing.
func providersOf(agent *adapter.Agent) (*adapter.Providers, error) {
	if declared := agent.Declared.Configuration.Providers; declared != nil {
		return declared, nil
	}
	return nil, agents.Refuse(coreapi.CodeEntryNotFound, "agentProviders.notDeclared", "The agent plugin does not report this agent's models and providers.")
}

// readProviders asks the plugin what files say, and remembers the models.
func (l *Library) readProviders(to *target, files []file) (*providers, error) {
	read := &providers{}
	known, err := l.ask(to.agent, to.configuration.Providers.Read, map[string]any{"agentID": to.agent.AgentID, "files": orEmpty(files)}, read)
	if err != nil {
		return nil, unlessUnavailable(err, "agentProviders.readFailed", "The agent plugin could not report the agent's models and providers.")
	}
	if !known || !read.check(to.configuration) {
		return nil, agents.Refuse(coreapi.CodeParseFailed, "agentProviders.invalidSnapshot", "The agent plugin returned invalid models or providers.")
	}
	l.models.Store(to.agent.Key, read.Models)
	return read, nil
}

// listProviders answers for every agent at once, as each waits for its plugin.
func (l *Library) listProviders(at *place, _ struct{}) (agents.ProvidersView, error) {
	declaring := slices.DeleteFunc(l.configurable(), func(agent *adapter.Agent) bool { return agent.Declared.Configuration.Providers == nil })
	answer := agents.ProvidersView{Agents: make([]agents.ProvidersAgent, len(declaring))}
	var looking sync.WaitGroup
	for i, agent := range declaring {
		looking.Go(func() { answer.Agents[i] = l.providersView(at.target(agent)) })
	}
	looking.Wait()
	return answer, nil
}

func (l *Library) providersView(to *target) agents.ProvidersAgent {
	agent, declared := to.agent, to.configuration.Providers
	entry := agents.ProvidersAgent{
		Agent: agent.Key, PluginID: agent.PluginID, AgentID: agent.AgentID, DisplayName: agent.DisplayName,
		MayConfigure: agent.MayConfigure, Operations: declared.Operations, ListKeptBy: declared.ListKeptBy,
	}
	if !agent.MayConfigure {
		return entry
	}
	for _, file := range to.files {
		entry.Files = append(entry.Files, agents.ProviderFile(file))
	}
	entry.Backup = to.backup()
	fail := func(err error) agents.ProvidersAgent {
		entry.ReadError = refusalCode(err)
		return entry
	}
	read, err := l.readProviders(to, to.files)
	if err != nil {
		return fail(err)
	}
	var saved []savedProvider
	if declared.ListKeptBy == agents.ListKeptByLithe {
		if saved, err = to.at.savedProviders(agent.Key); err != nil {
			return fail(err)
		}
	}
	chosen, err := to.at.agentModels(agent.Key)
	if err != nil {
		return fail(err)
	}
	for _, source := range read.sources() {
		if file := first(to.files, func(file *file) bool { return source.File != "" && file.ID == source.File }); file != nil {
			source.Path = file.Path
		}
	}
	read.showSaved(saved)
	entry.CLIVersion, entry.Model, entry.Provider, entry.Presets, entry.Settings = read.CLIVersion, read.Model, read.Provider, read.Presets, read.Settings
	entry.Profiles, entry.Profile, entry.Account = read.Profiles, read.Profile, read.Account
	entry.Models, entry.Efforts, entry.Speeds, entry.Effort, entry.Speed = read.Models, read.Efforts, read.Speeds, read.Effort, read.Speed
	for i := range read.Providers {
		entry.Providers = append(entry.Providers, read.Providers[i].ModelProvider)
	}
	for i := range entry.Models {
		entry.Models[i].Shown = !slices.Contains(chosen.Hidden, entry.Models[i].ID)
	}
	entry.ActiveGlobalModels, entry.GlobalEntries, entry.HideBuiltinModels = chosen.ActiveGlobal, chosen.GlobalEntries, chosen.HideBuiltin
	return entry
}

// showSaved names the provider in use as the list Lithe keeps does, and adds the others of that list.
func (r *providers) showSaved(saved []savedProvider) {
	active, current := r.savedInUse(saved), r.current()
	for i := range r.Providers {
		r.Providers[i].Origin, r.Providers[i].Saved = agents.OriginConfiguration, false
	}
	if current != nil && r.Provider.Name == "" {
		r.Provider.Name = current.Name
	}
	if active != nil {
		for i := range r.Models {
			if r.Models[i].Provider == current.ID {
				r.Models[i].Provider = active.ID
			}
		}
		current.ID, current.Name, current.Saved = active.ID, active.Name, true
		r.Provider.ID, r.Provider.Name = active.ID, active.Name
	}
	for _, provider := range saved {
		if active == nil || provider.ID != active.ID {
			r.Providers = append(r.Providers, reportedProvider{ModelProvider: agents.ModelProvider{
				ID: provider.ID, Name: provider.Name, BaseURL: provider.BaseURL, Protocol: provider.Protocol, Model: provider.Model,
				KeySet: provider.KeySet, Saved: true, Origin: agents.OriginLithe,
			}})
		}
	}
}

func invalidProviderChange(message string, values ...any) error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentProviders.invalidChange", fmt.Sprintf(message, values...))
}

func unsupportedOperation() error {
	return agents.Refuse(coreapi.CodeNotSupported, "agentProviders.unsupportedOperation", "The agent plugin does not declare this change.")
}

func unknownModel() error {
	return agents.Refuse(coreapi.CodeEntryNotFound, "agentProviders.unknownModel", "The agent plugin does not list this model.")
}

func unsupportedCombination() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentProviders.unsupportedCombination", "The model does not take this reasoning effort or speed.")
}

func providerExists() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentProviders.providerExists", "The agent already has a provider with this ID.")
}

func providerEditNotApplied() error {
	return agents.Refuse(coreapi.CodeParseFailed, "agentProviders.editNotApplied", "The agent plugin's edit did not make the change.")
}
