package agentchat

import (
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// T3 Code-style unified multi-agent model, effort, speed and permissions picker:
//
//   Wide (composer >= 560pt):
//   +------+------------------------+------------------+
//   | ★    | 🔍 Search models...    | Effort    Model  |  43pt header (one continuous rule)
//   | ---- |------------------------+------------------|
//   | [A] | | [A] Model 1  ✓     ☆  | Low              |
//   | [B]  | [A] Model 2         ★  | Medium           |  303pt scrollable body
//   | [C]  | [A] Model 3         ☆  | High          ✓  |
//   |      |                        | Extra            |
//   |  +   |                        |                  |
//   +------+------------------------+------------------+
//   | [ Standard | ⚡ Fast ]         [🛡 Auto ⌃]       |  44pt footer
//   +--------------------------------------------------+
//
//   Narrow (sidebar < 560pt):
//   Same rail + model list on top, same Effort radio column stacked below (no slider),
//   and the same footer bar with the nested Permissions popover at the bottom.
//
// All installed runnable agents share ONE page: clicking another agent in the rail switches the
// visible model tab inside the open picker (never spawns a new window/conversation). On an
// untouched/draft conversation, picking any agent's model switches this page in place.

const (
	// T3 Code's docked picker dimensions: 360 (44 rail + 316 models) + 1 + 192 (effort) = 553pt.
	agentPickerWideWidth     float32 = 552
	agentPickerWideFrom      float32 = 560
	agentPickerNarrowMax     float32 = 360
	agentPickerHeaderHeight  float32 = 43
	agentPickerBodyHeight    float32 = 303
	agentPickerNarrowListH   float32 = 192
	agentPickerNarrowEffortH float32 = 128
	agentPickerRailWidth     float32 = 44
	agentPickerRailButton    float32 = 36
	agentPickerRailIcon      float32 = 19
	agentPickerEffortWidth   float32 = 192

	// T3 Code's nested Permissions popover (w-72 = 288pt).
	agentPermissionsPopoverWidth float32 = 288
	agentAccessSegmentHeight     float32 = 26
	agentAccessTrackPad          float32 = 2
	agentAccessMost                      = 6
)

// agentStarFilledIcon is Lucide's Star rendered solid filled (Stroke == 0 fills the path in Viva).
var agentStarFilledIcon = func() gfx.Icon {
	ic := icons.Star
	ic.Stroke = 0
	return ic
}()

// agentAccessIcon returns the icon representing a permission mode's access level.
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

// agentHasAccess reports whether icons distinguish the mode setting's values.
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

// agentShownMode returns the active ConfigValue of a permission mode option.
func agentShownMode(conversation *Conversation, mode *agents.ConfigOption) agents.ConfigValue {
	if mode == nil {
		return agents.ConfigValue{}
	}
	if at := conversation.shownOptionIndex(mode); at >= 0 {
		return mode.Options[at]
	}
	return agents.ConfigValue{Value: conversation.shownOptionValue(mode)}
}

// agentModeMatchesDefault reports whether the conversation's active permission mode matches the
// user's default start permission setting (in T3 Code, the composer permissions chip hides while
// matching default and lives quietly inside the model picker footer).
func (a *Chat) agentModeMatchesDefault(conversation *Conversation, mode *agents.ConfigOption) bool {
	if mode == nil {
		return true
	}
	shown := agentShownMode(conversation, mode)
	want := a.host.StartPermissions()
	switch want {
	case agents.StartAuto:
		return shown.Access == agents.AccessAuto
	case agents.StartFull:
		return shown.Access == agents.AccessFull
	default:
		// Agent default: matches when the user hasn't overridden the CLI's initial mode.
		if conversation.draft {
			return conversation.draftPickValue("mode", mode.ID) == ""
		}
		return shown.Value == mode.CurrentValue && conversation.picks[mode.ID] == ""
	}
}

// agentPicker declares the unified T3 Code-style picker body.
func (a *Chat) agentPicker(p *Project, conversation *Conversation, wide bool) {
	tokens := a.agentTokens()
	lang := a.language()
	model, effort, mode, speed, extras := a.activePickerOptions(conversation)
	if mode == nil && conversation.draft {
		fallback := a.defaultDraftModeOption(lang)
		mode = &fallback
	}
	searching := strings.TrimSpace(conversation.models.query) != ""
	modelLabel := ""
	if model != nil {
		modelLabel = conversation.shownOptionName(model)
	} else if conversation.transcript.Model != "" {
		modelLabel = conversation.transcript.Model
	} else {
		modelLabel = conversation.agent.DisplayName
	}

	ui.Column().FillWidth().Radius(agentRadiusLG - 1).Clip().Children(func() {
		if wide {
			ui.Part("columns")
			ui.Row().FillWidth().Height(agentPickerHeaderHeight + agentPickerBodyHeight).Items(ui.Stretch).Children(func() {
				if !searching {
					a.agentPickerRail(p, conversation)
				}
				ui.Part("models-col")
				ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Background(tokens.popover).Children(func() {
					a.agentModelList(p, conversation, true)
				})
				ui.Part("effort-rule")
				ui.Column().Width(1).Shrink(0).FillHeight().Background(tokens.borderSubtle)
				ui.Part("effort")
				a.agentEffortColumn(p, conversation, effort, extras, modelLabel, true)
			})
		} else {
			ui.Part("top")
			ui.Row().FillWidth().Height(agentPickerHeaderHeight + agentPickerNarrowListH).Items(ui.Stretch).Children(func() {
				if !searching {
					a.agentPickerRail(p, conversation)
				}
				ui.Part("models-col")
				ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Background(tokens.popover).Children(func() {
					a.agentModelList(p, conversation, false)
				})
			})
			if effort != nil || len(extras) > 0 {
				ui.Divider().FillWidth().Height(1).Background(tokens.borderSubtle)
				ui.Part("effort")
				a.agentEffortColumn(p, conversation, effort, extras, modelLabel, false)
			}
		}

		if speed != nil || mode != nil {
			ui.Divider().FillWidth().Height(1).Background(tokens.borderSubtle)
			ui.Part("footer")
			a.agentPickerFooter(p, conversation, speed, mode)
		}
	})
}

// agentPickerRail declares the T3 Code vertical provider rail: Favorites (★) + divider + all
// runnable agents + bottom pinned '+' button. Clicking an agent switches the visible model tab
// inside this picker instead of opening a new conversation.
func (a *Chat) agentPickerRail(p *Project, conversation *Conversation) {
	tokens, lang := a.agentTokens(), a.language()
	runnable := a.runnableAgents()
	if len(runnable) == 0 && conversation != nil {
		runnable = []agents.CatalogAgent{conversation.agent}
	}
	locked := conversation != nil && !conversation.untouched()
	// When locked to an active conversation's agent, sort the active agent first and disabled
	// agents below, matching T3 Code's sidebarInstanceEntries.
	if locked && len(runnable) > 1 {
		ordered := make([]agents.CatalogAgent, 0, len(runnable))
		for _, ag := range runnable {
			if ag.Key() == conversation.agent.Key() {
				ordered = append(ordered, ag)
			}
		}
		for _, ag := range runnable {
			if ag.Key() != conversation.agent.Key() {
				ordered = append(ordered, ag)
			}
		}
		runnable = ordered
	}

	activeTab := conversation.models.tab
	if activeTab == "" {
		activeTab = conversation.agent.Key()
	}

	railBtn := func(label string, disabled bool) ui.Box {
		btn := ui.ButtonBase(label).Size(agentPickerRailButton, agentPickerRailButton).
			Radius(agentRadiusSM).Shrink(0).Items(ui.Center).Justify(ui.Center).Tooltip(label)
		if disabled {
			return btn.Disabled(true).Opacity(0.45)
		}
		return btn.Hover(ui.Look{}.Background(tokens.surfaceHover))
	}

	ui.Part("rail")
	ui.Column().Width(agentPickerRailWidth).Shrink(0).FillHeight().Background(tokens.sidebar).Items(ui.Center).Children(func() {
		ui.Part("agents")
		ui.Scroll().FillWidth().Grow(1).Shrink(1).MinHeight(0).Pad(4).Gap(4).Items(ui.Center).Children(func() {
			// Favorites tab (★) + divider, matching T3 Code's ModelPickerSidebar.
			favSelected := activeTab == pickerTabFavorites
			favLabel := i18n.Shared(lang, "desktop.agents.picker.favorites")
			ui.Part("favorites")
			ui.Row().FillWidth().Height(agentPickerRailButton).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
				starColor := tokens.textSecondary
				if favSelected {
					starColor = tokens.textPrimary
				}
				ui.Part("btn")
				btn := railBtn(favLabel, false)
				btn.Children(func() {
					ui.Icon(agentStarFilledIcon).Size(17, 17).Color(starColor)
				})
				if favSelected {
					ui.Part("mark")
					ui.Row().Absolute().Right(0).Top(8).Size(3, 20).Radius(1.5).Background(tokens.accent)
				}
				if btn.Clicked() {
					ui.After(func() {
						conversation.models.tab = pickerTabFavorites
						conversation.models.initialized = false
					})
				}
			})
			ui.Part("fav-rule")
			ui.Row().FillWidth().Height(1).Shrink(0).Background(tokens.borderSubtle)

			for i, agent := range runnable {
				selected := activeTab == agent.Key()
				isLockedOut := locked && agent.Key() != conversation.agent.Key()
				label := agent.DisplayName
				if isLockedOut {
					label = i18n.SharedFormat(lang, "desktop.agents.picker.lockedProvider", map[string]string{"agent": agent.DisplayName})
				}
				ui.KeyInt(i)
				ui.Row().FillWidth().Height(agentPickerRailButton).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
					ui.Part("agent")
					pick := railBtn(label, isLockedOut)
					pick.Children(func() {
						ui.Icon(a.Icon(agent.Key())).Size(agentPickerRailIcon, agentPickerRailIcon).Color(a.agentBadgeTintOf(agent.Key()).ink)
					})
					if selected {
						ui.Part("mark")
						ui.Row().Absolute().Right(0).Top(8).Size(3, 20).Radius(1.5).Background(tokens.accent)
					}
					if !isLockedOut && pick.Clicked() {
						target := agent.Key()
						ui.After(func() {
							conversation.models.tab = target
							conversation.models.initialized = false
							a.ensurePickerTabModels(p, conversation)
						})
					}
				})
			}
		})
		if a.aiWindow != nil {
			ui.Part("manage")
			ui.Column().FillWidth().Shrink(0).PadSides(0, 4, 4, 4).Items(ui.Center).Children(func() {
				manage := railBtn(i18n.Shared(lang, "desktop.agents.picker.addProvider"), false)
				manage.Children(func() {
					ui.Icon(icons.Plus).Size(17, 17).Color(tokens.textMuted).
						StateFrom(manage).Hover(ui.Look{}.Color(tokens.textPrimary))
				})
				if manage.Clicked() {
					ui.After(func() {
						conversation.settingsOpen = false
						conversation.permissionsOpen = false
						a.performed("agents.manage", SurfaceButton)
						a.host.OpenAIWindow(nil)
					})
				}
			})
		}
	})
	ui.Part("rail-rule")
	ui.Column().Width(1).Shrink(0).FillHeight().Background(tokens.borderSubtle)
}

// agentEffortColumn declares T3 Code's ComposerEffortColumn: aligned header naming the section
// ("Effort" / "Options") and the selected model short name on the right, followed by radio rows
// for reasoning levels and compact option rows for any extra settings.
func (a *Chat) agentEffortColumn(p *Project, conversation *Conversation, effort *agents.ConfigOption, extras []agents.ConfigOption, modelLabel string, wide bool) {
	tokens, lang := a.agentTokens(), a.language()
	heading := i18n.Shared(lang, "desktop.agents.picker.effortHeading")
	if effort == nil && len(extras) > 0 {
		heading = i18n.Shared(lang, "desktop.agents.picker.optionsHeading")
	}

	col := ui.Column().Background(tokens.elevated)
	if wide {
		col = col.Width(agentPickerEffortWidth).Shrink(0).FillHeight()
	} else {
		col = col.FillWidth().Shrink(0)
	}
	col.Children(func() {
		// Header matches the search input's exact padding & bottom border so one rule spans both.
		padTop, rowH, padBottom := float32(10), float32(32), float32(6)
		if !wide {
			padTop, rowH, padBottom = 8, 26, 5
		}
		ui.Part("heading")
		ui.Column().FillWidth().Shrink(0).PadSides(padTop, 12, 0, 12).Children(func() {
			ui.Row().FillWidth().Height(rowH).PadSides(0, 0, padBottom, 0).Gap(8).Items(ui.Center).Children(func() {
				ui.Text(heading).FontSize(12.5).Weight(gfx.WeightMedium).Color(tokens.textMuted).Shrink(0)
				ui.Spacer()
				if modelLabel != "" {
					ui.Text(modelLabel).FontSize(12).Color(tokens.textMuted).Ellipsis().Shrink(1).MinWidth(0)
				}
			})
			ui.Row().FillWidth().Height(1).Background(tokens.borderSubtle)
		})

		// Body rows.
		bodyPadTop := float32(10)
		if !wide {
			bodyPadTop = 6
		}
		scroll := ui.Scroll().Scrollbars().FillWidth().PadSides(bodyPadTop, 8, 6, 8).Gap(2)
		if wide {
			scroll = scroll.Grow(1).Shrink(1).MinHeight(0)
		} else {
			est := agentEffortListHeight(effort, extras) + bodyPadTop + 6
			scroll = scroll.Height(min(est, agentPickerNarrowEffortH))
		}
		ui.Part("values")
		scroll.Children(func() {
			if effort == nil && len(extras) == 0 {
				ui.Row().FillWidth().Height(30).PadX(8).Items(ui.Center).Children(func() {
					ui.Text(i18n.Shared(lang, "desktop.agents.picker.noEffortLevels")).FontSize(12.5).Color(tokens.textMuted)
				})
				return
			}
			if effort != nil {
				shown := conversation.shownOptionValue(effort)
				defaultBadge := i18n.Shared(lang, "desktop.agents.picker.defaultBadge")
				for i, value := range effort.Options {
					selected := value.Value == shown
					isDefault := value.Value == effort.CurrentValue && shown != effort.CurrentValue
					ui.KeyInt(i)
					row := ui.ButtonBase(agentValueName(value)).FillWidth().Height(30).Shrink(0).
						PadX(8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
						Tooltip(value.Description).Hover(ui.Look{}.Background(tokens.surfaceHover))
					row.Children(func() {
						weight := gfx.WeightRegular
						if selected {
							weight = gfx.WeightMedium
						}
						ui.Text(agentValueName(value)).FontSize(12.5).Weight(weight).Color(tokens.textPrimary).
							Ellipsis().Grow(1).Shrink(1).MinWidth(0)
						if selected {
							ui.Icon(icons.Check).Size(13, 13).Color(tokens.textPrimary).Shrink(0)
						} else if isDefault {
							ui.Text(defaultBadge).FontSize(11).Color(tokens.textMuted).Shrink(0)
						}
					})
					if row.Clicked() {
						opt, val := effort, value.Value
						ui.After(func() { a.setConversationOption(p, conversation, opt, val) })
					}
				}
			}
			if len(extras) > 0 {
				if effort != nil {
					ui.Part("extras-rule")
					ui.Row().FillWidth().Height(1).MarginTop(4).MarginBottom(4).Shrink(0).Background(tokens.borderSubtle)
				}
				ui.Part("extras")
				ui.Column().FillWidth().Gap(2).Children(func() {
					for i := range extras {
						opt := extras[i]
						title := agentSettingHeading(lang, &opt)
						current := conversation.shownOptionName(&opt)
						ui.KeyInt(i)
						row := ui.ButtonBase(title).FillWidth().Shrink(0).PadSides(5, 8, 5, 8).Gap(8).
							Radius(agentRadiusSM).Items(ui.Center).Hover(ui.Look{}.Background(tokens.surfaceHover))
						row.Children(func() {
							ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
								ui.Text(title).FontSize(11).Color(tokens.textMuted).Ellipsis().FillWidth()
								ui.Text(current).FontSize(12.5).Color(tokens.textPrimary).Ellipsis().FillWidth()
							})
							ui.Icon(icons.ChevronRight).Size(13, 13).Color(tokens.textMuted).Shrink(0)
						})
						if row.Clicked() {
							id := opt.ID
							ui.After(func() { conversation.settingsPage = id })
						}
					}
				})
			}
		})
	})
}

func agentEffortListHeight(effort *agents.ConfigOption, extras []agents.ConfigOption) float32 {
	h := float32(0)
	if effort != nil {
		h += float32(len(effort.Options))*30 + float32(max(len(effort.Options)-1, 0))*2
	}
	if len(extras) > 0 {
		if effort != nil {
			h += 9
		}
		h += float32(len(extras))*42 + float32(max(len(extras)-1, 0))*2
	}
	return max(h, 30)
}

// agentPickerFooter declares T3 Code's ComposerPickerFooter: optional speed segmented toggle on
// the left and the Permissions menu button (opening ComposerPermissionsSection) on the right.
func (a *Chat) agentPickerFooter(p *Project, conversation *Conversation, speed, mode *agents.ConfigOption) {
	tokens, lang := a.agentTokens(), a.language()
	ui.Row().FillWidth().Shrink(0).PadSides(8, 12, 8, 12).Gap(8).Items(ui.Center).Background(tokens.elevated).Children(func() {
		if speed != nil && len(speed.Options) >= 2 {
			ui.Part("speed")
			a.agentSpeedSegments(p, conversation, speed)
		}
		ui.Spacer()
		if mode != nil {
			ui.Part("permissions")
			a.agentPermissionsTrigger(p, conversation, mode, lang)
		}
	})
}

// agentSpeedSegments declares T3 Code's compact segmented speed toggle in the picker footer.
func (a *Chat) agentSpeedSegments(p *Project, conversation *Conversation, speed *agents.ConfigOption) {
	tokens := a.agentTokens()
	shown := conversation.shownOptionValue(speed)
	activeBg := tokens.popover
	if a.colors.Dark {
		activeBg = tokens.surfaceActive
	}
	ui.Row().Shrink(0).Pad(agentAccessTrackPad).Radius(agentRadiusMD).Background(tokens.surface2).Items(ui.Center).Children(func() {
		for i, value := range speed.Options {
			name := agentValueName(value)
			checked := value.Value == shown
			isFast := strings.Contains(strings.ToLower(value.Value), "fast") || strings.Contains(strings.ToLower(name), "fast")
			ui.KeyInt(i)
			seg := ui.ButtonBase(name).Height(24).PadX(8).Gap(4).Radius(agentRadiusSM).Shrink(0).
				Items(ui.Center).Justify(ui.Center).Tooltip(value.Description)
			ink := tokens.textMuted
			if checked {
				ink = tokens.textPrimary
				seg = seg.Background(activeBg).Hover(ui.Look{}.Background(activeBg))
			} else {
				seg = seg.Hover(ui.Look{}.Background(tokens.surfaceHover))
			}
			seg.Children(func() {
				if isFast {
					ui.Icon(icons.Zap).Size(11, 11).Color(ink).Shrink(0)
				}
				ui.Text(name).FontSize(11.5).Weight(gfx.WeightMedium).Color(ink).Shrink(0)
			})
			if seg.Clicked() {
				val := value.Value
				ui.After(func() { a.setConversationOption(p, conversation, speed, val) })
			}
		}
	})
}

// agentPermissionsTrigger declares the right-aligned Permissions button in the picker footer and
// its nested T3-style ComposerPermissionsSection popover.
func (a *Chat) agentPermissionsTrigger(p *Project, conversation *Conversation, mode *agents.ConfigOption, lang i18n.Language) {
	tokens := a.agentTokens()
	current := agentShownMode(conversation, mode)
	name := agentValueName(current)
	label := i18n.SharedFormat(lang, "desktop.agents.picker.permissionsLabel", map[string]string{"mode": name})
	open := conversation.permissionsOpen

	btn := ui.ButtonBase(label).Height(28).PadX(8).Gap(6).Radius(agentRadiusSM).Shrink(0).
		Items(ui.Center).Tooltip(current.Description).
		Hover(ui.Look{}.Background(tokens.surfaceHover))
	ink := tokens.textSecondary
	if open {
		ink = tokens.textPrimary
		btn = btn.Background(tokens.surfaceHover)
	}
	btn.Children(func() {
		ui.Icon(agentAccessIcon(current.Access)).Size(13, 13).Color(ink).Shrink(0).
			StateFrom(btn).Hover(ui.Look{}.Color(tokens.textPrimary))
		ui.Text(name).FontSize(12).Weight(gfx.WeightMedium).Color(ink).Ellipsis().Shrink(1).MinWidth(0).
			StateFrom(btn).Hover(ui.Look{}.Color(tokens.textPrimary))
		ui.Icon(icons.ChevronUp).Size(11, 11).Color(tokens.textMuted).Shrink(0)
	})
	if btn.Clicked() {
		ui.After(func() {
			conversation.permissionsOpen = !open
		})
	}
	if !open {
		return
	}
	ui.Part("menu")
	a.agentPermissionsPopover(p, conversation, mode, btn, ui.End)
}

// agentPermissionsPopover declares T3 Code's ComposerPermissionsSection in a crisp popover:
// horizontal icon segmented toggle with live hover preview and fixed 2-line description area, or
// a clean radio list for agents whose modes do not declare Access icons.
func (a *Chat) agentPermissionsPopover(p *Project, conversation *Conversation, mode *agents.ConfigOption, anchor ui.Box, align ui.Align) {
	lang := a.language()
	open := true
	spec := ui.PopoverSpec{
		Side:                components.PopoverTop,
		Align:               align,
		Offset:              6,
		Width:               agentPermissionsPopoverWidth,
		Padding:             0.01,
		ConsumeOutsidePress: true,
		Instant:             true,
	}
	a.agentPopover(anchor, &open, spec, func() {
		if agentHasAccess(mode) {
			a.agentPermissionsSection(p, conversation, mode, func() {
				conversation.permissionsOpen = false
			})
			return
		}
		// Fallback for agents whose permission modes do not carry Access metadata.
		ui.Column().FillWidth().Radius(agentRadiusLG - 1).Clip().Children(func() {
			ui.Part("heading")
			a.agentDockPopupHeading(i18n.Shared(lang, "desktop.agents.picker.permissions"), "")
			ui.Part("page")
			a.agentSettingValues(p, conversation, mode, true, func() {
				conversation.permissionsOpen = false
			})
		})
	})
	if !open {
		conversation.permissionsOpen = false
	}
}

// agentPermissionsSection renders T3 Code's ComposerPermissionsSection: heading, horizontal icon
// toggle with hover preview, and fixed-height 2-line description so hovering never shifts layout.
func (a *Chat) agentPermissionsSection(p *Project, conversation *Conversation, mode *agents.ConfigOption, onPick func()) {
	tokens, lang := a.agentTokens(), a.language()
	active := conversation.shownOptionValue(mode)
	activeBg := tokens.popover
	if a.colors.Dark {
		activeBg = tokens.surfaceActive
	}

	hoveredValue := ""
	ui.Column().FillWidth().Radius(agentRadiusLG-1).Clip().PadSides(8, 10, 8, 10).Gap(8).Children(func() {
		ui.Text(i18n.Shared(lang, "desktop.agents.picker.permissions")).FontSize(11.5).
			Weight(gfx.WeightMedium).Color(tokens.textMuted)

		ui.Part("segments")
		ui.Row().FillWidth().Pad(agentAccessTrackPad).Radius(agentRadiusMD).
			Background(tokens.surface2).Items(ui.Center).Children(func() {
			for i, value := range mode.Options {
				name := agentValueName(value)
				checked := value.Value == active
				ui.KeyInt(i)
				seg := ui.ButtonBase(name).Height(agentAccessSegmentHeight).Grow(1).Shrink(1).MinWidth(0).
					Radius(agentRadiusSM).Items(ui.Center).Justify(ui.Center)
				ink := tokens.textMuted
				if checked {
					ink = tokens.textPrimary
					seg = seg.Background(activeBg).Hover(ui.Look{}.Background(activeBg))
				} else {
					seg = seg.Hover(ui.Look{}.Background(tokens.surfaceHover))
				}
				seg.Children(func() {
					ui.Icon(agentAccessIcon(value.Access)).Size(14, 14).Color(ink).
						StateFrom(seg).Hover(ui.Look{}.Color(tokens.textPrimary))
				})
				if seg.State().Hovered {
					hoveredValue = value.Value
				}
				if seg.Clicked() {
					val := value.Value
					ui.After(func() {
						a.setConversationOption(p, conversation, mode, val)
						if onPick != nil {
							onPick()
						}
					})
				}
			}
		})

		preview := hoveredValue
		if preview == "" {
			preview = active
		}
		shown := agentShownMode(conversation, mode)
		if idx := slices.IndexFunc(mode.Options, func(v agents.ConfigValue) bool { return v.Value == preview }); idx >= 0 {
			shown = mode.Options[idx]
		}
		titleColor := tokens.textPrimary
		if shown.Value != active {
			titleColor = tokens.textSecondary
		}
		ui.Part("text")
		ui.Column().FillWidth().Gap(2).MinHeight(40).Children(func() {
			ui.Text(agentValueName(shown)).FontSize(13).LineHeight(17).Weight(gfx.WeightMedium).
				Color(titleColor).Ellipsis().FillWidth()
			if shown.Description != "" {
				ui.Wrap(shown.Description).FontSize(11.5).LineHeight(16).Color(tokens.textMuted).FillWidth()
			}
		})
	})
}
