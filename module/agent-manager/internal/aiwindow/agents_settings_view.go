package aiwindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func settingItem(agent, id string) string { return agent + "\x00setting\x00" + id }

// applyAgentSetting sends a plugin-declared agent-specific setting change through Core
// (agentProviders.apply {op: "setSetting"}) and runs written once Core took it. Value is a pointer
// so that a setting the user empties still sends "value":"".
func (m *Model) applyAgentSetting(agent, settingID, value string, written func()) {
	item := settingItem(agent, settingID)
	if m.providers.busy(item) {
		return
	}
	m.applyProviderDone(agent, item, agents.ProviderChange{
		Op:    agents.ProviderOpSetSetting,
		ID:    settingID,
		Value: &value,
	}, written)
}

// detailGlobalDrift warns when the CLI's active provider endpoint differs from Lithe's global
// provider list and offers a one-click sync from the global list.
func (w *window) detailGlobalDrift(agent Agent, owner agents.ProvidersAgent, gp agents.GlobalProvider) {
	p := &w.pal
	m := w.model
	busy := m.providers.busy(fieldKey(agent.Key, agents.ProviderOpSetModel))
	ui.Row().FillWidth().PadSides(6, 10, 6, 10).Gap(8).Radius(8).Background(p.card).Border(1, p.amber).Items(ui.Center).Children(func() {
		ui.Icon(icons.CircleAlert).Size(14, 14).Color(p.amber).Shrink(0)
		ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.driftWarning")).FontSize(11.5).Color(p.amber).Grow(1).Shrink(1)
		ui.Part("sync")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.syncFromLibrary"), icons.RefreshCw, buttonAction, busy) {
			modelID := currentModelID(owner)
			if modelID == "" {
				modelID = gp.TrialModel
			}
			if modelID == "" && len(gp.Models) > 0 {
				modelID = gp.Models[0].ID
			}
			key, pid := agent.Key, gp.ID
			ui.After(func() { m.applyGlobalModel(key, pid, modelID) })
		}
	})
}

// detailAgentSettings renders plugin-declared agent-specific settings (toggle, select, text)
// inside the Agent detail panel without hardcoding any agent IDs.
func (w *window) detailAgentSettings(agent Agent, owner agents.ProvidersAgent) {
	p := &w.pal
	m := w.model
	canEdit := owner.Supports(agents.ProviderOpSetSetting)
	w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.agentSettingsTitle"), func() {
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
			for _, setting := range owner.Settings {
				s := setting
				ui.Key(s.ID)
				overridden := s.Source != nil && s.Source.Layer == agents.LayerEnvironment
				editable := canEdit && s.IsEditable() && !overridden
				item := settingItem(agent.Key, s.ID)
				busy := m.providers.busy(item)

				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Row().Width(120).Shrink(0).Gap(4).Items(ui.Center).Children(func() {
						ui.Text(s.Label).FontSize(12).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0)
						if s.Description != "" {
							ui.Part("help")
							w.infoButton(s.Description)
						}
					})

					switch s.Kind {
					case agents.AgentSettingToggle:
						on := s.Value == "true"
						ui.Part("toggle")
						if w.toggle(&on, s.Label, !editable || busy) {
							next := "false"
							if on {
								next = "true"
							}
							key, id := agent.Key, s.ID
							ui.After(func() { m.applyAgentSetting(key, id, next, nil) })
						}
					case agents.AgentSettingSelect:
						val := s.Value
						ids := make([]string, len(s.Options))
						for i, opt := range s.Options {
							ids[i] = opt.ID
						}
						labelOf := func(id string) string {
							for _, opt := range s.Options {
								if opt.ID == id {
									if opt.Name != "" {
										return opt.Name
									}
									return opt.ID
								}
							}
							return id
						}
						ui.Part("select")
						if ui.Select(&val, ids, labelOf).Width(180).Shrink(1).Disabled(!editable || busy).Changed() {
							key, id, next := agent.Key, s.ID, val
							ui.After(func() { m.applyAgentSetting(key, id, next, nil) })
						}
					default:
						if m.agentsUI.settingTexts == nil {
							m.agentsUI.settingTexts = map[string]string{}
						}
						draft, hasDraft := m.agentsUI.settingTexts[item]
						if !hasDraft {
							draft = s.Value
						}
						ui.Part("text")
						tf := ui.TextField(&draft, s.Label, "").Width(180).Shrink(1).Disabled(!editable || busy)
						if tf.Changed() {
							m.agentsUI.settingTexts[item] = draft
						}
						if editable && strings.TrimSpace(draft) != s.Value {
							ui.Part("save")
							if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonAction, busy) {
								key, id, next, saved := agent.Key, s.ID, draft, item
								ui.After(func() {
									// The draft stays editable until Core takes it, so a refused
									// value can be shortened rather than lost.
									m.applyAgentSetting(key, id, next, func() {
										delete(m.agentsUI.settingTexts, saved)
									})
								})
							}
						}
					}

					if overridden {
						ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.providers.overridden")).FontSize(11.5).Color(p.amber).Shrink(0)
					} else if text := w.sourceText(s.Source); text != "" {
						ui.Part("source")
						w.sourceNote(text, s.Source)
					}
				})
			}
		})
	})
}
