package workbench

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The actual catalog and choice stay on the window thread. Only a user's
// selection exposes a scoped correlation key, never a name or a session.
// See .agents/notes/implemented/architecture/2026-12-12-plugin-view-agent-draft.md.
type pluginAgentPair struct {
	revision uint64
	scope    string
	keys     []string
	labels   map[string]string
	selected [2]string
	handles  [2]string
	targets  [2]string
	// Until the view echoes this click the footer still belongs to the old
	// channel. Only the button that is still focused may transfer focus.
	focusTarget string
}

func (pair *pluginAgentPair) update(lang i18n.Language, catalog []agents.CatalogAgent, revision uint64) {
	pair.revision = revision
	pair.keys = pair.keys[:0]
	pair.labels = make(map[string]string)
	counts := map[string]int{}
	for _, agent := range catalog {
		if agent.MayRun && agent.HasMode("native") && agent.HasForm("conversation") {
			counts[agent.DisplayName]++
			key := agent.Key()
			pair.keys = append(pair.keys, key)
			pair.labels[key] = agent.DisplayName
		}
	}
	for _, key := range pair.keys {
		if name := pair.labels[key]; counts[name] > 1 {
			pair.labels[key] = i18n.SharedFormat(lang, "desktop.agents.picker.selection", map[string]string{"agent": name, "id": key})
		}
	}
	// Do not silently replace a missing participant on a catalog refresh.
	if pair.selected[0] == "" && len(pair.keys) > 0 {
		pair.assign([2]string{pair.keys[0], pair.keys[min(1, len(pair.keys)-1)]})
	}
}

// A private thread follows its participant when the roles swap. Two seats
// occupied by one provider still need separate drafts, history and receipts.
func (pair *pluginAgentPair) assign(keys [2]string) {
	pair.selected = keys
	for i, key := range keys {
		if i == 1 && key == keys[0] {
			key += "\x00second"
		}
		sum := sha256.Sum256([]byte(pair.scope + "\x00" + key))
		pair.handles[i] = hex.EncodeToString(sum[:12])
		pair.targets[i] = [2]string{"first.", "second."}[i] + pair.handles[i]
	}
}

func (a *App) viewPair(p *project, v *pluginViewState) *pluginAgentPair {
	if v.pair == nil {
		v.pair = &pluginAgentPair{scope: pluginViewKey(&v.window) + "\x00" + p.root}
		v.pair.update(v.language, a.agentsView.catalog, a.agentsView.catalogRevision)
	} else if v.pair.revision != a.agentsView.catalogRevision {
		v.pair.update(v.language, a.agentsView.catalog, a.agentsView.catalogRevision)
	}
	return v.pair
}

func (v *pluginViewState) hasPair() bool {
	return v.pickerCapable.Load() && slices.ContainsFunc(v.session.View(), func(n pluginview.Node) bool { return n.Type == "agentPair" })
}

// A stale, unrecognized or unavailable recipient fails closed. The caller
// must not fall back to the first installed agent in these cases.
func (a *App) participant(p *project, v *pluginViewState, target string) (relayProvider, bool) {
	if !v.hasPair() || target == "" {
		return relayProvider{}, false
	}
	pair := a.viewPair(p, v)
	i := slices.Index(pair.targets[:], target)
	if i >= 0 {
		for _, agent := range a.agentsView.catalog {
			if agent.Key() == pair.selected[i] && a.canStartConversation(agent) {
				return a.relayCandidate(agent), true
			}
		}
	}
	return relayProvider{}, false
}

func providerLabel(lang i18n.Language, agent agents.CatalogAgent) string {
	return i18n.SharedFormat(lang, "desktop.agents.picker.selection", map[string]string{"agent": agent.DisplayName, "id": agent.Key()})
}

func (a *App) pluginParticipants(nodeKey pluginview.NodeKey, p *project, v *pluginViewState, n *pluginview.Node, value string) bool {
	if !v.pickerCapable.Load() || !p.trust.allowed() {
		ui.Wrap(i18n.Shared(v.language, "desktop.agents.handoff.unavailable")).FontSize(12).Color(a.colors.Subtle)
		return false
	}
	pair := a.viewPair(p, v)
	enabled := (n.Enabled == nil || *n.Enabled) && v.relay == nil
	change := func(value string) {
		v.session.ChangeParticipant(n.ID, value, v.userActionContext(p))
	}
	if n.Type == "agentTarget" {
		nodeKey.Apply()
		return a.pluginAgentTargets(v, pair, n, value, enabled, change)
	}
	if len(pair.keys) == 0 {
		message := i18n.Shared(v.language, "desktop.agents.picker.none")
		if !a.agentsView.configured {
			message = i18n.Shared(v.language, "native.loading")
		}
		ui.Wrap(message).FontSize(12).Color(a.colors.Subtle)
		return false
	}
	colors := &v.host.Palette
	name := func(key string) string {
		if label, ok := pair.labels[key]; ok {
			return label
		}
		return i18n.Shared(v.language, "desktop.agents.picker.missing")
	}
	next := pair.selected
	drawSlot := func(i int, caption string) {
		ui.KeyInt(i)
		ui.Column().Basis(0).Grow(1).MinWidth(0).Gap(5).Children(func() {
			ui.Text(caption).FontSize(11.5).Color(colors.TextSecondary).Ellipsis().MinWidth(0)
			if !enabled || (len(pair.keys) == 1 && next[i] == pair.keys[0]) {
				ui.Text(name(next[i])).FontSize(13).Weight(gfx.WeightSemibold).Height(26).MinWidth(0).Ellipsis()
				return
			}
			ui.Select(&next[i], pair.keys, name).Label(caption).FillWidth().MinWidth(0)
		})
	}
	nodeKey.Apply()
	ui.Column().FillWidth().MinWidth(0).Gap(6).Children(func() {
		ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(8).Children(func() {
			drawSlot(0, n.Label)
			swap := i18n.Shared(v.language, "desktop.agents.picker.swap")
			if enabled && len(pair.keys) > 1 {
				ui.Part("swap")
				if ui.Button(swap).Ghost().Icon(icons.ArrowLeftRight).IconOnly().Size(30, 30).Shrink(0).Tooltip(swap).Disabled(next[0] == next[1]).Clicked() {
					next[0], next[1] = next[1], next[0]
				}
			} else {
				ui.Icon(icons.ArrowLeftRight).Size(16, 16).Color(colors.TextMuted).Shrink(0)
			}
			drawSlot(1, n.PeerLabel)
		})
		if enabled {
			a.pluginAgentNewTabs(p, v, pair)
		}
	})
	if enabled && next != pair.selected {
		pair.focusTarget = ""
		pair.assign(next)
		change(pair.handles[0] + "." + pair.handles[1])
	}
	return false
}

// New conversations are native workbench actions. Neither a plugin event
// nor a draft is involved, and the plugin cannot address the new session.
func (a *App) pluginAgentNewTabs(p *project, v *pluginViewState, pair *pluginAgentPair) {
	colors := &v.host.Palette
	ui.Part("new-tabs")
	ui.Row().FillWidth().MinWidth(0).Gap(6).Children(func() {
		for i, key := range pair.selected {
			name, available := pair.labels[key]
			if !available || (i == 1 && key == pair.selected[0]) {
				continue
			}
			title := i18n.SharedFormat(v.language, "desktop.agents.picker.newTab", map[string]string{"agent": name})
			hint := i18n.SharedFormat(v.language, "desktop.agents.picker.newTabHint", map[string]string{"agent": name})
			ui.Key(key)
			button := ui.ButtonBase(title).Height(29).MinWidth(0).Grow(1).Shrink(1).
				Gap(4).PadX(5).Radius(6).Border(1, colors.Line).Background(colors.Surface).
				Items(ui.Center).Justify(ui.Center).Tooltip(hint).
				Disabled(a.agentsView.pendingContextPath != "" || a.agentsView.starting()).
				Focus(ui.Look{}.Ring(1, colors.Accent)).Hover(ui.Look{}.Background(colors.Hover))
			button.Children(func() {
				ui.Icon(icons.Plus).Size(13, 13).Color(colors.Accent).Shrink(0)
				ui.Text(title).FontSize(12).Color(colors.Text).Ellipsis().MinWidth(0).Shrink(1)
			})
			if button.Clicked() {
				target := pair.targets[i]
				ui.After(func() {
					if a.project != p || !p.trust.allowed() || p.remote != nil || v.relay != nil ||
						p.pluginViews[pluginViewKey(&v.window)] != v || !v.session.Opened() || a.agentsView.pendingContextPath != "" {
						return
					}
					if member, ok := a.participant(p, v, target); ok && member.agent.Key() == key {
						a.startConversationIn(p, member.agent, "", true)
					}
				})
			}
		}
	})
}

func (a *App) pluginAgentTargets(v *pluginViewState, pair *pluginAgentPair, n *pluginview.Node, value string, enabled bool, change func(string)) bool {
	colors := &v.host.Palette
	focusComposer := false
	ui.Row().FillWidth().MinWidth(0).Gap(3).Pad(3).Radius(8).Background(colors.Sidebar).Children(func() {
		draw := func(key string, label, caption string, available bool) {
			selected := key == value
			ink := colors.Text
			ui.Key(key)
			b := ui.ButtonBase(caption).Height(30).Grow(1).Shrink(1).MinWidth(0).Radius(6).Gap(4).PadX(4).
				Items(ui.Center).Justify(ui.Center).Disabled(!enabled || !available).Tooltip(caption).
				Focus(ui.Look{}.Ring(1, colors.Accent)).Hover(ui.Look{}.Background(colors.Hover))
			if selected {
				b = b.Background(colors.Surface).Border(1, colors.Accent)
			}
			if !available {
				ink = colors.TextMuted
			}
			b.Children(func() {
				if n.Text == "" {
					ui.Icon(icons.MessageCircle).Size(13, 13).Color(ink).Shrink(0)
				}
				ui.Text(label).FontSize(12).Color(ink).Ellipsis().MinWidth(0).Shrink(1)
			})
			if enabled && available && b.Clicked() {
				if n.Text != "" {
					pair.focusTarget = key
				}
				if !selected {
					change(key)
				}
			}
			if n.Text != "" && pair.focusTarget == key {
				focused := enabled && available && b.State().Focused
				focusComposer = selected && focused
				if selected || !focused || !v.session.Busy() {
					pair.focusTarget = ""
				}
			}
		}
		if n.Text != "" {
			draw("room", n.Text, n.Text, true)
		}
		if len(pair.keys) == 0 {
			return
		}
		for i, key := range pair.selected {
			name, ok := pair.labels[key]
			if !ok {
				name = i18n.Shared(v.language, "desktop.agents.picker.missing")
			}
			label := name
			if pair.selected[0] == pair.selected[1] {
				for _, node := range v.session.View() {
					if node.Type == "agentPair" {
						// The provider already appears above both seats. On narrow
						// tabs keep the distinguishing role visible instead of
						// truncating two identical provider names before it.
						role := [2]string{node.Label, node.PeerLabel}[i]
						label = role
						name = i18n.SharedFormat(v.language, "desktop.agents.picker.identity", map[string]string{"agent": name, "role": role})
						break
					}
				}
			}
			if n.Text == "" {
				draw(pair.targets[i], label, i18n.SharedFormat(v.language, "desktop.agents.picker.select", map[string]string{"agent": name}), ok)
			} else {
				label = i18n.SharedFormat(v.language, "desktop.agents.picker.privateTab", map[string]string{"agent": label})
				draw(pair.targets[i], label, i18n.SharedFormat(v.language, "desktop.agents.picker.private", map[string]string{"agent": name}), ok)
			}
		}
	})
	return focusComposer
}

// Only the exact click response may open a sheet. A second candidate, a
// refresh, a retry or an expired context leaves the explicit buttons alone.
func (a *App) previewAgentProposal(p *project, v *pluginViewState, event pluginview.Event) {
	if !v.pickerCapable.Load() || event.Name != "click" || event.Grant == nil || event.Grant.Err() != nil || v.relay != nil {
		return
	}
	var proposal *pluginview.Node
	count := 0
	var walk func([]pluginview.Node)
	walk = func(nodes []pluginview.Node) {
		for i := range nodes {
			n := &nodes[i]
			if n.Enabled != nil && !*n.Enabled {
				continue
			}
			if (event.Preview == "draft" && n.AgentDraft != nil) || (event.Preview == "relay" && n.AgentRelay != nil && n.AgentRelay.Step == 1) {
				proposal = n
				count++
			}
			if len(n.Children) > 0 {
				walk(n.Children)
			}
		}
	}
	walk(v.session.View())
	if count != 1 {
		return
	}
	if proposal.AgentRelay != nil {
		a.offerPluginRelay(p, v, proposal.ID, *proposal.AgentRelay)
	} else {
		a.offerPluginDraft(p, v, proposal.ID, *proposal.AgentDraft)
	}
}
