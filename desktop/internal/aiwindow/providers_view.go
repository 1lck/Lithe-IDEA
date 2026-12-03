package aiwindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The heights of the Providers page's rows: a current value's, a provider's at least, a model's
// under a provider and a profile's.
const (
	valueRowHeight    = 40
	providerRowHeight = 58
	modelRowHeight    = 36
	profileRowHeight  = 34
	// valueLabelWidth is the width of the names of the current values, so that the values line up.
	valueLabelWidth = 72
)

// providersPage shows, one agent after the other, the model, the provider and the profile its
// CLI uses and where each comes from, the providers it configures with the requests of the last
// 30 days that went to each, and its profiles; the requests that went to a provider no agent
// configures follow. Each change the plugin declares is a button; Core checks it, writes the
// agent's file and the page reads it back.
func (w *window) providersPage(c ui.C) {
	m := w.model
	p := &m.providers
	w.intro(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.intro"))
	if p.err != "" {
		w.errorBanner(c.Part("error"), p.err, func() { m.loadProviders(true) })
	}
	if p.notice != "" {
		w.noticeBanner(c.Part("notice"), p.notice, func() { p.notice = "" })
	}
	if !p.answered {
		if p.loading {
			w.skeleton(c, 3, providerRowHeight)
		}
		return
	}
	if len(p.view.Agents) == 0 {
		w.empty(c.Part("none"), i18n.Shared(w.lang, "desktop.aiWindow.providers.none"),
			i18n.Shared(w.lang, "desktop.aiWindow.providers.noneText"), nil)
	}
	for _, agent := range p.view.Agents {
		ui.Column(c.Key(agent.Agent)).FillWidth().Gap(8).Children(func() { w.providersAgent(c, agent) })
	}
	w.unmatchedProviders(c.Part("unmatched"))
	w.undeclaredAgents(c)
}

// providersAgent is one agent's part of the Providers page: its head, then what its plugin
// reported, or why there is nothing.
func (w *window) providersAgent(c ui.C, agent agents.ProvidersAgent) {
	m := w.model
	ready := agent.MayConfigure && agent.ReadError == ""
	w.providersHead(c.Part("head"), agent, ready)
	switch {
	case !agent.MayConfigure:
		w.empty(c.Part("notGranted"), i18n.Shared(w.lang, "desktop.aiWindow.providers.notGranted"),
			i18n.Shared(w.lang, "desktop.aiWindow.providers.notGrantedText"), nil)
	case agent.ReadError != "":
		w.errorBanner(c.Part("readError"), agent.ReadError, m.readProviders)
	default:
		w.card(c.Part("current")).Children(func() {
			if w.backupLine(c.Part("backup"), agent.Agent, m.backupOf(agent.Agent), 14) {
				w.rule(c.Part("r0"))
			}
			w.currentValues(c, agent)
		})
		w.providerList(c, agent)
	}
}

// backupLine says Lithe changed the files of the agent of key, as backup says Core keeps them: the
// configuration of its providers, its instruction file, its MCP servers and its hooks. It says
// since when, and whether a file changed again since; its button puts the files from before back.
// It shows nothing when backup is nil, and says whether it showed the line. padX is the room on
// either side: a card's on the Providers page, none in a row of the Agents page.
func (w *window) backupLine(c ui.C, key string, backup *agents.ConfigBackup, padX float32) bool {
	if backup == nil {
		return false
	}
	p := &w.pal
	busy := w.model.providers.busy(restoreItem(key))
	ui.Row(c).FillWidth().MinHeight(30).PadX(padX).Gap(8).Items(ui.Center).Children(func() {
		ui.Icon(c, icons.History).Size(14, 14).Color(p.muted).Shrink(0)
		text := i18n.Shared(w.lang, "desktop.aiWindow.providers.backup")
		if backup.SavedAtMs > 0 {
			text = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.backupAt", map[string]string{"time": w.clock(backup.SavedAtMs)})
		}
		ui.Text(c, text).FontSize(12).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(c), text).Tooltip(text)
		if backup.ModifiedSince {
			w.tag(c.Part("modified"), i18n.Shared(w.lang, "desktop.aiWindow.providers.modifiedSince"), tagWarn)
		}
		ui.Spacer(c)
		if w.textButton(c.Part("restore"), i18n.Shared(w.lang, "desktop.aiWindow.providers.restore"), icons.RotateCcw, buttonGhost, busy) {
			c.After(func() { w.model.askRestoreConfiguration(key) })
		}
	})
	return true
}

// providersHead is the line over an agent: its icon and name, its CLI version, the account it
// is signed in with and, when its plugin can add one, the button that adds a provider.
func (w *window) providersHead(c ui.C, agent agents.ProvidersAgent, ready bool) {
	p := &w.pal
	ui.Row(c).FillWidth().Height(34).Shrink(0).PadTop(8).Gap(8).Items(ui.Center).Children(func() {
		w.agentIcon(c, agent.Agent, 16)
		ui.Text(c, w.model.agentName(agent.Agent)).FontSize(13).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
		if agent.CLIVersion != "" {
			w.codeTag(c.Part("cli"), agent.CLIVersion, tagFaint)
		}
		if agent.Account != nil && agent.Account.Label != "" {
			ui.Row(c.Part("account")).Gap(4).Shrink(1).MinWidth(0).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.User).Size(12, 12).Color(p.faint).Shrink(0)
				ui.Text(c, agent.Account.Label).FontSize(11.5).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
			})
		}
		ui.Spacer(c)
		if ready && agent.Supports(agents.ProviderOpAdd) {
			if w.textButton(c.Part("add"), i18n.Shared(w.lang, "desktop.aiWindow.providers.add"), icons.Plus, buttonAction, false) {
				key := agent.Agent
				c.After(func() { w.model.openProvider(key, "") })
			}
		}
	})
}

// currentValues are the rows of the model, the provider and the profile the agent's CLI uses,
// each with where it comes from and, when the plugin can set it, the button that changes it, then
// the agent's profiles.
func (w *window) currentValues(c ui.C, agent agents.ProvidersAgent) {
	var model, provider, profile string
	var modelSource, providerSource, profileSource *agents.ValueSource
	if agent.Model != nil {
		model, modelSource = agent.Model.ID, agent.Model.Source
	}
	if agent.Provider != nil {
		provider, providerSource = providerName(*agent.Provider), agent.Provider.Source
	}
	if agent.Profile != nil {
		profile, profileSource = agent.Profile.Name, agent.Profile.Source
	}
	w.valueRow(c.Part("model"), agent, agents.ProviderOpSetModel, i18n.Shared(w.lang, "desktop.aiWindow.providers.model"), model, modelSource)
	w.rule(c.Part("r1"))
	w.valueRow(c.Part("provider"), agent, agents.ProviderOpSetCurrent, i18n.Shared(w.lang, "desktop.aiWindow.providers.provider"), provider, providerSource)
	if agent.Profile == nil && len(agent.Profiles) == 0 {
		return
	}
	w.rule(c.Part("r2"))
	w.valueRow(c.Part("profile"), agent, agents.ProviderOpSetProfile, i18n.Shared(w.lang, "desktop.aiWindow.providers.profile"), profile, profileSource)
	for i, item := range agent.Profiles {
		w.profileRow(c.KeyInt(i), item, profile == item.Name)
	}
}

// valueRow is a current value: its name, the value, where it comes from, and the button that
// changes it when the plugin declares op. A value an environment variable sets has no button: a
// change of the file would not reach the CLI.
func (w *window) valueRow(c ui.C, agent agents.ProvidersAgent, op, label, value string, source *agents.ValueSource) {
	p := &w.pal
	overridden := source != nil && source.Layer == agents.LayerEnvironment
	busy := w.model.providers.busy(agent.Agent + "\x00" + op)
	ui.Row(c).FillWidth().Height(valueRowHeight).PadX(14).Gap(10).Items(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).Color(p.muted).Width(valueLabelWidth).Shrink(0)
		if value == "" {
			ui.Text(c, "—").FontSize(12.5).Color(p.faint).Shrink(0)
		} else {
			ui.Text(c, value).Mono().FontSize(12.5).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(c), value).Tooltip(value)
		}
		if text := w.sourceText(source); text != "" {
			w.sourceNote(c.Part("source"), text, source)
		}
		ui.Spacer(c)
		if !agent.Supports(op) {
			return
		}
		if overridden {
			ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.overridden")).FontSize(11.5).Color(p.amber).Shrink(0)
			w.infoButton(c.Part("why"), i18n.Shared(w.lang, "desktop.aiWindow.providers.overriddenHelp"))
			return
		}
		if w.textButton(c.Part("change"), i18n.Shared(w.lang, "desktop.aiWindow.providers.change"), gfx.Icon{}, buttonGhost, busy) {
			key := agent.Agent
			c.After(func() { w.model.openValue(key, op) })
		}
	})
}

// sourceNote is where a value comes from in words, with the file it is in, home shown as "~", in
// its tooltip.
func (w *window) sourceNote(c ui.C, text string, source *agents.ValueSource) {
	tip := text
	if source.Path != "" {
		tip = w.homePath(source.Path)
	}
	ui.Text(c, text).FontSize(11.5).Color(w.pal.faint).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(c), text).Tooltip(tip)
}

// sourceText says where a configured value comes from: the user's configuration, a profile, the
// CLI's default or an environment variable. Empty when the plugin did not say, or named a layer
// the window has no words for.
func (w *window) sourceText(source *agents.ValueSource) string {
	if source == nil {
		return ""
	}
	switch source.Layer {
	case agents.LayerUser:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.source.user")
	case agents.LayerProfile:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.source.profile", map[string]string{"name": source.Profile})
	case agents.LayerDefault:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.source.default")
	case agents.LayerEnvironment:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.source.environment", map[string]string{"name": source.Variable})
	}
	return ""
}

// profileRow is a profile of the agent: its name, the model and the provider it sets, and whether
// the CLI uses it.
func (w *window) profileRow(c ui.C, profile agents.ProviderProfile, current bool) {
	p := &w.pal
	ui.Row(c).FillWidth().Height(profileRowHeight).PadSides(0, 14, 0, 14+valueLabelWidth+10).Gap(8).Items(ui.Center).Children(func() {
		ui.Icon(c, icons.Layers).Size(12, 12).Color(p.faint).Shrink(0)
		ui.Text(c, profile.Name).Mono().FontSize(12).Color(p.fg2).Shrink(0)
		if current {
			w.tag(c.Part("current"), i18n.Shared(w.lang, "desktop.aiWindow.providers.current"), tagAccent)
		}
		var parts []string
		for _, part := range []string{profile.Model, profile.Provider} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		if len(parts) > 0 {
			ui.Text(c, strings.Join(parts, " · ")).Mono().FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
		}
	})
}

// providerList is the agent's providers, each with the requests that went to it.
func (w *window) providerList(c ui.C, agent agents.ProvidersAgent) {
	if agent.KeptByLithe() {
		w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.keptByLithe"))
	}
	if len(agent.Providers) == 0 {
		w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.noProviders"))
		return
	}
	current := ""
	if agent.Provider != nil {
		current = agent.Provider.ID
	}
	w.card(c.Part("providers")).Children(func() {
		for i, provider := range agent.Providers {
			if i > 0 {
				w.rule(c.KeyInt(i))
			}
			ui.Column(c.Key(provider.ID)).FillWidth().Children(func() {
				w.providerRow(c, agent, provider, provider.ID == current)
			})
		}
	})
}

// providerRow is a provider of the agent: its name and state, its endpoint, protocol, key variable
// and header names, the file it is in, the requests of the last 30 days that went to it and the
// changes the plugin declares for it. A provider built into the CLI is never changed.
func (w *window) providerRow(c ui.C, agent agents.ProvidersAgent, provider agents.ModelProvider, current bool) {
	pal := &w.pal
	m := w.model
	p := &m.providers
	item := providerItem(agent.Agent, provider.ID)
	busy := p.busy(item)
	usage, used := p.usageOf(agent.Agent, provider)
	key := usageKey(agent.Agent, provider.ID)
	open := used && p.open[key]
	ui.Row(c.Part("row")).FillWidth().MinHeight(providerRowHeight).PadSides(10, 14, 10, 14).Gap(12).Items(ui.Start).Children(func() {
		ui.Row(c).Size(30, 30).Shrink(0).Radius(8).Background(pal.pill).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, icons.Cpu).Size(15, 15).Color(pal.muted)
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				name := provider.Name
				if name == "" {
					name = provider.ID
				}
				ui.Text(c, name).FontSize(13.5).Weight(gfx.WeightSemibold).Color(pal.fg).Ellipsis().Shrink(1).MinWidth(0)
				if name != provider.ID {
					ui.Text(c, provider.ID).Mono().FontSize(11).Color(pal.faint).Ellipsis().Shrink(1).MinWidth(0)
				}
				if current {
					w.tag(c.Part("current"), i18n.Shared(w.lang, "desktop.aiWindow.providers.current"), tagAccent)
				}
				if provider.BuiltIn {
					w.tag(c.Part("builtIn"), i18n.Shared(w.lang, "desktop.aiWindow.providers.builtIn"), tagPlain)
				}
				if provider.Enabled != nil && !*provider.Enabled {
					w.tag(c.Part("off"), i18n.Shared(w.lang, "desktop.aiWindow.providers.disabled"), tagFaint)
				}
				if provider.Origin == agents.OriginLithe {
					w.tag(c.Part("savedOnly"), i18n.Shared(w.lang, "desktop.aiWindow.providers.savedOnly"), tagFaint)
					w.infoButton(c.Part("savedOnlyHelp"), i18n.Shared(w.lang, "desktop.aiWindow.providers.savedOnlyHelp"))
				}
			})
			if details := w.providerDetails(provider); details != "" {
				ui.Text(c, details).Mono().FontSize(11.5).Color(pal.muted).Ellipsis().FillWidth().Hit(ui.ID(c), details).Tooltip(details)
			}
			if path := providerPath(agent, provider); path != "" {
				path = w.homePath(path)
				ui.Text(c, path).Mono().FontSize(11).Color(pal.faint).Ellipsis().FillWidth().Hit(ui.ID(c), path).Tooltip(path)
			}
			w.providerUsage(c.Part("usage"), usage, used)
		})
		w.providerActions(c.Part("actions"), agent, provider, busy)
		if used && len(usage.models) > 0 {
			chevron := icons.ChevronRight
			if open {
				chevron = icons.ChevronDown
			}
			if w.iconButton(c.Part("models"), chevron, i18n.Shared(w.lang, "desktop.aiWindow.providers.showModels"), false) {
				c.After(func() { p.toggleProvider(key) })
			}
		}
	})
	if open {
		w.modelRows(c.Part("modelRows"), usage.models)
	}
}

// providerActions are the changes the plugin declares for a provider that is not built in: its
// switch when the CLI has one, the edit and the removal.
func (w *window) providerActions(c ui.C, agent agents.ProvidersAgent, provider agents.ModelProvider, busy bool) {
	if provider.BuiltIn || !agent.MayConfigure {
		return
	}
	key, id := agent.Agent, provider.ID
	ui.Row(c).Shrink(0).Gap(4).Items(ui.Center).Children(func() {
		if provider.Enabled != nil && agent.Supports(agents.ProviderOpSetEnabled) {
			on := w.model.providers.switchOn(providerItem(key, id), *provider.Enabled)
			label := i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.enable", map[string]string{"name": provider.Name})
			if w.toggle(c.Part("enabled"), &on, label, busy) {
				c.After(func() { w.model.setProviderEnabled(key, id, on) })
			}
		}
		if agent.Supports(agents.ProviderOpUpdate) &&
			w.iconButton(c.Part("edit"), icons.Pencil, i18n.Shared(w.lang, "desktop.aiWindow.providers.edit"), busy) {
			c.After(func() { w.model.openProvider(key, id) })
		}
		if agent.Supports(agents.ProviderOpRemove) &&
			w.iconButton(c.Part("remove"), icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.providers.remove"), busy) {
			name := provider.Name
			c.After(func() { w.model.askRemoveProvider(key, id, name) })
		}
	})
}

// providerDetails is a provider's endpoint, protocol, key variable and header names, those its
// plugin reported, on one line.
func (w *window) providerDetails(provider agents.ModelProvider) string {
	var parts []string
	if provider.BaseURL != "" {
		parts = append(parts, provider.BaseURL)
	}
	if provider.Protocol != "" {
		parts = append(parts, provider.Protocol)
	}
	if provider.Model != "" {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.model", map[string]string{"value": provider.Model}))
	}
	if key := w.keyState(provider); key != "" {
		parts = append(parts, key)
	}
	if len(provider.HeaderNames) > 0 {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.headers", map[string]string{"names": strings.Join(provider.HeaderNames, ", ")}))
	}
	return strings.Join(parts, " · ")
}

// keyState says whether the provider has a key, never what it is: set, read from the environment
// variable it names, or not set.
func (w *window) keyState(provider agents.ModelProvider) string {
	var parts []string
	if provider.KeySet {
		parts = append(parts, i18n.Shared(w.lang, "desktop.aiWindow.providers.keySet"))
	}
	if provider.KeyVariable != "" {
		parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.keyVariable", map[string]string{"name": provider.KeyVariable}))
	}
	if len(parts) == 0 {
		parts = append(parts, i18n.Shared(w.lang, "desktop.aiWindow.providers.keyNotSet"))
	}
	return strings.Join(parts, " · ")
}

// providerPath is the file the provider is configured in: the path of its source, else the path of
// the declared file its source names.
func providerPath(agent agents.ProvidersAgent, provider agents.ModelProvider) string {
	if provider.Source == nil {
		return ""
	}
	if provider.Source.Path != "" {
		return provider.Source.Path
	}
	return filePath(agent, provider.Source.File)
}

// filePath is the path of the agent's declared file whose ID is id; empty when there is none.
func filePath(agent agents.ProvidersAgent, id string) string {
	for _, file := range agent.Files {
		if id != "" && file.ID == id {
			return file.Path
		}
	}
	return ""
}

// providerUsage is the line of the requests of the last 30 days that went to a provider.
func (w *window) providerUsage(c ui.C, usage providerUsage, used bool) {
	p := &w.pal
	if !used || usage.summary.Calls == 0 {
		ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.neverUsed")).FontSize(11.5).Color(p.faint)
		return
	}
	ui.Text(c, w.usageLine(usage.summary)).FontSize(11.5).Color(p.fg2).Ellipsis().FillWidth()
}

// usageLine is the requests, the tokens, the cost and the last request of a sum, on one line.
func (w *window) usageLine(summary agents.Summary) string {
	parts := []string{w.requestsText(summary.Calls), w.tokensText(sums(summary.Tokens).total())}
	if summary.Cost != nil && summary.Cost.PricedCalls > 0 {
		parts = append(parts, usd(summary.Cost.USD))
	}
	parts = append(parts, i18n.SharedFormat(w.lang, "desktop.aiWindow.agents.lastUsed",
		map[string]string{"time": w.relativeTime(summary.LastStartedAt)}))
	return strings.Join(parts, " · ")
}

// tokensText is a count of tokens in words.
func (w *window) tokensText(tokens uint64) string {
	if tokens == 1 {
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.tokensOne")
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.tokens", map[string]string{"count": compact(tokens)})
}

// modelRows are the models of a provider's requests.
func (w *window) modelRows(c ui.C, models []agents.Summary) {
	ui.Column(c).FillWidth().Background(w.pal.card2).Children(func() {
		for i, model := range models {
			w.rule(c.KeyInt(i))
			w.modelRow(c.Key("m:"+model.Key.Model), model)
		}
	})
}

// modelRow is a model under its provider.
func (w *window) modelRow(c ui.C, model agents.Summary) {
	p := &w.pal
	name := model.Key.Model
	if name == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.providers.unknownModel")
	}
	cost, priced := 0.0, false
	if model.Cost != nil && model.Cost.PricedCalls > 0 {
		cost, priced = model.Cost.USD, true
	}
	ui.Row(c).FillWidth().Height(modelRowHeight).PadSides(0, 14, 0, 56).Gap(12).Items(ui.Center).Children(func() {
		ui.Text(c, name).Mono().FontSize(12).Color(p.fg2).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		w.figures(c, model.Calls, sums(model.Tokens).total(), cost, priced, model.LastStartedAt, 12)
	})
}

// figures are the requests, tokens, cost and last request of a provider or a model, in columns
// of fixed width so that the rows line up.
func (w *window) figures(c ui.C, calls, tokens uint64, cost float64, priced bool, last int64, size float32) {
	p := &w.pal
	cell := func(text string, width float32, color gfx.Color) {
		ui.Text(c, text).FontSize(size).Color(color).Width(width).Shrink(0).TextEnd().Ellipsis()
	}
	cell(w.requestsText(calls), 96, p.fg2)
	cell(w.tokensText(tokens), 96, p.fg2)
	price := "—"
	if priced {
		price = usd(cost)
	}
	cell(price, 72, p.fg2)
	cell(w.relativeTime(last), 116, p.muted)
}

// unmatchedProviders lists the requests of the last 30 days that went to a provider no agent
// reports, by agent and provider, each with its models.
func (w *window) unmatchedProviders(c ui.C) {
	p := &w.model.providers
	if p.byProvider.err != "" {
		w.errorBanner(c.Part("error"), p.byProvider.err, func() { w.model.loadProviders(true) })
	}
	unmatched := p.unmatchedUsage()
	if len(unmatched) == 0 {
		return
	}
	w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.unmatched"),
		i18n.Shared(w.lang, "desktop.aiWindow.agents.period"), nil)
	w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.unmatchedText"))
	w.card(c.Part("list")).Children(func() {
		var keys rowkey.Keys
		for i, usage := range unmatched {
			if i > 0 {
				w.rule(c.KeyInt(i))
			}
			agent := ""
			if usage.summary.Split != nil {
				agent = usage.summary.Split.Agent
			}
			ui.Column(c.Key(keys.Next(usageKey(agent, usage.summary.Key.Provider)))).FillWidth().Children(func() {
				w.unmatchedRow(c, agent, usage)
			})
		}
	})
}

// unmatchedRow is the requests of one agent to one provider no agent reports.
func (w *window) unmatchedRow(c ui.C, agent string, usage providerUsage) {
	pal := &w.pal
	p := &w.model.providers
	name := usage.summary.Key.Provider
	if name == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.providers.unknown")
	}
	key := usageKey(agent, usage.summary.Key.Provider)
	open := p.open[key]
	chevron := icons.ChevronRight
	if open {
		chevron = icons.ChevronDown
	}
	head := ui.ButtonBase(c.Part("head"), name).FillWidth().Height(providerRowHeight).PadX(14).Gap(12).
		Items(ui.Center).Hover(ui.Look{}.Background(pal.card2)).Focus(w.focusRing()).Transition()
	head.Children(func() {
		ui.Icon(c, chevron).Size(14, 14).Color(pal.faint).Shrink(0)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, name).FontSize(13.5).Weight(gfx.WeightSemibold).Color(pal.fg).Ellipsis().FillWidth()
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				if agent != "" {
					w.agentIcon(c, agent, 12)
					ui.Text(c, w.model.agentName(agent)).FontSize(11.5).Color(pal.muted).Ellipsis().Shrink(1).MinWidth(0)
				}
			})
		})
		summary := usage.summary
		cost, priced := 0.0, false
		if summary.Cost != nil && summary.Cost.PricedCalls > 0 {
			cost, priced = summary.Cost.USD, true
		}
		w.figures(c, summary.Calls, sums(summary.Tokens).total(), cost, priced, summary.LastStartedAt, 12.5)
	})
	if head.Clicked() {
		p.toggleProvider(key)
	}
	if open {
		w.modelRows(c.Part("models"), usage.models)
	}
}

// undeclaredAgents names the agents of the catalog whose plugin declares no providers: the page
// has nothing of theirs to show.
func (w *window) undeclaredAgents(c ui.C) {
	m := w.model
	var names []string
	for _, agent := range m.agents() {
		if _, ok := m.providers.providersAgent(agent.Key); !ok {
			names = append(names, m.agentName(agent.Key))
		}
	}
	if len(names) == 0 {
		return
	}
	w.aside(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.undeclared", map[string]string{
		"agents": strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator")),
	}))
}

// providerName is the name of the provider the CLI uses: the name Core filled in, else its ID.
func providerName(provider agents.CurrentProvider) string {
	if provider.Name != "" {
		return provider.Name
	}
	return provider.ID
}

// Dialogs.

// providersOverlays are the Providers page's dialogs: a provider's, a current value's and the
// confirmation.
func (w *window) providersOverlays(c ui.C) {
	p := &w.model.providers
	if p.edit.open {
		w.providerDialog(c.Part("provider"))
	}
	if !p.edit.open {
		// A dialog closed without saving drops the key typed in it.
		p.edit.forgetKey()
	}
	if p.pick.open {
		w.valueDialog(c.Part("value"))
	}
	if d := &w.model.agentsUI.models; d.open {
		w.modelsDialog(c.Part("models"))
	}
	if w.model.library.confirm.open {
		w.confirmDialog(c.Part("confirm"))
	}
}

// providerDialog adds a provider to an agent or edits one. The key is typed in a masked field and
// never shown: an edit says only that one is set. When Lithe keeps the agent's list, the dialog
// also asks for the model kept with the provider.
func (w *window) providerDialog(c ui.C) {
	pal := &w.pal
	m := w.model
	d := &m.providers.edit
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.addTitle", map[string]string{"agent": m.agentName(d.agent)})
	if d.editing != "" {
		title = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.editTitle", map[string]string{"agent": m.agentName(d.agent)})
	}
	owner, _ := m.providers.providersAgent(d.agent)
	ui.Modal(c, &d.open, title, ui.ModalSpec{Width: dialogWidth}, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			idLabel := i18n.Shared(w.lang, "desktop.aiWindow.providers.field.id")
			w.field(c, idLabel, func() {
				if d.editing != "" {
					ui.Text(c, d.editing).Mono().FontSize(12.5).Color(pal.fg2)
					return
				}
				ui.TextField(c.Part("id"), &d.id, idLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.idPlaceholder")).FillWidth().Mono()
			})
			nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.providers.field.name")
			w.field(c, nameLabel, func() {
				ui.TextField(c.Part("name"), &d.name, nameLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.namePlaceholder")).FillWidth()
			})
			urlLabel := i18n.Shared(w.lang, "desktop.aiWindow.providers.field.baseUrl")
			w.field(c, urlLabel, func() {
				ui.TextField(c.Part("baseUrl"), &d.baseURL, urlLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.baseUrlPlaceholder")).FillWidth().Mono()
			})
			protocolLabel := i18n.Shared(w.lang, "desktop.aiWindow.providers.field.protocol")
			w.field(c, protocolLabel, func() {
				ui.TextField(c.Part("protocol"), &d.protocol, protocolLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.protocolPlaceholder")).FillWidth().Mono()
			})
			if d.keptByLithe {
				modelLabel := i18n.Shared(w.lang, "desktop.aiWindow.providers.field.model")
				w.helpField(c.Part("modelField"), modelLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.modelHelp"), func() {
					ui.TextField(c.Part("model"), &d.model, modelLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.modelPlaceholder")).FillWidth().Mono()
				})
			}
			keyLabel := i18n.Shared(w.lang, "desktop.aiWindow.providers.field.key")
			w.helpField(c, keyLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.keyHelp"), func() {
				placeholder := i18n.Shared(w.lang, "desktop.aiWindow.providers.field.keyPlaceholder")
				kept := d.keySet && !d.clearKey
				if kept {
					placeholder = i18n.Shared(w.lang, "desktop.aiWindow.providers.field.keyKept")
				}
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.TextField(c.Part("key"), &d.key, keyLabel, placeholder).Secure().Grow(1).MinWidth(0).Mono()
					if kept && w.textButton(c.Part("clearKey"), i18n.Shared(w.lang, "desktop.aiWindow.providers.clearKey"), gfx.Icon{}, buttonGhost, false) {
						c.After(func() { d.key, d.clearKey = "", true })
					}
				})
				if d.keySet && d.clearKey {
					ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.keyCleared")).FontSize(11.5).Color(pal.amber).LineHeight(17).FillWidth()
				}
			})
			variableLabel := i18n.Shared(w.lang, "desktop.aiWindow.providers.field.keyVariable")
			w.helpField(c, variableLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.keyVariableHelp"), func() {
				ui.TextField(c.Part("keyVariable"), &d.keyVariable, variableLabel, i18n.Shared(w.lang, "desktop.aiWindow.providers.field.keyVariablePlaceholder")).FillWidth().Mono()
			})
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.secretNote")).FontSize(11.5).Color(pal.faint).LineHeight(17).FillWidth()
			if d.editing != "" {
				for _, provider := range owner.Providers {
					if provider.ID == d.editing && len(provider.HeaderNames)+len(provider.QueryParameterNames) > 0 {
						names := strings.Join(append(append([]string{}, provider.HeaderNames...), provider.QueryParameterNames...), ", ")
						ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.namesKept", map[string]string{"names": names})).
							FontSize(11.5).Color(pal.faint).LineHeight(17).FillWidth()
					}
				}
			}
			if owner.Targets != nil {
				if path := filePath(owner, owner.Targets.Providers); path != "" {
					ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.writesTo", map[string]string{"path": w.homePath(path)})).
						FontSize(11.5).Color(pal.faint).LineHeight(17).FillWidth()
				}
			}
			if d.problem != "" {
				ui.Wrap(c, w.providerProblemText(d.problem)).FontSize(12).Color(pal.red).FillWidth()
			}
		})
	}, func() {
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			c.After(func() { d.open = false })
		}
		if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
			c.After(m.saveProvider)
		}
	})
}

// helpField is a field whose label has an information glyph with help after it.
func (w *window) helpField(c ui.C, label, help string, control func()) {
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c).Gap(4).Items(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(11.5).Weight(gfx.WeightMedium).Color(w.pal.fg2)
			w.infoButton(c.Part("help"), help)
		})
		control()
	})
}

// valueDialog sets the model, the provider or the profile an agent's CLI uses: a model is typed,
// a provider or a profile chosen among those the plugin reported.
func (w *window) valueDialog(c ui.C) {
	pal := &w.pal
	m := w.model
	d := &m.providers.pick
	owner, _ := m.providers.providersAgent(d.agent)
	agentName := m.agentName(d.agent)
	var title, target string
	switch d.op {
	case agents.ProviderOpSetModel:
		title = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.modelTitle", map[string]string{"agent": agentName})
	case agents.ProviderOpSetCurrent:
		title = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.providerTitle", map[string]string{"agent": agentName})
	default:
		title = i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.profileTitle", map[string]string{"agent": agentName})
	}
	if owner.Targets != nil {
		switch d.op {
		case agents.ProviderOpSetModel:
			target = owner.Targets.Model
		case agents.ProviderOpSetCurrent:
			target = owner.Targets.Provider
		default:
			target = owner.Targets.Profile
		}
	}
	ui.Modal(c, &d.open, title, ui.ModalSpec{Width: dialogWidth}, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			switch d.op {
			case agents.ProviderOpSetModel:
				label := i18n.Shared(w.lang, "desktop.aiWindow.providers.model")
				w.field(c, label, func() {
					ui.TextField(c.Part("model"), &d.value, label, "").FillWidth().Mono()
				})
			case agents.ProviderOpSetCurrent:
				ui.Column(c.Part("choices")).FillWidth().Gap(1).Children(func() {
					// The plugin names the providers; a name it gives twice must not make two rows of one name.
					var keys rowkey.Keys
					for _, provider := range owner.Providers {
						id := provider.ID
						name := provider.Name
						if name == "" {
							name = id
						}
						note := ""
						if provider.Enabled != nil && !*provider.Enabled {
							note = i18n.Shared(w.lang, "desktop.aiWindow.providers.disabled")
						} else if provider.Origin == agents.OriginLithe {
							note = i18n.Shared(w.lang, "desktop.aiWindow.providers.savedOnly")
						}
						if w.menuRow(c.Key(keys.Next(id)), name, d.value == id, nil, note) {
							c.After(func() { d.value = id })
						}
					}
				})
			default:
				ui.Column(c.Part("choices")).FillWidth().Gap(1).Children(func() {
					var keys rowkey.Keys
					for _, profile := range owner.Profiles {
						name := profile.Name
						if w.menuRow(c.Key(keys.Next(name)), name, d.value == name, nil, profile.Model) {
							c.After(func() { d.value = name })
						}
					}
				})
			}
			if path := filePath(owner, target); path != "" {
				ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.writesTo", map[string]string{"path": w.homePath(path)})).
					FontSize(11.5).Color(pal.faint).LineHeight(17).FillWidth()
			}
			if d.problem != "" {
				ui.Wrap(c, w.providerProblemText(d.problem)).FontSize(12).Color(pal.red).FillWidth()
			}
		})
	}, func() {
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			c.After(func() { d.open = false })
		}
		if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
			c.After(m.saveValue)
		}
	})
}

// providerProblemText says, from its key, what keeps a provider or a value from being saved.
func (w *window) providerProblemText(key string) string {
	switch key {
	case "desktop.aiWindow.providers.problem.id":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.id")
	case "desktop.aiWindow.providers.problem.idTaken":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.idTaken")
	case "desktop.aiWindow.providers.problem.name":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.name")
	case "desktop.aiWindow.providers.problem.baseUrl":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.baseUrl")
	case "desktop.aiWindow.providers.problem.baseUrlRequired":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.baseUrlRequired")
	case "desktop.aiWindow.providers.problem.protocol":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.protocol")
	case "desktop.aiWindow.providers.problem.keyVariable":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.keyVariable")
	case "desktop.aiWindow.providers.problem.key":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.key")
	case "desktop.aiWindow.providers.problem.model":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.model")
	case "desktop.aiWindow.providers.problem.choose":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.choose")
	}
	return key
}
