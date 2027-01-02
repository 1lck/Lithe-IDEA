package agentchat

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The picker is what the model pill of the prompt card opens: the agents down its leading edge,
// the models of the conversation's agent beside them, then the reasoning effort, and the
// permission mode along the bottom. Where the prompt card is too narrow for the columns side by
// side, the effort goes under the models as a slider.

const (
	// agentPickerWidth is the width of the picker with its columns side by side, which it takes
	// from agentPickerWideFrom of prompt card on, and agentPickerNarrowMax its most below that.
	agentPickerWidth     float32 = 560
	agentPickerWideFrom  float32 = agentPickerWidth + 16
	agentPickerNarrowMax float32 = 340
	// agentPickerListHeight is the height of the models in the wide picker.
	agentPickerListHeight float32 = 264
	agentPickerRailWidth  float32 = 46
	agentPickerRailButton float32 = 32
	agentPickerRailIcon   float32 = 18
	agentPickerEffort     float32 = 168

	// agentAccessSegment is the size of one choice of the permission mode.
	agentAccessSegmentWidth  float32 = 40
	agentAccessSegmentHeight float32 = 26
	agentAccessTrackPad      float32 = 2
	// agentAccessMost is how many permission modes fit beside each other.
	agentAccessMost = 6
)

// agentAccessIcon is the icon of what a permission mode allows, a plain shield when its plugin
// does not say.
func agentAccessIcon(access string) gfx.Icon {
	switch access {
	case agents.AccessAsk:
		return icons.Lock
	case agents.AccessEdit:
		return icons.Pencil
	case agents.AccessPlan:
		return icons.ListChecks
	case agents.AccessAuto:
		return icons.ShieldCheck
	case agents.AccessFull:
		return icons.ShieldOff
	case agents.AccessDeny:
		return icons.CircleSlash
	}
	return icons.AgentShield
}

// agentHasAccess reports whether icons tell the setting's values apart: each says what it
// allows, but for one at most, such as the user's own profile, which takes the plain shield.
func agentHasAccess(setting *agents.ConfigOption) bool {
	if setting == nil || len(setting.Options) < 2 || len(setting.Options) > agentAccessMost {
		return false
	}
	unsaid := 0
	for _, value := range setting.Options {
		if value.Access == "" {
			unsaid++
		}
	}
	return unsaid <= 1
}

// agentShownMode is the value shown for the permission mode.
func agentShownMode(conversation *Conversation, mode *agents.ConfigOption) agents.ConfigValue {
	if at := conversation.shownIndex(mode); at >= 0 {
		return mode.Options[at]
	}
	return agents.ConfigValue{Value: conversation.shownValue(mode)}
}

// agentAccessSegments declares the permission modes as icons beside each other, the one shown
// raised; fill spreads them over the row.
func (a *Chat) agentAccessSegments(p *Project, conversation *Conversation, mode *agents.ConfigOption, fill bool) {
	tokens := a.agentTokens()
	shown := conversation.shownValue(mode)
	track := ui.Row().Shrink(0).Pad(agentAccessTrackPad).Radius(agentRadiusMD).Background(tokens.surface2).Items(ui.Center)
	if fill {
		track = track.FillWidth()
	}
	track.Children(func() {
		for i, value := range mode.Options {
			name := agentValueName(value)
			tip := name
			if value.Description != "" {
				tip += " · " + value.Description
			}
			ui.KeyInt(i)
			segment := ui.ButtonBase(name).Height(agentAccessSegmentHeight).Radius(agentRadiusSM).Items(ui.Center).Justify(ui.Center).Tooltip(tip)
			if fill {
				segment = segment.Grow(1).Shrink(1).MinWidth(0)
			} else {
				segment = segment.Width(agentAccessSegmentWidth).Shrink(0)
			}
			ink := tokens.textSecondary
			if value.Value == shown {
				ink = tokens.textPrimary
				segment = segment.Background(tokens.surfaceActive).Hover(ui.Look{}.Background(tokens.surfaceActive))
			} else {
				segment = segment.Hover(ui.Look{}.Background(tokens.surfaceHover))
			}
			segment.Children(func() { ui.Icon(agentAccessIcon(value.Access)).Size(14, 14).Color(ink) })
			if segment.Clicked() {
				ui.After(func() { a.setAgentOption(p, conversation, mode.ID, value.Value) })
			}
		}
	})
}

// agentAccessText names the permission mode shown and says what it does.
func (a *Chat) agentAccessText(conversation *Conversation, mode *agents.ConfigOption) {
	tokens := a.agentTokens()
	value := agentShownMode(conversation, mode)
	ui.Text(agentValueName(value)).FontSize(12).LineHeight(agentSettingTitleLine).Weight(gfx.WeightMedium).Color(tokens.textPrimary).Ellipsis().FillWidth()
	if value.Description != "" {
		ui.Wrap(value.Description).FontSize(11).LineHeight(agentSettingDescLine).Color(tokens.textMuted).FillWidth()
	}
}

// agentAccessCard is the permission mode under its heading. It stays open after a pick, so the
// user reads what the mode does.
func (a *Chat) agentAccessCard(p *Project, conversation *Conversation, mode *agents.ConfigOption) {
	ui.Column().FillWidth().Pad(10).Gap(8).Children(func() {
		ui.Text(i18n.Shared(a.language(), "desktop.agents.picker.permissions")).FontSize(11).Weight(gfx.WeightSemibold).Color(a.agentTokens().textMuted)
		ui.Part("segments")
		a.agentAccessSegments(p, conversation, mode, true)
		ui.Part("text")
		ui.Column().FillWidth().Gap(1).Children(func() { a.agentAccessText(conversation, mode) })
	})
}

// agentPicker declares the picker's body.
func (a *Chat) agentPicker(p *Project, conversation *Conversation, wide bool) {
	t, tokens := conversation.transcript, a.agentTokens()
	lang := a.language()
	model, effort, mode := t.Setting("model"), t.Setting("thoughtLevel"), t.Setting("mode")
	if effort != nil && len(effort.Options) < 2 {
		effort = nil
	}
	ui.Column().FillWidth().Children(func() {
		ui.Part("columns")
		ui.Row().FillWidth().Items(ui.Stretch).Children(func() {
			a.agentPickerRail(p, conversation)
			ui.Part("choices")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				if model != nil {
					ui.Part("model")
					a.agentModelList(p, conversation, model, wide)
				}
				if effort != nil && !wide {
					ui.Part("effort")
					a.agentEffortSlider(p, lang, conversation, effort)
				}
			})
			if effort != nil && wide {
				ui.Part("effort-rule")
				ui.Column().Width(1).Shrink(0).Background(tokens.borderSubtle)
				ui.Part("effort")
				a.agentEffortColumn(p, conversation, effort)
			}
		})
		// Modes without icons have their button beside the pill (agentSettingsPills).
		a.agentPickerOptions(conversation, func(setting *agents.ConfigOption) bool {
			return setting == model || setting == effort || setting == mode
		})
		if !agentHasAccess(mode) {
			return
		}
		ui.Part("access-rule")
		ui.Divider().FillWidth().Height(1).Background(tokens.borderSubtle)
		ui.Part("access")
		if !wide {
			a.agentAccessCard(p, conversation, mode)
			return
		}
		ui.Row().FillWidth().PadSides(8, 10, 8, 12).Gap(12).Items(ui.Center).Children(func() {
			ui.Part("text")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() { a.agentAccessText(conversation, mode) })
			ui.Part("segments")
			a.agentAccessSegments(p, conversation, mode, false)
		})
	})
}

// agentPickerOptions declares a pill for every setting the picker has no place of its own for.
func (a *Chat) agentPickerOptions(conversation *Conversation, placed func(*agents.ConfigOption) bool) {
	settings := conversation.transcript.ConfigOptions
	var left []int
	for i := range settings {
		if !placed(&settings[i]) {
			left = append(left, i)
		}
	}
	if len(left) == 0 {
		return
	}
	ui.Part("options-rule")
	ui.Divider().FillWidth().Height(1).Background(a.agentTokens().borderSubtle)
	ui.Part("options")
	ui.Flow().FillWidth().Gap(6).Pad(8).Children(func() {
		for _, i := range left {
			ui.KeyInt(i)
			a.agentSessionOptionPill(a.language(), conversation, &settings[i])
		}
	})
}

// agentPickerRail declares the agents, the conversation's marked; another one goes on in a new
// conversation (switchAgent). One agent alone needs no rail.
func (a *Chat) agentPickerRail(p *Project, conversation *Conversation) {
	tokens, lang := a.agentTokens(), a.language()
	var runnable []agents.CatalogAgent
	for _, agent := range a.agentsView.catalog {
		if agent.MayRun && agent.HasMode("native") && agent.HasForm("conversation") {
			runnable = append(runnable, agent)
		}
	}
	if len(runnable) < 2 {
		return
	}
	button := func(label string) ui.Box {
		return ui.ButtonBase(label).Size(agentPickerRailButton, agentPickerRailButton).Radius(agentRadiusMD).Shrink(0).
			Items(ui.Center).Justify(ui.Center).Tooltip(label).Hover(ui.Look{}.Background(tokens.surfaceHover))
	}
	ui.Part("rail")
	ui.Column().Width(agentPickerRailWidth).Shrink(0).PadY(7).Gap(4).Items(ui.Center).Children(func() {
		ui.Part("agents")
		ui.Scroll().FillWidth().Grow(1).Shrink(1).MinHeight(0).Gap(4).Items(ui.Center).Children(func() {
			for i, agent := range runnable {
				current := agent.Key() == conversation.agent.Key()
				label := agent.DisplayName
				if !current {
					label = i18n.SharedFormat(lang, "desktop.agents.newSession", map[string]string{"agent": agent.DisplayName})
				}
				ui.KeyInt(i)
				ui.Row().FillWidth().Height(agentPickerRailButton).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
					ui.Part("agent")
					pick := button(label).Disabled(!current && !a.canStartConversation(agent))
					pick.Children(func() {
						ui.Icon(a.Icon(agent.Key())).Size(agentPickerRailIcon, agentPickerRailIcon).Color(a.agentBadgeTintOf(agent.Key()).ink)
					})
					if current {
						ui.Part("mark")
						ui.Row().Absolute().Right(0).Top(7).Size(2.5, agentPickerRailButton-14).Radius(1.25).Background(tokens.accent)
					} else if pick.Clicked() {
						ui.After(func() { a.switchAgent(p, conversation, agent) })
					}
				})
			}
		})
		if a.aiWindow != nil {
			ui.Part("manage")
			manage := button(i18n.Shared(lang, "desktop.agents.manage"))
			manage.Children(func() { ui.Icon(icons.Plus).Size(15, 15).Color(tokens.textSecondary) })
			if manage.Clicked() {
				ui.After(func() {
					conversation.settingsOpen = false
					a.performed("agents.manage", SurfaceButton)
					a.host.OpenAIWindow(nil)
				})
			}
		}
	})
	ui.Part("rail-rule")
	ui.Column().Width(1).Shrink(0).Background(tokens.borderSubtle)
}

// agentEffortColumn declares the reasoning efforts under each other, the one shown checked.
func (a *Chat) agentEffortColumn(p *Project, conversation *Conversation, effort *agents.ConfigOption) {
	tokens := a.agentTokens()
	shown := conversation.shownValue(effort)
	ui.Column().Width(agentPickerEffort).Shrink(0).Children(func() {
		ui.Part("heading")
		ui.Row().FillWidth().Height(agentPickerSearchHeight).PadX(12).Items(ui.Center).Children(func() {
			ui.Text(agentSettingHeading(a.language(), effort)).FontSize(12).Color(tokens.textMuted).Ellipsis()
		})
		ui.Divider().FillWidth().Height(1).Background(tokens.borderSubtle)
		ui.Part("values")
		ui.Scroll().Scrollbars().FillWidth().Height(agentPickerListHeight).Pad(5).Gap(agentSettingRowGap).Children(func() {
			for i, value := range effort.Options {
				ui.KeyInt(i)
				row := ui.ButtonBase(agentValueName(value)).FillWidth().Height(28).Shrink(0).PadX(8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
					Tooltip(value.Description).Hover(ui.Look{}.Background(tokens.surfaceHover))
				row.Children(func() {
					ui.Text(agentValueName(value)).FontSize(12).Weight(gfx.WeightMedium).Color(tokens.textPrimary).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
					if value.Value == shown {
						ui.Icon(icons.Check).Size(13, 13).Color(tokens.accentText).Shrink(0)
					}
				})
				if row.Clicked() {
					ui.After(func() { a.setAgentOption(p, conversation, effort.ID, value.Value) })
				}
			}
		})
	})
}
