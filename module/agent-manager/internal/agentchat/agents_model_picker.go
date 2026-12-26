package agentchat

import (
	"context"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/listfield"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This state owns only the picker presentation. The generic Core name ranker
// searches opaque backend model names; the view never infers a model's provider
// or permissions from its ID.
type agentModelPicker struct {
	query, searched, optionID string
	options                   []agents.ConfigValue
	indices                   []int
	list                      ui.ListState
	gen                       uint64
	cancel                    context.CancelFunc
	loading, initialized      bool
	failure                   string
	fieldID                   gfx.ID
	active                    int
}

func (a *Chat) updateAgentModelPicker(p *Project, conversation *Conversation, setting *agents.ConfigOption) {
	st := &conversation.models
	if st.initialized && st.searched == st.query && st.optionID == setting.ID && slices.Equal(st.options, setting.Options) {
		return
	}
	st.initialized, st.searched, st.optionID = true, st.query, setting.ID
	st.options = slices.Clone(setting.Options)
	st.gen++
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.indices, st.failure = nil, ""
	st.active = 0
	st.list.ScrollTo(0, ui.ListStart)
	if st.query == "" {
		// Every model is listed in order; the keys start on the one in effect.
		st.loading = false
		for i := range setting.Options {
			st.indices = append(st.indices, i)
		}
		st.active = max(conversation.shownIndex(setting), 0)
		st.list.ScrollIntoView(st.active)
		return
	}
	st.loading = true
	gen, query := st.gen, st.query
	candidates := make([]core.RankCandidate, len(setting.Options))
	for i, option := range setting.Options {
		candidates[i] = core.RankCandidate{Name: agentValueName(option)}
	}
	st.cancel = a.background(p, hostCallTimeout, func(ctx context.Context) func(*Chat) {
		indices, err := core.NewClient().RankNames(ctx, query, candidates)
		return func(a *Chat) {
			if st.gen != gen || st.query != query || !conversation.settingsOpen {
				return
			}
			st.loading, st.cancel = false, nil
			if err != nil {
				// log-exempt: 用户取消：新查询或关闭模型选择器取消旧查询。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("agents_setting", err)
					st.failure = i18n.Shared(a.language(), "desktop.agents.session.searchFailed")
				}
				return
			}
			st.indices = indices
		}
	})
}

func (a *Chat) agentModelList(p *Project, conversation *Conversation, model *agents.ConfigOption) {
	st := &conversation.models
	lang := a.language()
	ui.Column().FillWidth().Children(func() {
		label := i18n.Shared(lang, "desktop.agents.session.searchModels")
		tokens := a.agentTokens()
		var field ui.Box
		ui.Part("search")
		ui.Column().FillWidth().Shrink(0).Children(func() {
			ui.Part("search-row")
			ui.Row().FillWidth().PadSides(7, 10, 7, 10).Gap(6).Items(ui.Center).Children(func() {
				ui.Icon(icons.Search).Size(12, 12).Color(tokens.textMuted).Shrink(0)
				ui.Part("search-field")
				field = ui.TextFieldBase(&st.query, label, label).FillWidth().Height(16.5).AutoFocus().FontSize(12).LineHeight(16.5).Color(tokens.textPrimary)
			})
			ui.Divider().FillWidth().Height(1).Background(tokens.borderSubtle)
		})
		// The field claims Up, Down and Enter, before its caret or the page's routes see them,
		// so the arrows move the list's keys while the user types a filter.
		field.OnKey(func(event gfx.KeyEvent) gfx.EventResult { return a.agentModelPickerKey(p, conversation, event) })
		st.fieldID = field.N().ID
		a.updateAgentModelPicker(p, conversation, model)
		if len(st.indices) == 0 {
			status := i18n.Shared(lang, "desktop.agents.session.noModels")
			if st.loading {
				status = i18n.Shared(lang, "desktop.agents.context.searching")
			} else if st.failure != "" {
				status = st.failure
			}
			ui.Text(status).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Pad(8)
			return
		}
		visibleOptions := make([]agents.ConfigValue, len(st.indices))
		for i, index := range st.indices {
			visibleOptions[i] = model.Options[index]
		}
		listContentHeight := agentModelListHeight(visibleOptions)
		listHeight := min(listContentHeight+10, float32(agentModelListMax))
		listRightPad := float32(5)
		if listContentHeight+10 > float32(agentModelListMax) {
			listRightPad += agentPopupScrollGutter
		}
		ui.Part("models")
		ui.List(&st.list, len(st.indices), func(row ui.ListRow) {
			value := model.Options[st.indices[row.Index]]
			chosen := value.Value == conversation.shownValue(model)
			button := ui.ButtonBase(agentValueName(value)).FillWidth().Shrink(0).PadSides(agentSettingRowPadY, 8, agentSettingRowPadY, 8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
				Tooltip(value.Description).Hover(ui.Look{}.Background(tokens.surfaceHover))
			if field.State().Focused && row.Index == st.active {
				button = button.Background(tokens.surfaceHover)
			}
			if row.Index < len(st.indices)-1 {
				button = button.MarginBottom(2)
			}
			if chosen {
				button = button.Background(tokens.accentSoft).Hover(ui.Look{}.Background(tokens.accentSoft))
			}
			button.Children(func() {
				ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(0).Children(func() {
					ink := tokens.textPrimary
					if chosen {
						ink = a.agentTokens().accentText
					}
					ui.Text(agentValueName(value)).FontSize(12).LineHeight(agentModelTitleLine).Weight(gfx.WeightMedium).Color(ink).Ellipsis().FillWidth()
					if value.Description != "" {
						ui.Text(value.Description).FontSize(11).LineHeight(agentSettingDescLine).Color(tokens.textMuted).Ellipsis().FillWidth()
					}
				})
				if chosen {
					ui.Icon(icons.Check).Size(12, 12).Color(tokens.accentText).Shrink(0)
				}
			})
			if button.Clicked() {
				ui.After(func() {
					a.setAgentOption(p, conversation, model.ID, value.Value)
					conversation.settingsOpen = false
				})
			}
		}).Scrollbars().PadSides(5, listRightPad, 5, 5).FillWidth().Height(listHeight).Clip()
	})
}

func agentModelListHeight(options []agents.ConfigValue) float32 {
	height := float32(0)
	for i, option := range options {
		if i > 0 {
			height += agentSettingRowGap
		}
		height += 2*agentSettingRowPadY + agentModelTitleLine
		if option.Description != "" {
			height += agentSettingDescLine
		}
	}
	return height
}

// agentModelPickerKey is the model search field's key handler: Up and Down move the list's keys,
// wrapping at either end, and Enter picks the model they are on. Keys during IME composition stay
// with the input method, and modified Up/Down restore caret and selection movement inside the
// field while NavigationKeys is active.
func (a *Chat) agentModelPickerKey(p *Project, conversation *Conversation, event gfx.KeyEvent) gfx.EventResult {
	if conversation == nil {
		return gfx.EventResult{}
	}
	st := &conversation.models
	if res, stop := listfield.Key(a.host.TextInput(st.fieldID), event); stop {
		return res
	}
	if len(st.indices) == 0 || st.loading {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyUp:
		st.active = (st.active - 1 + len(st.indices)) % len(st.indices)
	case gfx.KeyDown:
		st.active = (st.active + 1) % len(st.indices)
	case gfx.KeyEnter:
		if model := conversation.transcript.Setting("model"); model != nil && st.active >= 0 && st.active < len(st.indices) {
			if idx := st.indices[st.active]; idx >= 0 && idx < len(model.Options) {
				a.setAgentOption(p, conversation, model.ID, model.Options[idx].Value)
				conversation.settingsOpen = false
			}
		}
	default:
		return gfx.EventResult{}
	}
	st.list.ScrollIntoView(st.active)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (a *Chat) agentSessionOptionPill(lang i18n.Language, conversation *Conversation, setting *agents.ConfigOption) {
	tones := a.agentTones()
	heading := agentSettingHeading(lang, setting)
	button := ui.ButtonBase(heading).Height(26).PadX(8).Gap(5).Radius(6).Border(1, tones.lineStrong).
		Shrink(1).MinWidth(0).Items(ui.Center).Tooltip(heading).Hover(ui.Look{}.Background(tones.hover))
	button.Children(func() {
		ui.Text(agentShownName(conversation, setting)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		ui.Icon(icons.ChevronDown).Size(11, 11).Color(a.colors.Subtle).Shrink(0)
	})
	if button.Clicked() {
		ui.After(func() { conversation.settingsPage = setting.ID })
	}
}
