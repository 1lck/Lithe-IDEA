package workbench

import (
	"context"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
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

func (a *App) updateAgentModelPicker(p *project, conversation *agentConversation, setting *agents.ConfigOption) {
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
	st.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		indices, err := core.NewClient().RankNames(ctx, query, candidates)
		return func(a *App) {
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

func (a *App) agentModelList(c ui.C, p *project, conversation *agentConversation, model *agents.ConfigOption) {
	st := &conversation.models
	lang := a.language()
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		label := i18n.Shared(lang, "desktop.agents.session.searchModels")
		field := ui.TextField(c.Part("search"), &st.query, label, label).Icon(icons.Search).
			Action(icons.X, i18n.Shared(lang, "native.clearSearch")).FillWidth().AutoFocus()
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
			ui.Text(c, status).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Pad(8)
			return
		}
		ui.List(c.Part("models"), &st.list, len(st.indices), func(row ui.ListRow) {
			value := model.Options[st.indices[row.Index]]
			chosen := value.Value == conversation.shownValue(model)
			button := ui.ButtonBase(row.C, agentValueName(value)).FillWidth().Height(30).PadX(8).Gap(8).Radius(6).Items(ui.Center).
				Tooltip(value.Description).Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
			if field.State().Focused && row.Index == st.active {
				button = button.Background(a.colors.Hover)
			}
			button.Children(func() {
				ui.Text(row.C, agentValueName(value)).FontSize(a.theme.Metrics.FontSizeM).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				if chosen {
					ui.Icon(row.C, icons.Check).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
				}
			})
			if button.Clicked() {
				c.After(func() {
					a.setAgentOption(p, conversation, model.ID, value.Value)
					conversation.settingsOpen = false
				})
			}
		}).Scrollbars().FillWidth().Height(min(float32(len(st.indices))*30, 240))
	})
}

// agentModelPickerKey is the model search field's key handler: Up and Down move the list's keys,
// wrapping at either end, and Enter picks the model they are on. Keys with a modifier and keys an
// input method is composing with stay the field's.
func (a *App) agentModelPickerKey(p *project, conversation *agentConversation, event gfx.KeyEvent) gfx.EventResult {
	st := &conversation.models
	if event.Release || event.Modifiers != 0 || len(st.indices) == 0 || st.loading {
		return gfx.EventResult{}
	}
	if input := a.root.TextInput(app.TextInputContext{ID: st.fieldID}); input != nil && input.Editor != nil && input.Editor.CompositionActive() {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyUp:
		st.active = (st.active - 1 + len(st.indices)) % len(st.indices)
	case gfx.KeyDown:
		st.active = (st.active + 1) % len(st.indices)
	case gfx.KeyEnter:
		if model := conversation.transcript.Setting("model"); model != nil {
			a.setAgentOption(p, conversation, model.ID, model.Options[st.indices[st.active]].Value)
			conversation.settingsOpen = false
		}
	default:
		return gfx.EventResult{}
	}
	st.list.ScrollIntoView(st.active)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (a *App) agentSessionOptionPill(c ui.C, lang i18n.Language, conversation *agentConversation, setting *agents.ConfigOption) {
	tones := a.agentTones()
	heading := agentSettingHeading(lang, setting)
	button := ui.ButtonBase(c, heading).Height(26).PadX(8).Gap(5).Radius(6).Border(1, tones.lineStrong).
		Shrink(1).MinWidth(0).Items(ui.Center).Tooltip(heading).Hover(ui.Look{}.Background(tones.hover))
	button.Children(func() {
		ui.Text(c, agentShownName(conversation, setting)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
		ui.Icon(c, icons.ChevronDown).Size(11, 11).Color(a.colors.Subtle).Shrink(0)
	})
	if button.Clicked() {
		c.After(func() { conversation.settingsPage = setting.ID })
	}
}
