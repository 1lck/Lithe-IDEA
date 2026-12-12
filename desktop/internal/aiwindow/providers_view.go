package aiwindow

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The heights of the Providers page's rows: a current value's, a provider's at least, a model's
// under a provider, a profile's and the fold's of the disabled providers.
const (
	valueRowHeight    = 36
	providerRowHeight = 52
	modelRowHeight    = 34
	profileRowHeight  = 30
	foldRowHeight     = 32
	// providerNameInset is how far from a card's edge a provider's name starts: the row's padding, the
	// box, the icon and the gaps between them. A model under it starts there too.
	providerNameInset = 12 + pickSlot + 10 + 28 + 10
	// modelInset is how far a model starts under a request group, whose name is closer to the edge.
	modelInset = 56
	// valueLabelWidth is the width of the names of the current values, so that the values line up.
	valueLabelWidth = 72
	// providerPickInset is how far from the list's edge the box that ticks a provider starts: a
	// card's border and a row's padding, so the box of the list's head sits over the rows' boxes.
	providerPickInset = 13
)

// providersPage shows, one agent after the other, the model, the provider and the profile its
// CLI uses and where each comes from, the allowance it last reported, the providers it configures
// with the requests of the last 30 days that went to each, and its profiles; the requests that went
// to a provider no agent configures follow. A field at the head narrows the providers, a switch
// masks the accounts, and a box on each provider ticks it to remove several at once. Each change
// the plugin declares is a button; Core checks it, writes the agent's file and the page reads it
// back.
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
	} else {
		w.providersToolbar(c.Part("toolbar"))
		if pickable := m.pickableProviders(); len(pickable) > 0 {
			w.providersPickHead(c.Part("pick"), pickable)
		}
	}
	lists := m.providerLists()
	searching := strings.TrimSpace(p.query) != ""
	if searching && len(lists) == 0 && len(m.unmatchedMatching()) == 0 {
		w.empty(c.Part("noMatch"), i18n.Shared(w.lang, "desktop.aiWindow.providers.noMatch"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.noMatchText", map[string]string{"query": strings.TrimSpace(p.query)}), nil)
	}
	for _, list := range lists {
		ui.Column(c.Key(list.agent.Agent)).FillWidth().Gap(8).Children(func() { w.providersAgent(c, list, searching) })
	}
	w.unmatchedProviders(c.Part("unmatched"))
	if !searching {
		w.undeclaredAgents(c)
	}
}

// providersAgent is one agent's part of the Providers page: its head, the allowance it reported,
// then what its plugin reported, or why there is nothing. While a search narrows the page it holds
// only the providers that match.
func (w *window) providersAgent(c ui.C, list providerList, searching bool) {
	m := w.model
	agent := list.agent
	ready := agent.MayConfigure && agent.ReadError == ""
	snapshot, limited := m.providers.allowanceOf(agent.Agent)
	w.providersHead(c.Part("head"), agent, ready, snapshot, limited)
	if limited {
		w.allowanceStrip(c.Part("allowance"), snapshot)
	}
	switch {
	case !agent.MayConfigure:
		w.empty(c.Part("notGranted"), i18n.Shared(w.lang, "desktop.aiWindow.providers.notGranted"),
			i18n.Shared(w.lang, "desktop.aiWindow.providers.notGrantedText"), nil)
	case agent.ReadError != "":
		w.errorBanner(c.Part("readError"), agent.ReadError, m.readProviders)
	default:
		if !searching {
			w.card(c.Part("current")).Children(func() {
				if w.backupLine(c.Part("backup"), agent.Agent, m.backupOf(agent.Agent), 14) {
					w.rule(c.Part("r0"))
				}
				w.currentValues(c, agent)
			})
		}
		w.providerList(c, list, searching)
	}
}

// allowanceStrip is the allowance an agent last reported, under its head: each of its windows as the
// Usage page's allowance card draws it, side by side in a card of their own.
func (w *window) allowanceStrip(c ui.C, snapshot agents.RateSnapshot) {
	now := w.model.now()
	w.card(c).Children(func() {
		ui.Row(c).FillWidth().PadSides(10, 14, 10, 14).Gap(22).Items(ui.Start).Children(func() {
			for i, window := range snapshot.Windows {
				ui.Column(c.KeyInt(i)).Grow(1).Basis(0).MinWidth(0).MaxWidth(320).Children(func() {
					w.limitWindow(c, window, now)
				})
			}
		})
	})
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

// providersHead is the line over an agent: its icon and name, its CLI version, the plan of the
// allowance it reported, the account it is signed in with (masked while the user's switch is on)
// and, when its plugin can add one, the button that adds a provider.
func (w *window) providersHead(c ui.C, agent agents.ProvidersAgent, ready bool, snapshot agents.RateSnapshot, limited bool) {
	p := &w.pal
	ui.Row(c).FillWidth().Height(32).Shrink(0).PadTop(6).Gap(8).Items(ui.Center).Children(func() {
		w.agentIcon(c, agent.Agent, 16)
		ui.Text(c, w.model.agentName(agent.Agent)).FontSize(13).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
		if agent.CLIVersion != "" {
			w.codeTag(c.Part("cli"), agent.CLIVersion, tagFaint)
		}
		if limited {
			if snapshot.Plan != "" {
				w.tag(c.Part("plan"), snapshot.Plan, tagAccent)
			}
			if snapshot.AtMs > 0 {
				w.infoButton(c.Part("allowanceInfo"), i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.limitInfo",
					map[string]string{"time": w.relativeTime(snapshot.AtMs)}))
			}
		}
		if agent.Account != nil && agent.Account.Label != "" {
			ui.Row(c.Part("account")).Gap(4).Shrink(1).MinWidth(0).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.User).Size(12, 12).Color(p.faint).Shrink(0)
				ui.Text(c, w.model.accountText(agent.Account.Label)).FontSize(11.5).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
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
	if recovery, ok := w.model.modelCLIRecovery(agent.Agent, model); ok {
		w.modelCLIUpdateRow(c.Part("cli-update"), recovery)
	}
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

func (w *window) modelCLIUpdateRow(c ui.C, recovery agents.CLIRecovery) {
	agent, _ := w.model.agent(recovery.Agent)
	ui.Row(c).FillWidth().PadX(14).PadY(6).Gap(8).Items(ui.Center).Children(func() {
		ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.agents.cliRecovery.description", map[string]string{"version": recovery.Version, "model": recovery.Model})).
			Color(w.pal.amber).FontSize(11.5).Grow(1).Shrink(1)
		if w.textButton(c.Part("update"), i18n.SharedFormat(w.lang, "desktop.agents.cliRecovery.action", map[string]string{"agent": agent.Name}), icons.Download, buttonAction, false) {
			c.After(func() { w.model.askRecoveryUpdate(recovery) })
		}
	})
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

// providerList is the agent's providers, each with the requests that went to it, in one card of
// narrow rows. The disabled ones are under a fold at its foot, closed until the user opens it.
func (w *window) providerList(c ui.C, list providerList, searching bool) {
	agent := list.agent
	if agent.KeptByLithe() && !searching {
		w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.keptByLithe"))
	}
	if len(list.shown) == 0 && len(list.folded) == 0 {
		w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.noProviders"))
		return
	}
	current := ""
	if agent.Provider != nil {
		current = agent.Provider.ID
	}
	w.card(c.Part("providers")).Children(func() {
		first := true
		row := func(provider agents.ModelProvider) {
			if !first {
				w.rule(c.Key("r:" + provider.ID))
			}
			first = false
			ui.Column(c.Key(provider.ID)).FillWidth().Children(func() {
				w.providerRow(c, agent, provider, provider.ID == current)
			})
		}
		for _, provider := range list.shown {
			row(provider)
		}
		if len(list.folded) == 0 {
			return
		}
		if !first {
			w.rule(c.Part("foldRule"))
		}
		w.offFold(c.Part("fold"), agent.Agent, len(list.folded), list.open)
		if list.open {
			for _, provider := range list.folded {
				row(provider)
			}
		}
	})
}

// offFold is the fold of an agent's disabled providers at the foot of its card: how many there
// are, and an arrow that points right while they are folded.
func (w *window) offFold(c ui.C, agent string, n int, open bool) {
	p := &w.pal
	label := i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.offCount", map[string]string{"count": count(uint64(n))})
	chevron := icons.ChevronRight
	if open {
		chevron = icons.ChevronDown
	}
	toggle := ui.ButtonBase(c, label).FillWidth().Height(foldRowHeight).Shrink(0).PadX(14).Gap(8).Items(ui.Center).Justify(ui.Start).
		Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing())
	toggle.Children(func() {
		ui.Icon(c, chevron).Size(13, 13).Color(p.faint).Shrink(0)
		ui.Text(c, label).FontSize(12).Color(p.muted).Shrink(0)
	})
	if toggle.Clicked() {
		c.After(func() { w.model.providers.toggleOff(agent) })
	}
}

// providerPick is the box at the start of a provider's row that ticks it. A provider that cannot be
// removed together with others has the box dimmed, with why in its tooltip: its plugin does not
// declare removing providers, the CLI has it built in, or the agent uses it now.
func (w *window) providerPick(c ui.C, agent agents.ProvidersAgent, provider agents.ModelProvider) {
	m := w.model
	p := &m.providers
	pickable := p.pickable(agent, provider)
	on := p.isTicked(agent.Agent, provider.ID)
	label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.pick.row", map[string]string{"name": providerLabel(provider)})
	slot := ui.Row(c.Part("pick")).Size(pickSlot, pickSlot).Shrink(0).Center()
	if block := unremovable(agent, provider); block != noBlock {
		tip := blockText(w.lang, block)
		slot = slot.Hit(ui.ID(c), tip).Tooltip(tip)
	}
	slot.Children(func() {
		box := ui.Checkbox(c.Part("box"), &on, "").Label(label).Disabled(!pickable)
		if box.Changed() {
			key, id, want := agent.Agent, provider.ID, on
			c.After(func() { p.tick(key, id, want) })
		}
	})
}

// providerRow is a provider of the agent: the box that ticks it, its name and state, its endpoint,
// protocol, key variable and header names, the requests of the last 30 days that went to it with the
// file it is in, and the changes the plugin declares for it. A provider built into the CLI is never
// changed.
func (w *window) providerRow(c ui.C, agent agents.ProvidersAgent, provider agents.ModelProvider, current bool) {
	pal := &w.pal
	m := w.model
	p := &m.providers
	item := providerItem(agent.Agent, provider.ID)
	busy := p.busy(item)
	usage, used := p.usageOf(agent.Agent, provider)
	key := usageKey(agent.Agent, provider.ID)
	open := used && p.open[key]
	ui.Row(c.Part("row")).FillWidth().MinHeight(providerRowHeight).PadSides(7, 10, 7, 12).Gap(10).Items(ui.Center).Children(func() {
		w.providerPick(c, agent, provider)
		ui.Row(c).Size(28, 28).Shrink(0).Radius(7).Background(pal.pill).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, icons.Cpu).Size(14, 14).Color(pal.muted)
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(c, providerLabel(provider)).FontSize(13.5).Weight(gfx.WeightMedium).Color(pal.fg).Ellipsis().Shrink(1).MinWidth(0)
				if provider.Name != "" && provider.Name != provider.ID {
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
			ui.Row(c.Part("meta")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				w.providerUsage(c, usage, used)
				if path := providerPath(agent, provider); path != "" {
					path = w.homePath(path)
					ui.Text(c, path).Mono().FontSize(11).Color(pal.faint).Ellipsis().Shrink(3).MinWidth(0).Hit(ui.ID(c), path).Tooltip(path)
				}
			})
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
		} else {
			// The room of the button, so the switch and the buttons before it line up from row to row.
			ui.Row(c.Part("noModels")).Size(26, 26).Shrink(0)
		}
	})
	if open {
		w.modelRows(c.Part("modelRows"), usage.models, providerNameInset)
	}
}

// providerActions are the changes the plugin declares for a provider that is not built in: its
// switch when the CLI has one, the edit and the removal; before them, the connection test when the
// plugin declares that probe.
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
		if agent.CanProbe(agents.ProbeTestConnection) {
			name := provider.Name
			testing := w.model.providers.testing[testItem(key, id)]
			if w.iconButton(c.Part("test"), icons.Zap, i18n.Shared(w.lang, "desktop.aiWindow.providers.probe.test"), busy || testing) {
				c.After(func() { w.model.testProvider(key, id, name) })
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
		ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.neverUsed")).FontSize(11.5).Color(p.faint).Shrink(0)
		return
	}
	line := w.usageLine(usage.summary)
	ui.Text(c, line).FontSize(11.5).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(c), line).Tooltip(line)
}

// usageLine is the requests, the tokens, the cost and the last request of a sum, on one line.
func (w *window) usageLine(summary agents.Summary) string {
	parts := []string{w.requestsText(summary.Calls), w.tokensText(sums(summary.Tokens).total())}
	if summary.Cost != nil && summary.Cost.PricedCalls > 0 {
		parts = append(parts, w.money(summary.Cost.USD))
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

// modelRows are the models of a provider's requests, their names inset from the edge of the card.
func (w *window) modelRows(c ui.C, models []agents.Summary, inset float32) {
	ui.Column(c).FillWidth().Background(w.pal.card2).Children(func() {
		for i, model := range models {
			w.rule(c.KeyInt(i))
			w.modelRow(c.Key("m:"+model.Key.Model), model, inset)
		}
	})
}

// modelRow is a model under its provider.
func (w *window) modelRow(c ui.C, model agents.Summary, inset float32) {
	p := &w.pal
	name := model.Key.Model
	if name == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.providers.unknownModel")
	}
	cost, priced := 0.0, false
	if model.Cost != nil && model.Cost.PricedCalls > 0 {
		cost, priced = model.Cost.USD, true
	}
	ui.Row(c).FillWidth().Height(modelRowHeight).PadSides(0, 14, 0, inset).Gap(12).Items(ui.Center).Children(func() {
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
		price = w.money(cost)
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
	unmatched := w.model.unmatchedMatching()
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
		w.modelRows(c.Part("models"), usage.models, modelInset)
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
		// A dialog closed without saving drops the key and the header values typed in it, and the
		// answer of a probe.
		p.edit.forget()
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
//
// A new provider starts from the presets the agent's plugin lists, when it lists any. The request
// headers are edited when the plugin saves them, and the probes the plugin declares are a click
// away (providers_probe_view.go).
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
		if d.choosing {
			w.presetList(c.Part("presets"), owner)
			return
		}
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			if d.editing == "" && len(owner.Presets) > 0 {
				w.presetNote(c.Part("preset"), d)
			}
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
			if d.editsHeaders {
				w.providerHeadersField(c.Part("headers"), d)
			}
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.secretNote")).FontSize(11.5).Color(pal.faint).LineHeight(17).FillWidth()
			if d.editing != "" {
				for _, provider := range owner.Providers {
					// The headers the dialog edits are not among what stays as it is.
					kept := slices.Clone(provider.QueryParameterNames)
					if !d.editsHeaders {
						kept = append(slices.Clone(provider.HeaderNames), kept...)
					}
					if provider.ID == d.editing && len(kept) > 0 {
						names := strings.Join(kept, ", ")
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
			w.probeSection(c.Part("probe"), owner, d)
			if d.problem != "" {
				ui.Wrap(c, w.providerProblemText(d.problem)).FontSize(12).Color(pal.red).FillWidth()
			}
		})
	}, func() {
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			c.After(func() { d.open = false })
		}
		if !d.choosing && w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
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
	case "desktop.aiWindow.providers.problem.headerName":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.headerName")
	case "desktop.aiWindow.providers.problem.headerTaken":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.headerTaken")
	case "desktop.aiWindow.providers.problem.headerValueRequired":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.headerValueRequired")
	case "desktop.aiWindow.providers.problem.headerValue":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.headerValue")
	case "desktop.aiWindow.providers.problem.headers":
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.problem.headers")
	}
	return key
}

// restoreReport stays open so every skipped backup can be inspected, including long lists.
type restoreReport struct {
	open   bool
	agent  string
	result agents.ConfigRestored
	list   ui.ListState
}

func (w *window) showRestoreReport(c ui.C) {
	d := &w.model.providers.restoreReport
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.restoreReport", map[string]string{
		"agent": d.agent, "count": strconv.Itoa(d.result.RestoredCount),
	})
	ui.Modal(c, &d.open, title, ui.ModalSpec{Width: modelsDialogWidth}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.skippedBackups")).FillWidth()
			if d.result.Unfollowed {
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.restoredUnfollowed")).FillWidth()
			}
			ids := d.result.SkippedBackupIDs
			ui.List(c.Part("ids"), &d.list, len(ids), func(r ui.ListRow) {
				r.Element.Children(func() { ui.Wrap(r.C, ids[r.Index]).FillWidth() })
			}).Scrollbars().FillWidth().Height(min(float32(len(ids))*34+8, modelsListMax))
		})
	}, func() {
		if w.textButton(c.Part("done"), i18n.Shared(w.lang, "desktop.aiWindow.models.done"), gfx.Icon{}, buttonPrimary, false) {
			c.After(func() { d.open = false })
		}
	})
}
