package agentchat

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/listfield"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentModelPicker owns only the presentation state of the unified T3-style model picker:
// current rail tab (pickerTabFavorites or an agent key), search filter, resolved rows, virtual
// list scroll state, and active keyboard row.
type agentModelPicker struct {
	tab         string
	query       string
	searched    string
	searchedTab string
	agentKey    string
	activeModel string
	items       []pickerModelItem
	list        ui.ListState
	initialized bool
	loading     bool
	fieldID     gfx.ID
	active      int
}

func (a *Chat) updateAgentModelPicker(conversation *Conversation) {
	st := &conversation.models
	activeTab := st.tab
	if activeTab == "" {
		activeTab = conversation.agent.Key()
		st.tab = activeTab
	}
	modelOpt, _, _, _, _ := a.activePickerOptions(conversation)
	activeModel := conversation.shownOptionValue(modelOpt)
	loading := a.pickerTabLoading(conversation, activeTab)
	if st.initialized && st.searched == st.query && st.searchedTab == activeTab && st.agentKey == conversation.agent.Key() && st.activeModel == activeModel && st.loading == loading {
		return
	}
	st.initialized = true
	st.loading = loading
	st.searched = st.query
	st.searchedTab = activeTab
	st.agentKey = conversation.agent.Key()
	st.activeModel = activeModel
	st.items = a.pickerItemsForTab(conversation, activeTab, st.query)
	st.active = 0
	st.list.ScrollTo(0, ui.ListStart)
	if strings.TrimSpace(st.query) == "" {
		for i, item := range st.items {
			if item.agent.Key() == conversation.agent.Key() && item.value == activeModel && !item.fallback {
				st.active = i
				st.list.ScrollIntoView(i)
				break
			}
		}
	}
}

// agentModelList declares T3 Code's search input header + virtualized model list. Each row
// displays its agent icon on the left, model name + inline checkmark (when active) in the middle,
// and a favorite star toggle on the right (always visible when starred, revealed on hover
// otherwise).
func (a *Chat) agentModelList(p *Project, conversation *Conversation, wide bool) {
	st := &conversation.models
	lang := a.language()
	tokens := a.agentTokens()
	modelOpt, _, _, _, _ := a.activePickerOptions(conversation)
	activeModel := conversation.shownOptionValue(modelOpt)

	ui.Column().FillWidth().FillHeight().Children(func() {
		label := i18n.Shared(lang, "desktop.agents.session.searchModels")
		var field ui.Box
		ui.Part("search")
		ui.Column().FillWidth().Shrink(0).PadSides(10, 12, 0, 12).Children(func() {
			ui.Part("search-row")
			ui.Row().FillWidth().Height(32).PadSides(0, 0, 6, 0).Gap(6).Items(ui.Center).Children(func() {
				ui.Icon(icons.Search).Size(14, 14).Color(tokens.textMuted).Shrink(0)
				ui.Part("search-field")
				field = ui.TextFieldBase(&st.query, label, label).FillWidth().Grow(1).Shrink(1).MinWidth(0).
					Height(24).AutoFocus().FontSize(12.5).LineHeight(18).Color(tokens.textPrimary)
			})
			ruleColor := tokens.borderSubtle
			if field.State().Focused {
				ruleColor = tokens.accent
			}
			ui.Row().FillWidth().Height(1).Background(ruleColor)
		})
		field.OnKey(func(event gfx.KeyEvent) gfx.EventResult { return a.agentModelPickerKey(p, conversation, event) })
		st.fieldID = field.N().ID

		a.updateAgentModelPicker(conversation)

		listHeight := agentPickerNarrowListH
		if wide {
			listHeight = agentPickerBodyHeight
		}

		if len(st.items) == 0 {
			emptyText := i18n.Shared(lang, "desktop.agents.session.noModels")
			switch {
			case strings.TrimSpace(st.query) == "" && st.tab == pickerTabFavorites:
				emptyText = i18n.Shared(lang, "desktop.agents.picker.noFavorites")
			case a.pickerTabLoading(conversation, st.tab):
				emptyText = i18n.Shared(lang, "desktop.agents.picker.loadingModels")
			}
			ui.Part("empty")
			ui.Column().FillWidth().Height(listHeight).Pad(16).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(emptyText).FontSize(12).Color(tokens.textMuted)
			})
			return
		}

		ui.Part("models")
		ui.List(&st.list, len(st.items), func(row ui.ListRow) {
			item := st.items[row.Index]
			chosen := item.agent.Key() == conversation.agent.Key() && ((!item.fallback && item.value == activeModel) || (item.fallback && activeModel == ""))
			fav := !item.fallback && a.isFavoriteModel(item.agent.Key(), item.value)
			inFavoritesTab := strings.TrimSpace(st.query) == "" && st.tab == pickerTabFavorites

			rowBox := ui.Row().FillWidth().MinHeight(32).Shrink(0).Radius(agentRadiusSM).Items(ui.Center).
				PadSides(0, 4, 0, 0).Hover(ui.Look{}.Background(tokens.surfaceHover)).
				HitWith(func() gfx.ID {
					ui.Part("row-hit")
					return ui.ID()
				}(), item.name, gfx.HitOptions{Role: gfx.RoleGroup, SkipTab: true})
			if field.State().Focused && row.Index == st.active {
				rowBox = rowBox.Background(tokens.surfaceHover)
			}
			if row.Index < len(st.items)-1 {
				rowBox = rowBox.MarginBottom(2)
			}
			rowBox.Children(func() {
				ui.Part("pick")
				pick := ui.ButtonBase(item.name).Grow(1).Shrink(1).MinWidth(0).MinHeight(32).
					PadSides(5, 6, 5, 8).Gap(8).Radius(agentRadiusSM).Items(ui.Center).
					Tooltip(item.description)
				pick.Children(func() {
					ui.Icon(a.Icon(item.agent.Key())).Size(15, 15).
						Color(a.agentBadgeTintOf(item.agent.Key()).ink).Shrink(0)
					ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
						ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
							weight := gfx.WeightRegular
							if chosen {
								weight = gfx.WeightMedium
							}
							ui.Text(item.name).FontSize(12.5).LineHeight(17).Weight(weight).
								Color(tokens.textPrimary).Ellipsis().Shrink(1).MinWidth(0)
							if chosen {
								ui.Icon(icons.Check).Size(13, 13).Color(tokens.textPrimary).Shrink(0)
							}
						})
						if item.description != "" {
							ui.Text(item.description).FontSize(11).LineHeight(14.5).Color(tokens.textMuted).
								Ellipsis().FillWidth()
						}
					})
				})
				if pick.Clicked() {
					picked := item
					ui.After(func() { a.pickAgentModel(p, conversation, picked, false) })
				}

				if !item.fallback {
					starLabel := i18n.Shared(lang, "desktop.agents.picker.addFavorite")
					starIcon := icons.Star
					starInk := tokens.textMuted
					if fav {
						starLabel = i18n.Shared(lang, "desktop.agents.picker.removeFavorite")
						starIcon = agentStarFilledIcon
						starInk = tokens.warning
					}
					ui.Part("favorite")
					starBtn := ui.ButtonBase(starLabel+" · "+item.name).Size(24, 24).Shrink(0).Radius(agentRadiusXS).
						Items(ui.Center).Justify(ui.Center).Tooltip(starLabel).
						Hover(ui.Look{}.Background(tokens.surfaceActive))
					if !fav || inFavoritesTab {
						starBtn = starBtn.Opacity(0).StateFrom(rowBox).Hover(ui.Look{}.Opacity(1)).Focus(ui.Look{}.Opacity(1))
					}
					starBtn.Children(func() {
						ui.Icon(starIcon).Size(12.5, 12.5).Color(starInk)
					})
					if starBtn.Clicked() {
						agKey, val := item.agent.Key(), item.value
						ui.After(func() { a.toggleFavoriteModel(agKey, val) })
					}
				}
			})
		}).Scrollbars().PadSides(6, 8, 6, 8).FillWidth().Height(listHeight).Clip()
	})
}

// agentModelPickerKey handles keyboard navigation while typing in the unified model search box.
func (a *Chat) agentModelPickerKey(p *Project, conversation *Conversation, event gfx.KeyEvent) gfx.EventResult {
	if conversation == nil {
		return gfx.EventResult{}
	}
	st := &conversation.models
	if res, stop := listfield.Key(a.host.TextInput(st.fieldID), event); stop {
		return res
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		if conversation.permissionsOpen {
			conversation.permissionsOpen = false
		} else {
			conversation.settingsOpen = false
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if len(st.items) == 0 {
		return gfx.EventResult{}
	}
	switch event.Key {
	case gfx.KeyUp:
		st.active = (st.active - 1 + len(st.items)) % len(st.items)
	case gfx.KeyDown:
		st.active = (st.active + 1) % len(st.items)
	case gfx.KeyEnter:
		if st.active >= 0 && st.active < len(st.items) {
			a.pickAgentModel(p, conversation, st.items[st.active], false)
		}
	default:
		return gfx.EventResult{}
	}
	st.list.ScrollIntoView(st.active)
	return gfx.EventResult{Handled: true, Repaint: true}
}
