package agentchat

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	// pickerTabFavorites selects the cross-agent Favorites tab in the unified model picker rail.
	pickerTabFavorites = "__favorites__"
	// maxFavoriteModels bounds the number of starred models persisted across sessions.
	maxFavoriteModels = 64
)

// pickerModelItem is one selectable model row in the unified T3-style model picker.
type pickerModelItem struct {
	agent       agents.CatalogAgent
	optionID    string
	value       string
	name        string
	description string
	fallback    bool
}

// agentDraftRestore applies model, effort, speed and permission mode picks chosen on a draft
// conversation once its newly started CLI reports its configOptions, before the queued first
// prompt is sent.
type agentDraftRestore struct {
	restore  *agents.SettingsRestore
	reported bool
	deadline time.Time
	op       Operation
}

func pickerModelKey(agentKey, modelValue string) string {
	return agentKey + "\x00" + modelValue
}

func splitPickerModelKey(key string) (agentKey, modelValue string, ok bool) {
	agentKey, modelValue, ok = strings.Cut(key, "\x00")
	return agentKey, modelValue, ok && agentKey != "" && modelValue != ""
}

// ensureFavoritesLoaded initializes the in-memory favorites set from persisted host settings.
func (a *Chat) ensureFavoritesLoaded() {
	v := &a.agentsView
	if v.favoritesLoaded {
		return
	}
	v.favoritesLoaded = true
	if v.favorites == nil {
		v.favorites = map[string]bool{}
	}
	if a.host == nil {
		return
	}
	for _, key := range a.host.FavoriteModels() {
		if len(v.favorites) >= maxFavoriteModels {
			break
		}
		if _, _, ok := splitPickerModelKey(key); ok {
			v.favorites[key] = true
		}
	}
	if v.lastAgentKey == "" {
		v.lastAgentKey = a.host.LastAgent()
	}
}

func (a *Chat) isFavoriteModel(agentKey, modelValue string) bool {
	if agentKey == "" || modelValue == "" {
		return false
	}
	a.ensureFavoritesLoaded()
	return a.agentsView.favorites[pickerModelKey(agentKey, modelValue)]
}

func (a *Chat) toggleFavoriteModel(agentKey, modelValue string) {
	if agentKey == "" || modelValue == "" {
		return
	}
	a.ensureFavoritesLoaded()
	v := &a.agentsView
	key := pickerModelKey(agentKey, modelValue)
	if v.favorites[key] {
		delete(v.favorites, key)
	} else {
		if len(v.favorites) >= maxFavoriteModels {
			return
		}
		v.favorites[key] = true
	}
	if a.host != nil {
		keys := make([]string, 0, len(v.favorites))
		for k := range v.favorites {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		a.host.SaveFavoriteModels(keys)
	}
	for _, c := range v.conversations {
		c.models.initialized = false
	}
}

func (a *Chat) rememberLastAgent(agentKey string) {
	if agentKey == "" {
		return
	}
	a.agentsView.lastAgentKey = agentKey
	if a.host != nil {
		a.host.SaveLastAgent(agentKey)
	}
}

// runnableAgents returns every catalog agent that can run native conversations, in catalog order.
func (a *Chat) runnableAgents() []agents.CatalogAgent {
	var list []agents.CatalogAgent
	for _, agent := range a.agentsView.catalog {
		if agent.MayRun && agent.HasMode("native") && agent.HasForm("conversation") {
			list = append(list, agent)
		}
	}
	return list
}

// defaultRunnableAgent picks the user's last-used runnable agent, falling back to the first
// runnable agent in catalog order.
func (a *Chat) defaultRunnableAgent() (agents.CatalogAgent, bool) {
	a.ensureFavoritesLoaded()
	runnable := a.runnableAgents()
	if len(runnable) == 0 {
		return agents.CatalogAgent{}, false
	}
	if want := a.agentsView.lastAgentKey; want != "" {
		for _, agent := range runnable {
			if agent.Key() == want {
				return agent, true
			}
		}
	}
	return runnable[0], true
}

// refreshPickerProviders reads static/configured models, efforts and speeds for all agents off
// the window thread so the unified model picker can browse every agent's models without spawning
// CLI processes.
func (a *Chat) refreshPickerProviders(p *Project, force bool) {
	v := &a.agentsView
	if a.agentKernel == nil || p == nil || p.Remote {
		return
	}
	if v.providersLoading || (!force && v.providersLoaded) {
		return
	}
	v.providersLoading = true
	v.providersGen++
	gen := v.providersGen
	kernel := a.agentKernel
	a.within(Operation{}, func(a *Chat) {
		a.background(p, hostCallTimeout, func(ctx context.Context) func(*Chat) {
			view, err := kernel.ReadProviders(ctx)
			return func(a *Chat) {
				v := &a.agentsView
				if gen != v.providersGen {
					return
				}
				v.providersLoading = false
				if err != nil {
					for _, c := range v.conversations {
						c.models.initialized = false
					}
					return
				}
				v.providersLoaded = true
				if v.providerModels == nil {
					v.providerModels = map[string]agents.ProvidersAgent{}
				}
				for _, entry := range view.Agents {
					if entry.Agent != "" {
						v.providerModels[entry.Agent] = entry
					}
					if entry.PluginID != "" && entry.AgentID != "" {
						v.providerModels[entry.PluginID+"/"+entry.AgentID] = entry
					}
				}
				for _, c := range v.conversations {
					c.models.initialized = false
					if c.settingsOpen {
						a.ensurePickerTabModels(p, c)
					}
				}
			}
		})
	})
}

// cacheLiveConfigOptions keeps a copy of the latest configOptions reported by an agent's live
// CLI so switching tabs or starting a draft shows that agent's full model and effort catalog.
func (v *agentsState) cacheLiveConfigOptions(agentKey string, options []agents.ConfigOption) {
	if agentKey == "" || len(options) == 0 {
		return
	}
	if v.liveOptions == nil {
		v.liveOptions = map[string][]agents.ConfigOption{}
	}
	cloned := make([]agents.ConfigOption, len(options))
	for i, opt := range options {
		opt.Options = slices.Clone(opt.Options)
		cloned[i] = opt
	}
	v.liveOptions[agentKey] = cloned
	delete(v.liveModelProbed, agentKey)
	for _, c := range v.conversations {
		c.models.initialized = false
	}
}

// agentHasModels reports whether agentKey currently has at least one selectable model from live
// session configOptions, cached live options, or agentProviders.read.
func (a *Chat) agentHasModels(conversation *Conversation, agentKey string) bool {
	model := agentSettingFrom(a.agentOptionsFor(conversation, agentKey), "model")
	return model != nil && len(model.Options) > 0
}

// pickerTabLoading reports whether the currently viewed picker tab is actively waiting for model
// metadata (either from agentProviders.read or from a live CLI start / initial configOptions).
func (a *Chat) pickerTabLoading(conversation *Conversation, tab string) bool {
	v := &a.agentsView
	if v.providersLoading {
		return true
	}
	if conversation == nil || tab == "" || tab == pickerTabFavorites {
		return false
	}
	if tab != conversation.agent.Key() {
		return false
	}
	if a.agentHasModels(conversation, tab) {
		return false
	}
	if v.isStarting(agentResumeKey(conversation.agent.PluginID, conversation.agent.AgentID, "")) {
		return true
	}
	return conversation.transcript.Live() && len(conversation.transcript.ConfigOptions) == 0 && !conversation.transcript.CanPrompt
}

// ensurePickerTabModels populates the real model list for the picker's active tab when the
// agent does not declare a static model catalog in agentProviders.read (for example ACP or
// built-in dynamic providers). On an untouched conversation it switches/starts the agent in
// place while keeping the picker open so live configOptions stream directly into the list.
func (a *Chat) ensurePickerTabModels(p *Project, conversation *Conversation) {
	if conversation == nil || !conversation.settingsOpen || p == nil || p.Remote || p.SafeMode() || a.agentKernel == nil {
		return
	}
	tab := conversation.models.tab
	if tab == "" {
		tab = conversation.agent.Key()
	}
	if tab == pickerTabFavorites {
		return
	}
	var target agents.CatalogAgent
	found := false
	for _, ag := range a.runnableAgents() {
		if ag.Key() == tab {
			target, found = ag, true
			break
		}
	}
	if !found && conversation.agent.Key() == tab {
		target, found = conversation.agent, true
	}
	if !found {
		return
	}
	if a.agentHasModels(conversation, target.Key()) {
		return
	}
	v := &a.agentsView
	if v.providersLoading {
		return
	}
	if !v.providersLoaded {
		a.refreshPickerProviders(p, false)
		return
	}
	if v.liveModelProbed[target.Key()] {
		return
	}
	if v.isStarting(agentResumeKey(target.PluginID, target.AgentID, "")) {
		return
	}
	if !a.canStartConversation(target) {
		return
	}
	if target.Key() == conversation.agent.Key() {
		if !conversation.draft {
			return
		}
		if v.liveModelProbed == nil {
			v.liveModelProbed = map[string]bool{}
		}
		v.liveModelProbed[target.Key()] = true
		a.startDraftInPlace(p, conversation, false, SurfaceButton)
		conversation.models.initialized = false
		return
	}
	if !conversation.untouched() {
		return
	}
	if v.liveModelProbed == nil {
		v.liveModelProbed = map[string]bool{}
	}
	v.liveModelProbed[target.Key()] = true
	a.switchDraftAgentInPlace(p, conversation, target)
	a.startDraftInPlace(p, conversation, false, SurfaceButton)
	conversation.models.initialized = false
}

// switchDraftAgentInPlace switches an untouched conversation to target on the same page
// (closing any unused previous live session quietly in the background) without closing the
// picker or losing draft text/attachments.
func (a *Chat) switchDraftAgentInPlace(p *Project, conversation *Conversation, target agents.CatalogAgent) {
	oldSession := ""
	if conversation.transcript.Live() {
		oldSession = conversation.transcript.Session
	}
	conversation.agent = target
	conversation.transcript = agents.NewTranscript("", target.PluginID, target.AgentID)
	conversation.draft = true
	conversation.picks = nil
	conversation.rest = nil
	conversation.rested = nil
	conversation.draftRestore = nil
	conversation.draftPicks = nil
	conversation.draftCategories = nil
	conversation.permissionsOpen = false
	// What the previous agent offered for / and $ does not apply to another agent.
	conversation.references = nil
	conversation.models.tab = target.Key()
	conversation.models.initialized = false

	if oldSession != "" && a.agentKernel != nil {
		kernel := a.agentKernel
		a.releaseAgentView(oldSession)
		a.within(Operation{}, func(a *Chat) {
			a.background(nil, agentCallTimeout, func(ctx context.Context) func(*Chat) {
				if err := kernel.Close(ctx, oldSession); err != nil && !agentSessionGone(err) {
					a.backgroundFailedIn(ctx, "agents_close", err)
				}
				return nil
			})
		})
	}
}

// agentOptionsFor returns the known configOptions for agentKey: the conversation's live options
// when it belongs to agentKey, else the cached live options for agentKey, else options built
// from agentProviders.read.
func (a *Chat) agentOptionsFor(conversation *Conversation, agentKey string) []agents.ConfigOption {
	if conversation != nil && conversation.agent.Key() == agentKey && len(conversation.transcript.ConfigOptions) > 0 {
		return conversation.transcript.ConfigOptions
	}
	if cached := a.agentsView.liveOptions[agentKey]; len(cached) > 0 {
		return cached
	}
	pa, ok := a.agentsView.providerModels[agentKey]
	if !ok {
		return nil
	}
	return buildProviderConfigOptions(pa, conversation, agentKey)
}

func buildProviderConfigOptions(pa agents.ProvidersAgent, conversation *Conversation, agentKey string) []agents.ConfigOption {
	var options []agents.ConfigOption

	var listed []agents.ListedModel
	if !pa.HideBuiltinModels {
		for _, m := range pa.Models {
			if m.Shown {
				listed = append(listed, m)
			}
		}
		if len(listed) == 0 {
			listed = pa.Models
		}
	}
	var modelValues []agents.ConfigValue
	seen := map[string]bool{}
	for _, m := range listed {
		if m.ID == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		modelValues = append(modelValues, agents.ConfigValue{
			Value:       m.ID,
			Name:        cmp.Or(m.Name, m.ID),
			Description: m.Description,
		})
	}
	for _, globalID := range pa.ActiveGlobalModels {
		if globalID == "" || seen[globalID] {
			continue
		}
		seen[globalID] = true
		name := globalID
		if _, short, ok := strings.Cut(globalID, "/"); ok && short != "" {
			name = short
		}
		modelValues = append(modelValues, agents.ConfigValue{
			Value: globalID,
			Name:  name,
		})
	}
	currentModel := ""
	if pa.Model != nil {
		currentModel = pa.Model.ID
	}
	if currentModel == "" && len(modelValues) > 0 {
		currentModel = modelValues[0].Value
	}
	if len(modelValues) > 0 {
		options = append(options, agents.ConfigOption{
			ID:           "model",
			Name:         "Model",
			Category:     "model",
			CurrentValue: currentModel,
			Options:      modelValues,
		})
	}

	// Determine the model currently selected (for model-specific effort/speed filtering).
	activeModelID := currentModel
	if conversation != nil && conversation.agent.Key() == agentKey {
		if picked := conversation.draftPickValue("model", "model"); picked != "" {
			activeModelID = picked
		}
	}
	var activeListed *agents.ListedModel
	for i := range pa.Models {
		if pa.Models[i].ID == activeModelID {
			activeListed = &pa.Models[i]
			break
		}
	}

	if effortValues := filterProviderModelOptions(pa.Efforts, activeListed, true); len(effortValues) > 0 {
		currentEffort := ""
		if pa.Effort != nil {
			currentEffort = pa.Effort.ID
		}
		if activeListed != nil && activeListed.DefaultEffort != "" && (currentEffort == "" || !hasConfigValue(effortValues, currentEffort)) {
			currentEffort = activeListed.DefaultEffort
		}
		if currentEffort == "" || !hasConfigValue(effortValues, currentEffort) {
			currentEffort = effortValues[0].Value
		}
		options = append(options, agents.ConfigOption{
			ID:           "thoughtLevel",
			Name:         "Effort",
			Category:     "thoughtLevel",
			CurrentValue: currentEffort,
			Options:      effortValues,
		})
	}

	if speedValues := filterProviderModelOptions(pa.Speeds, activeListed, false); len(speedValues) > 0 {
		currentSpeed := ""
		if pa.Speed != nil {
			currentSpeed = pa.Speed.ID
		}
		if activeListed != nil && activeListed.DefaultSpeed != "" && (currentSpeed == "" || !hasConfigValue(speedValues, currentSpeed)) {
			currentSpeed = activeListed.DefaultSpeed
		}
		if currentSpeed == "" || !hasConfigValue(speedValues, currentSpeed) {
			currentSpeed = speedValues[0].Value
		}
		options = append(options, agents.ConfigOption{
			ID:           "speed",
			Name:         "Speed",
			Category:     "speed",
			CurrentValue: currentSpeed,
			Options:      speedValues,
		})
	}

	return options
}

func filterProviderModelOptions(all []agents.ModelOption, model *agents.ListedModel, isEffort bool) []agents.ConfigValue {
	if len(all) == 0 {
		return nil
	}
	var allowed []string
	if model != nil {
		if isEffort {
			allowed = model.Efforts
		} else {
			allowed = model.Speeds
		}
	}
	var out []agents.ConfigValue
	for _, opt := range all {
		if opt.ID == "" {
			continue
		}
		if len(allowed) > 0 && !slices.Contains(allowed, opt.ID) {
			continue
		}
		out = append(out, agents.ConfigValue{
			Value: opt.ID,
			Name:  cmp.Or(opt.Name, opt.ID),
		})
	}
	return out
}

func hasConfigValue(values []agents.ConfigValue, target string) bool {
	return slices.ContainsFunc(values, func(v agents.ConfigValue) bool { return v.Value == target })
}

// agentSettingFrom finds a ConfigOption by category ("model", "thoughtLevel", "mode", "speed").
func agentSettingFrom(options []agents.ConfigOption, category string) *agents.ConfigOption {
	for i := range options {
		if options[i].Category == category {
			return &options[i]
		}
	}
	if category == "speed" {
		for i := range options {
			if options[i].ID == "speed" || options[i].ID == "serviceTier" || options[i].ID == "fastMode" {
				return &options[i]
			}
		}
	}
	return nil
}

// draftPickValue returns the value picked on a draft conversation for optionID or category.
func (conversation *Conversation) draftPickValue(category, optionID string) string {
	if conversation == nil {
		return ""
	}
	if optionID != "" {
		if v, ok := conversation.draftPicks[optionID]; ok {
			return v
		}
	}
	if category != "" {
		if v, ok := conversation.draftCategories[category]; ok {
			return v
		}
	}
	return ""
}

// setDraftPick records a setting choice on a draft conversation.
func (conversation *Conversation) setDraftPick(category, optionID, value string) {
	if conversation.draftPicks == nil {
		conversation.draftPicks = map[string]string{}
	}
	if conversation.draftCategories == nil {
		conversation.draftCategories = map[string]string{}
	}
	if optionID != "" {
		conversation.draftPicks[optionID] = value
	}
	if category != "" {
		conversation.draftCategories[category] = value
	}
}

// shownOptionValue returns the effective value of setting on conversation, honoring draft picks,
// resting restores, in-flight picks, and the option's reported current value.
func (conversation *Conversation) shownOptionValue(setting *agents.ConfigOption) string {
	if setting == nil {
		return ""
	}
	if conversation != nil && conversation.draft {
		if v := conversation.draftPickValue(setting.Category, setting.ID); v != "" {
			return v
		}
	}
	if conversation != nil {
		return conversation.shownValue(setting)
	}
	return setting.CurrentValue
}

func (conversation *Conversation) shownOptionIndex(setting *agents.ConfigOption) int {
	if setting == nil {
		return -1
	}
	value := conversation.shownOptionValue(setting)
	return slices.IndexFunc(setting.Options, func(option agents.ConfigValue) bool { return option.Value == value })
}

func (conversation *Conversation) shownOptionName(setting *agents.ConfigOption) string {
	if setting == nil {
		return ""
	}
	if at := conversation.shownOptionIndex(setting); at >= 0 {
		return agentValueName(setting.Options[at])
	}
	return conversation.shownOptionValue(setting)
}

// defaultModeOption returns a fallback permissions ConfigOption on a draft when the agent has
// not reported its own mode options yet, so the T3 Permissions footer is always consistent.
func (a *Chat) defaultDraftModeOption(lang i18n.Language) agents.ConfigOption {
	current := a.host.StartPermissions()
	if current == "" {
		current = agents.AccessAsk
	}
	return agents.ConfigOption{
		ID:           "mode",
		Name:         i18n.Shared(lang, "desktop.agents.picker.permissions"),
		Category:     "mode",
		CurrentValue: current,
		Options: []agents.ConfigValue{
			{
				Value:       agents.AccessAsk,
				Name:        i18n.Shared(lang, "desktop.agents.settings.permissionsAgent"),
				Description: i18n.Shared(lang, "desktop.agents.picker.permissionAskDesc"),
				Access:      agents.AccessAsk,
			},
			{
				Value:       agents.AccessAuto,
				Name:        i18n.Shared(lang, "desktop.agents.settings.permissionsAuto"),
				Description: i18n.Shared(lang, "desktop.agents.picker.permissionAutoDesc"),
				Access:      agents.AccessAuto,
			},
			{
				Value:       agents.AccessFull,
				Name:        i18n.Shared(lang, "desktop.agents.settings.permissionsFull"),
				Description: i18n.Shared(lang, "desktop.agents.picker.permissionFullDesc"),
				Access:      agents.AccessFull,
			},
		},
	}
}

// activePickerOptions resolves the conversation's current agent's options (model, effort, mode,
// speed, and any remaining options), seamlessly handling both live and draft conversations.
func (a *Chat) activePickerOptions(conversation *Conversation) (model, effort, mode, speed *agents.ConfigOption, extras []agents.ConfigOption) {
	if conversation == nil {
		return nil, nil, nil, nil, nil
	}
	options := a.agentOptionsFor(conversation, conversation.agent.Key())
	model = agentSettingFrom(options, "model")
	effort = agentSettingFrom(options, "thoughtLevel")
	mode = agentSettingFrom(options, "mode")
	speed = agentSettingFrom(options, "speed")
	if effort != nil && len(effort.Options) < 2 {
		effort = nil
	}
	if speed != nil && len(speed.Options) < 2 {
		speed = nil
	}
	for i := range options {
		opt := &options[i]
		if opt == model || opt == effort || opt == mode || opt == speed {
			continue
		}
		if len(opt.Options) > 0 {
			extras = append(extras, *opt)
		}
	}
	return model, effort, mode, speed, extras
}

// hasPickableFavorites reports whether at least one favorite belongs to an eligible agent.
func (a *Chat) hasPickableFavorites(conversation *Conversation) bool {
	a.ensureFavoritesLoaded()
	if len(a.agentsView.favorites) == 0 {
		return false
	}
	locked := conversation != nil && !conversation.untouched()
	for _, agent := range a.runnableAgents() {
		if locked && agent.Key() != conversation.agent.Key() {
			continue
		}
		opts := a.agentOptionsFor(conversation, agent.Key())
		model := agentSettingFrom(opts, "model")
		if model == nil {
			continue
		}
		for _, opt := range model.Options {
			if a.isFavoriteModel(agent.Key(), opt.Value) {
				return true
			}
		}
	}
	return false
}

// pickerItemsForTab builds the visible model rows for the given rail tab and search query.
func (a *Chat) pickerItemsForTab(conversation *Conversation, tab, query string) []pickerModelItem {
	a.ensureFavoritesLoaded()
	lang := a.language()
	locked := conversation != nil && !conversation.untouched()
	needle := strings.TrimSpace(query)
	searching := needle != ""

	runnable := a.runnableAgents()
	if len(runnable) == 0 && conversation != nil {
		runnable = []agents.CatalogAgent{conversation.agent}
	}

	var agentsToScan []agents.CatalogAgent
	switch {
	case searching:
		if locked {
			agentsToScan = []agents.CatalogAgent{conversation.agent}
		} else {
			agentsToScan = runnable
		}
	case tab == pickerTabFavorites:
		if locked {
			agentsToScan = []agents.CatalogAgent{conversation.agent}
		} else {
			agentsToScan = runnable
		}
	default:
		for _, ag := range runnable {
			if ag.Key() == tab {
				agentsToScan = []agents.CatalogAgent{ag}
				break
			}
		}
		if len(agentsToScan) == 0 && conversation != nil {
			agentsToScan = []agents.CatalogAgent{conversation.agent}
		}
	}

	var items []pickerModelItem
	for _, agent := range agentsToScan {
		opts := a.agentOptionsFor(conversation, agent.Key())
		model := agentSettingFrom(opts, "model")
		if model != nil && len(model.Options) > 0 {
			for _, value := range model.Options {
				if !searching && tab == pickerTabFavorites && !a.isFavoriteModel(agent.Key(), value.Value) {
					continue
				}
				items = append(items, pickerModelItem{
					agent:       agent,
					optionID:    model.ID,
					value:       value.Value,
					name:        agentValueName(value),
					description: value.Description,
				})
			}
			continue
		}
		if !searching && tab == pickerTabFavorites {
			continue
		}
		if !searching && a.pickerTabLoading(conversation, agent.Key()) {
			continue
		}
		items = append(items, pickerModelItem{
			agent:    agent,
			name:     i18n.SharedFormat(lang, "desktop.agents.picker.agentDefault", map[string]string{"agent": agent.DisplayName}),
			fallback: true,
		})
	}

	if searching {
		haystacks := make([]string, len(items))
		for i, item := range items {
			haystacks[i] = item.name + " " + item.value + " " + item.agent.DisplayName + " " + item.description
		}
		matched := searchNames(needle, haystacks)
		var favs, rest []pickerModelItem
		for _, idx := range matched {
			item := items[idx]
			if !item.fallback && a.isFavoriteModel(item.agent.Key(), item.value) {
				favs = append(favs, item)
			} else {
				rest = append(rest, item)
			}
		}
		return append(favs, rest...)
	}

	if tab != pickerTabFavorites {
		var favs, rest []pickerModelItem
		for _, item := range items {
			if !item.fallback && a.isFavoriteModel(item.agent.Key(), item.value) {
				favs = append(favs, item)
			} else {
				rest = append(rest, item)
			}
		}
		return append(favs, rest...)
	}
	return items
}

// newDraftConversation creates an instant, unified single-page draft conversation with no CLI
// process started yet, so all agents share one page and can be switched freely in the T3 picker.
func (a *Chat) newDraftConversation(p *Project, inEditor bool) *Conversation {
	agent, ok := a.defaultRunnableAgent()
	if !ok {
		return nil
	}
	v := &a.agentsView
	// Reuse an existing empty untouched sidebar draft instead of stacking duplicates.
	if !inEditor {
		if existing := a.SidebarConversation(); existing != nil && existing.draft && existing.prompt == "" && len(existing.attachments) == 0 {
			v.tab = agentsTabChat
			a.selectConversation(existing)
			return existing
		}
	}
	conversation := &Conversation{
		agent:      agent,
		transcript: agents.NewTranscript("", agent.PluginID, agent.AgentID),
		draft:      true,
		usedAt:     a.now(),
	}
	v.conversations = append(v.conversations, conversation)
	a.trimConversations(p, conversation)
	if !inEditor {
		a.selectConversation(conversation)
		v.tab = agentsTabChat
	} else {
		a.openAgentTab(p, conversation)
	}
	a.refreshPickerProviders(p, false)
	return conversation
}

// ensureInitialDraft opens a unified draft page in the sidebar automatically when the user
// enters an empty Agents panel with runnable agents available, avoiding a separate launcher step.
func (a *Chat) ensureInitialDraft(p *Project) *Conversation {
	if p == nil || p.Remote || a.agentKernel == nil {
		return nil
	}
	if len(a.agentsView.conversations) > 0 || len(a.agentsView.starts) > 0 {
		return nil
	}
	return a.newDraftConversation(p, false)
}

// setConversationOption sets a config option on either a draft or live conversation.
func (a *Chat) setConversationOption(p *Project, conversation *Conversation, setting *agents.ConfigOption, value string) {
	if conversation == nil || setting == nil {
		return
	}
	if conversation.draft {
		conversation.setDraftPick(setting.Category, setting.ID, value)
		switch setting.Category {
		case "model":
			conversation.transcript.Model = value
		case "thoughtLevel":
			conversation.transcript.Effort = value
		}
		return
	}
	a.setAgentOption(p, conversation, setting.ID, value)
}

// pickAgentModel selects a model from the unified picker. On an untouched conversation, picking a
// model from another agent switches this same conversation in-place (keeping its tab/sidebar
// slot, draft text, attachments and open picker) instead of creating a new window or tab.
func (a *Chat) pickAgentModel(p *Project, conversation *Conversation, item pickerModelItem, closeAfter bool) {
	if conversation == nil {
		return
	}
	sameAgent := item.agent.Key() == conversation.agent.Key()
	if !sameAgent && !conversation.untouched() {
		return
	}
	a.rememberLastAgent(item.agent.Key())

	if sameAgent {
		if !item.fallback {
			if conversation.draft {
				conversation.setDraftPick("model", cmp.Or(item.optionID, "model"), item.value)
				conversation.transcript.Model = item.value
			} else {
				a.setAgentOption(p, conversation, cmp.Or(item.optionID, "model"), item.value)
			}
		} else if conversation.draft && p != nil && !p.Remote && !p.SafeMode() && a.canStartConversation(item.agent) {
			delete(a.agentsView.liveModelProbed, item.agent.Key())
			a.startDraftInPlace(p, conversation, false, SurfaceButton)
			conversation.models.initialized = false
		}
		if closeAfter {
			conversation.settingsOpen = false
			conversation.permissionsOpen = false
		}
		return
	}

	// Switch agent in-place on the SAME conversation (no new window or tab).
	a.switchDraftAgentInPlace(p, conversation, item.agent)
	if !item.fallback {
		conversation.setDraftPick("model", cmp.Or(item.optionID, "model"), item.value)
		conversation.transcript.Model = item.value
	}
	if closeAfter {
		conversation.settingsOpen = false
	}

	// If the chosen agent has no static or cached model catalog yet, start its CLI in-place so
	// its live configOptions populate directly into this conversation and picker.
	if item.fallback && p != nil && !p.Remote && !p.SafeMode() && a.canStartConversation(item.agent) {
		delete(a.agentsView.liveModelProbed, item.agent.Key())
		a.startDraftInPlace(p, conversation, false, SurfaceButton)
	}
}

// buildDraftRestore converts the user's draft setting picks into a SettingsRestore plan to apply
// once the newly started CLI reports its configOptions.
func (conversation *Conversation) buildDraftRestore(options []agents.ConfigOption) *agents.SettingsRestore {
	restore := &agents.SettingsRestore{}
	order := []string{"model", "thoughtLevel", "speed", "mode"}
	added := map[string]bool{}
	add := func(id, name, value string) {
		if id == "" || value == "" || added[id] {
			return
		}
		added[id] = true
		restore.Want(id, cmp.Or(name, id), value)
	}
	for _, cat := range order {
		opt := agentSettingFrom(options, cat)
		if opt != nil {
			if value := conversation.draftPickValue(cat, opt.ID); value != "" {
				add(opt.ID, opt.Name, value)
			}
		} else if value := conversation.draftPickValue(cat, ""); value != "" {
			// Fallback ID matches standard category ID when no catalog snapshot existed yet.
			add(cat, cat, value)
		}
	}
	for id, value := range conversation.draftPicks {
		if !added[id] && value != "" {
			name := id
			for _, opt := range options {
				if opt.ID == id && opt.Name != "" {
					name = opt.Name
					break
				}
			}
			add(id, name, value)
		}
	}
	return restore
}

// draftStartPermissions returns the StartRequest.Permissions value for a draft conversation,
// honoring any permission mode explicitly picked on the draft.
func (a *Chat) draftStartPermissions(conversation *Conversation) string {
	if conversation != nil {
		if picked := conversation.draftPickValue("mode", "mode"); picked != "" {
			if opt := agentSettingFrom(a.agentOptionsFor(conversation, conversation.agent.Key()), "mode"); opt != nil {
				for _, v := range opt.Options {
					if v.Value == picked {
						switch v.Access {
						case agents.AccessAuto:
							return agents.StartAuto
						case agents.AccessFull:
							return agents.StartFull
						case agents.AccessAsk, agents.AccessEdit, agents.AccessPlan, agents.AccessDeny:
							return ""
						}
					}
				}
			}
			switch picked {
			case agents.AccessAuto:
				return agents.StartAuto
			case agents.AccessFull:
				return agents.StartFull
			case agents.AccessAsk:
				return ""
			}
		}
	}
	return a.host.StartPermissions()
}

// startDraftInPlace starts the CLI for a unified draft conversation in-place (keeping its exact
// Conversation slot, tab/sidebar location, prompt draft and attachments). When sendAfter is true,
// the prompt is sent once the CLI is ready and any picked settings have been applied.
func (a *Chat) startDraftInPlace(p *Project, conversation *Conversation, sendAfter bool, surface Surface) {
	if conversation == nil || !conversation.draft || conversation.continuing {
		return
	}
	agent := conversation.agent
	if a.refuseAgent(p, "agents_start", func() { a.startDraftInPlace(p, conversation, sendAfter, surface) }) {
		return
	}
	if !a.canStartSession(agent, "") {
		a.operationRejected("agents_start", "agent_unavailable")
		return
	}
	a.performed("agents.start", surface)
	op := a.host.Operation()
	restore := conversation.buildDraftRestore(a.agentOptionsFor(conversation, agent.Key()))
	permissions := a.draftStartPermissions(conversation)
	conversation.continuing = sendAfter
	conversation.sendWhenReady = sendAfter
	if sendAfter {
		conversation.sentAt = a.now()
	}
	kernel, service, root := a.agentKernel, a.host.Backends(), p.Root
	base := append(loginenv.Environ(), a.host.TerminalEnvironment()...)
	key := agentResumeKey(agent.PluginID, agent.AgentID, "")
	v := &a.agentsView
	v.beginStart(key, true)
	a.background(p, agentStartTimeout, func(ctx context.Context) func(*Chat) {
		session, probe, path, err := a.startAgentSessionWithPermissions(ctx, kernel, service, agent, root, "", "", false, permissions, base)
		var transfer func() bool
		if err == nil {
			transfer = context.AfterFunc(p.Context, func() { a.closeUnclaimedAgentSession(kernel, session) })
		}
		return func(a *Chat) {
			if transfer != nil && !transfer() {
				return
			}
			v := &a.agentsView
			v.endStart(key)
			if err != nil {
				conversation.continuing = false
				conversation.sendWhenReady = false
				conversation.sentAt = time.Time{}
				conversation.models.initialized = false
				if errors.Is(err, context.Canceled) {
					return
				}
				a.operationFailed("agents_start", err)
				if ToolMissing(err) {
					a.notifyAgentToolMissing(agent)
					return
				}
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.startFailed", map[string]string{"agent": agent.DisplayName, "reason": a.agentFailure(err)}))
				return
			}
			// If the user closed the conversation or switched to another agent while starting,
			// release the now-unwanted session quietly.
			if !slices.Contains(v.conversations, conversation) || conversation.agent.Key() != agent.Key() || !conversation.draft {
				a.closeUnclaimedAgentSession(kernel, session)
				return
			}
			conversation.draft = false
			conversation.transcript = agents.NewTranscript(session, agent.PluginID, agent.AgentID)
			conversation.seen = probe
			conversation.cliPath = path
			conversation.recordTicket = 1
			conversation.usedAt = a.now()
			conversation.draftPicks = nil
			conversation.draftCategories = nil
			conversation.models.initialized = false
			if !restore.Empty() {
				conversation.draftRestore = &agentDraftRestore{
					restore:  restore,
					deadline: a.now().Add(agentRestoreTimeout),
					op:       op,
				}
			} else {
				conversation.continuing = false
			}
			a.takePendingAgentContext(conversation)
			v.readFrom(probe)
			a.pumpAgentEvents(p)
		}
	})
}

// advanceDraftRestore applies queued draft settings one at a time after the newly started CLI
// reports configOptions, then clears draftRestore so SendReady can send the prompt.
func (a *Chat) advanceDraftRestore(p *Project, conversation *Conversation) {
	dr := conversation.draftRestore
	if dr == nil || p == nil {
		return
	}
	if !conversation.transcript.Live() {
		conversation.draftRestore = nil
		conversation.continuing = false
		conversation.sendWhenReady = false
		return
	}
	if !a.now().Before(dr.deadline) {
		conversation.draftRestore = nil
		conversation.continuing = false
		return
	}
	if !dr.reported && len(conversation.transcript.ConfigOptions) == 0 {
		return
	}
	setting, value, ok := dr.restore.Next(conversation.transcript.ConfigOptions)
	if !ok {
		if conversation.transcript.CanPrompt || len(conversation.transcript.ConfigOptions) > 0 {
			conversation.draftRestore = nil
			conversation.continuing = false
		}
		return
	}
	dr.reported = false
	kernel, session := a.agentKernel, conversation.transcript.Session
	a.within(dr.op, func(a *Chat) {
		a.background(p, agentCallTimeout, func(ctx context.Context) func(*Chat) {
			err := kernel.SetConfigOption(ctx, session, setting, value)
			return func(a *Chat) {
				if err == nil || conversation.draftRestore != dr || errors.Is(err, context.Canceled) {
					return
				}
				a.operationFailed("agents_setting", err)
				dr.reported = true
			}
		})
	})
}
