package aiwindow

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The metrics of the model picker and of the two-pane dialog that curates models per agent.
const (
	// modelPickerWidth and modelPickerHeight are the size of the compact single-source picker.
	modelPickerWidth, modelPickerHeight = 490, 420
	// twoPanePickerWidth and twoPanePickerHeight are the size of the two-pane picker used when an
	// agent has compatible global providers.
	twoPanePickerWidth, twoPanePickerHeight = 680, 440
	// modelPickerInset is how far the picker's content is inset from its surface.
	modelPickerInset = 1
	// modelPickerSearchHeight and modelPickerFootHeight are the strips above and below its list.
	modelPickerSearchHeight, modelPickerFootHeight = 46, 36
	// modelsDialogWidth is the width of the two-pane curator dialog; modelsPaneHeight is the
	// height of its split provider-nav + model-table frame; modelsListMax is kept for shared
	// model list sizing.
	modelsDialogWidth, modelsPaneHeight, modelsListMax = 720, 340, 300
	// modelSidebarWidth is the width of the left clickable provider navigation pane.
	modelSidebarWidth = 204
	// modelHeadingHeight is the height of a provider group heading row.
	modelHeadingHeight = 28
)

// modelPickerField is the model of an agent whose plugin lists models: a button showing the active
// model and opening the picker under it. When compatible global providers exist, the picker opens as
// a two-pane left-provider-nav + right-model-table browser.
func (w *window) modelPickerField(agent Agent, spec agentFieldSpec, label string) {
	m := w.model
	p := &w.pal
	u := &m.agentsUI
	key := fieldKey(agent.Key, spec.op)
	f := u.field(agent.Key, spec.op)
	busy := m.providers.busy(key)
	owner, _ := m.providers.providersAgent(agent.Key)

	value, ink, mono := spec.value, p.fg, true
	globalID := currentGlobalID(owner, m.globalProviders.providers)
	if model, ok := listedModel(owner, spec.value); ok && globalID == "" {
		value, mono = modelTitle(model), model.Name == ""
	} else if owner.Provider != nil && spec.value != "" {
		for _, gp := range m.globalProviders.providers {
			if gp.ID != globalID {
				continue
			}
			for _, mod := range gp.Models {
				if mod.ID == spec.value && mod.Name != "" {
					value, mono = mod.Name, false
					break
				}
			}
		}
	}
	if value == "" {
		value, ink = i18n.Shared(w.lang, "desktop.aiWindow.agents.field.unset"), p.faint
	}
	ui.Part("pick")
	button := w.selectButton(label, value, ink, mono, busy, f.problem != "")
	clicked := button.Clicked()
	wasOpen := u.picking == key
	if wasOpen {
		w.modelPickList(button, agent, owner, spec, f)
	}
	if clicked && !wasOpen {
		ui.After(func() {
			u.picking, f.problem = key, ""
			u.picker = modelPicker{}
		})
	}
}

// modelPickList hangs the model picker under anchor while u.picking names the field: the two-pane
// browser when the agent has compatible global providers, else the compact list of its own models.
// A pick that ends the picker, or a press outside it, clears u.picking.
func (w *window) modelPickList(anchor ui.Box, agent Agent, owner agents.ProvidersAgent, spec agentFieldSpec, f *agentField) {
	m := w.model
	u := &m.agentsUI
	if u.picking != fieldKey(agent.Key, spec.op) {
		return
	}
	open := true
	width := float32(modelPickerWidth)
	hasGlobal := hasCompatibleGlobalModels(owner, m.globalProviders.providers)
	if hasGlobal {
		width = twoPanePickerWidth
	}
	ui.Part("list")
	ui.Popover(anchor, &open, ui.PopoverSpec{Align: ui.Start, Offset: 4, Width: width, Padding: modelPickerInset, ConsumeOutsidePress: true}, func() {
		ui.Part("picker")
		if hasGlobal {
			w.modelPickerTwoPane(agent, owner, spec, f)
		} else {
			w.modelPickerSingle(agent, owner, spec, f)
		}
	})
	if !open {
		u.picking = ""
	}
}

// modelPickerSingle is the compact single-column picker used when an agent only has built-in
// listed models and no compatible global providers.
func (w *window) modelPickerSingle(agent Agent, owner agents.ProvidersAgent, spec agentFieldSpec, f *agentField) {
	m := w.model
	p := &w.pal
	u := &m.agentsUI
	picker := &u.picker
	rows := modelRows(owner, picker.query, true)
	var pickedRow *modelRow
	ui.Column().Width(modelPickerWidth - 2*modelPickerInset).Height(modelPickerHeight).Children(func() {
		ui.Part("searchBar")
		ui.Row().FillWidth().Height(modelPickerSearchHeight).Shrink(0).PadX(10).Items(ui.Center).Children(func() {
			ui.Part("search")
			w.modelSearch(&picker.query, true)
		})
		ui.Part("above")
		w.rule()
		if len(rows) == 0 {
			w.modelEmptyState(picker.query)
		} else {
			picker.list.Header = func(i int) bool { return i >= 0 && i < len(rows) && rows[i].isHead }
			picker.list.Label = func(i int) string {
				if i < 0 || i >= len(rows) || rows[i].isHead {
					return ""
				}
				return modelTitle(rows[i].model)
			}
			focused := picker.list.HasFocus()
			ui.Part("models")
			ui.List(&picker.list, len(rows), func(r ui.ListRow) {
				row := rows[r.Index]
				if row.isHead {
					w.modelHeading(r, row)
					return
				}
				w.modelPickRow(r, row, focused)
				if r.Element.Clicked() {
					cp := row
					pickedRow = &cp
				}
			}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 4, 4, 4).Label(i18n.Shared(w.lang, "desktop.aiWindow.providers.model"))
			if i, ok := picker.list.Submitted(); ok && i >= 0 && i < len(rows) && !rows[i].isHead {
				cp := rows[i]
				pickedRow = &cp
			}
		}
		if modelListed(owner) {
			ui.Part("below")
			w.rule()
			ui.Part("foot")
			ui.Row().FillWidth().Height(modelPickerFootHeight).Shrink(0).PadSides(0, 6, 0, 12).Gap(8).Items(ui.Center).Children(func() {
				shown, total := shownModels(owner)
				ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
					"shown": strconv.Itoa(shown), "total": strconv.Itoa(total),
				})).FontSize(11.5).Color(p.faint).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				ui.Part("manage")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.manage"), icons.Settings, buttonGhost, false) {
					key := agent.Key
					ui.After(func() { m.openModels(key) })
				}
			})
		}
	})
	w.applyPickedModel(agent.Key, spec, f, pickedRow)
}

// modelPickerTwoPane is the two-pane picker opened when an agent has compatible global providers:
// a left clickable provider sidebar narrows the right structured model table to one provider at a
// time, or shows collapsible provider groups under "All providers".
func (w *window) modelPickerTwoPane(agent Agent, owner agents.ProvidersAgent, spec agentFieldSpec, f *agentField) {
	m := w.model
	p := &w.pal
	u := &m.agentsUI
	picker := &u.picker

	groups, shownAll, totalAll := agentProviderGroups(owner, m.globalProviders.providers, modelBrowserFilter{
		query:                    picker.query,
		onlyShown:                true,
		includeCurrentWhenHidden: true,
		includeBuiltin:           !owner.HideBuiltinModels,
	})
	// Reset selection if the previously selected provider disappeared after a filter toggle.
	if picker.selectedGroup != "" && !hasProviderGroup(groups, picker.selectedGroup) {
		picker.selectedGroup = ""
	}
	rows := flattenProviderGroups(groups, picker.selectedGroup, picker.collapsed)

	var pickedRow *modelRow
	ui.Column().Width(twoPanePickerWidth - 2*modelPickerInset).Height(twoPanePickerHeight).Children(func() {
		ui.Part("searchBar")
		ui.Row().FillWidth().Height(modelPickerSearchHeight).Shrink(0).PadX(10).Children(func() {
			ui.Part("search")
			w.modelSearch(&picker.query, true)
		})
		ui.Part("above")
		w.rule()
		ui.Part("split")
		ui.Row().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			// Left clickable provider navigation sidebar.
			ui.Part("left")
			ui.Column().Width(modelSidebarWidth - 12).FillHeight().Shrink(0).Background(p.card2).Children(func() {
				ui.List(&picker.leftList, len(groups)+1, func(r ui.ListRow) {
					if r.Index == 0 {
						w.pickerProviderNavRow(r, i18n.Shared(w.lang, "desktop.aiWindow.models.allProviders"), nil, "", true, countVisibleRows(groups), picker.selectedGroup == "", func() {
							picker.selectedGroup = ""
						})
						return
					}
					g := groups[r.Index-1]
					name := w.groupDisplayName(g)
					key := g.key
					w.pickerProviderNavRow(r, name, g.icon, g.iconPath, false, len(g.rows), picker.selectedGroup == key, func() {
						picker.selectedGroup = key
					})
				}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 4, 4, 4).Label(i18n.Shared(w.lang, "desktop.aiWindow.models.tableProvider"))
			})
			ui.Part("divider")
			ui.Column().Width(1).FillHeight().Shrink(0).Background(p.line)
			// Right structured model table.
			ui.Part("right")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
				showProviderCol := picker.selectedGroup == ""
				w.modelTableHeader(showProviderCol, true, false)
				if len(rows) == 0 {
					w.modelEmptyState(picker.query)
					return
				}
				picker.list.Header = func(i int) bool { return i >= 0 && i < len(rows) && rows[i].isHead }
				picker.list.Label = func(i int) string {
					if i < 0 || i >= len(rows) || rows[i].isHead {
						return ""
					}
					return modelTitle(rows[i].model)
				}
				focused := picker.list.HasFocus()
				ui.Part("models")
				ui.List(&picker.list, len(rows), func(r ui.ListRow) {
					row := rows[r.Index]
					if row.isHead {
						gkey := row.groupKey
						w.collapsibleGroupHeading(r, row, picker.collapsed[gkey], func() {
							if picker.collapsed == nil {
								picker.collapsed = map[string]bool{}
							}
							picker.collapsed[gkey] = !picker.collapsed[gkey]
						})
						return
					}
					w.modelPickTableRow(r, row, showProviderCol, focused)
					if r.Element.Clicked() {
						cp := row
						pickedRow = &cp
					}
				}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 4, 4, 4).Label(i18n.Shared(w.lang, "desktop.aiWindow.providers.model"))
				if i, ok := picker.list.Submitted(); ok && i >= 0 && i < len(rows) && !rows[i].isHead {
					cp := rows[i]
					pickedRow = &cp
				}
			})
		})
		ui.Part("below")
		w.rule()
		ui.Part("foot")
		ui.Row().FillWidth().Height(modelPickerFootHeight).Shrink(0).PadSides(0, 6, 0, 12).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
				"shown": strconv.Itoa(shownAll), "total": strconv.Itoa(totalAll),
			})).FontSize(11.5).Color(p.faint).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			ui.Part("manage")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.manage"), icons.Settings, buttonGhost, false) {
				key := agent.Key
				ui.After(func() { m.openModels(key) })
			}
		})
	})
	w.applyPickedModel(agent.Key, spec, f, pickedRow)
}

// applyPickedModel takes the row the user picked: a global provider's model through Core's global
// apply, an agent's own model through the Providers page's change. The row in use is the row of the
// provider and model the agent uses now: a model of another provider keeps its own ID and is still
// another choice, so the provider changes with it.
func (w *window) applyPickedModel(agentKey string, spec agentFieldSpec, f *agentField, pickedRow *modelRow) {
	if pickedRow == nil {
		return
	}
	m := w.model
	u := &m.agentsUI
	chosenRow := *pickedRow
	chosen := spec.chosen
	ui.After(func() {
		u.picking = ""
		if chosenRow.globalProviderID != "" {
			m.applyGlobalModel(agentKey, chosenRow.globalProviderID, chosenRow.model.ID)
			return
		}
		f.problem = m.chooseBuiltinModel(agentKey, chosenRow.model, chosen)
	})
}

func (w *window) modelEmptyState(query string) {
	p := &w.pal
	text := i18n.Shared(w.lang, "desktop.aiWindow.models.noneShown")
	if query != "" {
		text = i18n.SharedFormat(w.lang, "desktop.aiWindow.models.noMatch", map[string]string{"query": query})
	}
	ui.Part("none")
	ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadX(24).Center().Children(func() {
		ui.Wrap(text).FontSize(12).Color(p.muted).LineHeight(18).TextCenter()
	})
}

// modelSearch is the field whose text narrows a list of models, with a button that clears it.
func (w *window) modelSearch(query *string, autoFocus bool) {
	w.searchBox(query, searchBoxSpec{label: i18n.Shared(w.lang, "desktop.aiWindow.models.search"), autoFocus: autoFocus})
}

// modelHeading is the compact heading row used in the single-source picker.
func (w *window) modelHeading(r ui.ListRow, row modelRow) {
	p := &w.pal
	name := row.heading
	if row.unnamed {
		name = i18n.Shared(w.lang, "desktop.aiWindow.models.noProvider")
	}
	r.Element.Height(24).PadSides(0, 10, 0, 10).Gap(6).Background(p.card).Items(ui.Center).Children(func() {
		ui.Text(name).FontSize(11).Weight(gfx.WeightMedium).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
		if row.isGlobalHead {
			ui.Part("global")
			w.tag(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.globalTag"), tagPlain)
		}
	})
}

// collapsibleGroupHeading is a clickable collapsible section header inside the right model table
// when "All providers" is active.
func (w *window) collapsibleGroupHeading(r ui.ListRow, row modelRow, collapsed bool, onToggle func()) {
	p := &w.pal
	name := row.heading
	if row.unnamed {
		name = i18n.Shared(w.lang, "desktop.aiWindow.models.noProvider")
	}
	chevron := icons.ChevronDown
	if collapsed {
		chevron = icons.ChevronRight
	}
	count := strconv.Itoa(row.shownCount) + " / " + strconv.Itoa(row.totalCount)
	r.Element.Height(modelHeadingHeight).PadSides(2, 6, 2, 4).Background(p.card).Items(ui.Center).Children(func() {
		btn := ui.ButtonBase(name).FillWidth().Height(24).PadSides(0, 6, 0, 4).Gap(6).Radius(5).Justify(ui.Start).Items(ui.Center).
			Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
		btn.Children(func() {
			ui.Icon(chevron).Size(12, 12).Color(p.faint).Shrink(0)
			if row.isGlobalHead {
				w.renderProviderIcon(name, row.providerIcon, row.iconPath, gfx.Icon{}, 16, false)
			} else {
				ui.Icon(icons.Cpu).Size(13, 13).Color(p.muted).Shrink(0)
			}
			ui.Text(name).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0)
			ui.Text(count).FontSize(11).Color(p.faint).Shrink(0)
		})
		if btn.Clicked() {
			ui.After(onToggle)
		}
	})
}

// modelTableHeader draws the subtle column headers above the right-pane model table.
func (w *window) modelTableHeader(showProvider, showProtocol, showCheckbox bool) {
	p := &w.pal
	gutterW := float32(16)
	if showCheckbox {
		gutterW = 20
	}
	ui.Part("tableHead")
	ui.Row().FillWidth().Height(26).Shrink(0).PadSides(0, 10, 0, 10).Gap(8).Background(p.card2).Items(ui.Center).Children(func() {
		ui.Row().Width(gutterW).Shrink(0)
		ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.models.tableModel")).FontSize(11).Weight(gfx.WeightMedium).Color(p.faint).Grow(1).Shrink(1).MinWidth(0)
		if showProvider {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.models.tableProvider")).FontSize(11).Weight(gfx.WeightMedium).Color(p.faint).Width(88).Shrink(0)
		}
		ui.Row().Width(48).Shrink(0).Justify(ui.End).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.models.tableContext")).FontSize(11).Weight(gfx.WeightMedium).Color(p.faint)
		})
		if showProtocol {
			ui.Row().Width(66).Shrink(0)
		}
	})
	w.rule()
}

// modelPickRow is a model in the compact single-source picker.
func (w *window) modelPickRow(r ui.ListRow, row modelRow, listFocused bool) {
	p := &w.pal
	model := row.model
	r.Element.PadSides(7, 10, 7, 10).Gap(8).Radius(6).Items(ui.Start).Hover(ui.Look{}.Background(p.pill))
	if listFocused && r.Current() {
		r.Element.Background(p.sel)
	}
	r.Element.Children(func() {
		ui.Part("check")
		ui.Row().Size(14, 18).Shrink(0).Center().Children(func() {
			if row.current {
				ui.Icon(icons.Check).Size(13, 13).Color(p.accent)
			}
		})
		ui.Part("body")
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Part("title")
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				weight := float32(0)
				if row.current {
					weight = gfx.WeightMedium
				}
				text := ui.Text(modelTitle(model)).FontSize(13).Weight(weight).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
				if model.Name == "" {
					text.Mono().FontSize(12.5)
				}
				if row.current && !model.Shown {
					ui.Part("hidden")
					w.tag(i18n.Shared(w.lang, "desktop.aiWindow.models.hiddenTag"), tagFaint)
				}
				ui.Spacer()
				if model.ContextWindow > 0 {
					ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.context", map[string]string{"size": compact(uint64(model.ContextWindow))})).
						FontSize(11).Color(p.faint).Shrink(0)
				}
			})
			if model.Description != "" {
				ui.Text(model.Description).FontSize(11.5).LineHeight(16).Color(p.muted).MaxLines(2).EllipsisTooltip(true).FillWidth()
			}
		})
	})
}

// modelPickTableRow is a structured table row in the two-pane picker: active check, model title,
// optional provider name, compact context window, and protocol badge.
func (w *window) modelPickTableRow(r ui.ListRow, row modelRow, showProvider, listFocused bool) {
	p := &w.pal
	model := row.model
	r.Element.Height(36).PadSides(0, 8, 0, 8).Gap(8).Radius(6).Items(ui.Center).Hover(ui.Look{}.Background(p.pill))
	if listFocused && r.Current() {
		r.Element.Background(p.sel)
	}
	r.Element.Children(func() {
		ui.Part("check")
		ui.Row().Size(16, 16).Shrink(0).Center().Children(func() {
			if row.current {
				ui.Icon(icons.Check).Size(13, 13).Color(p.accent)
			}
		})
		ui.Part("body")
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
			weight := float32(0)
			if row.current {
				weight = gfx.WeightMedium
			}
			text := ui.Text(modelTitle(model)).FontSize(12.5).Weight(weight).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			if model.Name == "" {
				text.Mono().FontSize(12)
			}
			if row.current && !model.Shown {
				ui.Part("hidden")
				w.tag(i18n.Shared(w.lang, "desktop.aiWindow.models.hiddenTag"), tagFaint)
			}
		})
		if showProvider {
			prov := row.providerName
			if prov == "" {
				prov = i18n.Shared(w.lang, "desktop.aiWindow.models.noProvider")
			}
			ui.Text(prov).FontSize(11.5).Color(p.muted).Ellipsis().Width(88).Shrink(0)
		}
		ctxText := ""
		if model.ContextWindow > 0 {
			ctxText = compact(uint64(model.ContextWindow))
		}
		ui.Row().Width(48).Shrink(0).Justify(ui.End).Items(ui.Center).Children(func() {
			if ctxText != "" {
				ui.Text(ctxText).FontSize(11).Color(p.faint)
			}
		})
		ui.Part("wire")
		ui.Row().Width(66).Shrink(0).Justify(ui.End).Items(ui.Center).Children(func() {
			if row.globalWire != "" {
				w.tag(w.wireProtocolShortLabel(row.globalWire), tagFaint)
			}
		})
	})
}

// pickerProviderNavRow draws one clickable provider row in the two-pane picker's left sidebar.
func (w *window) pickerProviderNavRow(r ui.ListRow, name string, iconSpec *agents.GlobalIcon, iconPath string, isAll bool, count int, selected bool, onSelect func()) {
	p := &w.pal
	bg := gfx.Color{}
	weight := float32(0)
	ink := p.fg2
	if selected {
		bg = p.sel
		weight = gfx.WeightMedium
		ink = p.fg
	}
	r.Element.Height(32).PadSides(2, 4, 2, 4).Items(ui.Center).Children(func() {
		btn := ui.ButtonBase(name).FillWidth().Height(28).PadSides(0, 8, 0, 8).Gap(7).Radius(6).
			Background(bg).Items(ui.Center).
			Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
		btn.Children(func() {
			if isAll {
				ui.Icon(icons.Layers).Size(14, 14).Color(p.muted).Shrink(0)
			} else if iconSpec != nil || iconPath != "" {
				w.renderProviderIcon(name, iconSpec, iconPath, gfx.Icon{}, 16, false)
			} else {
				ui.Icon(icons.Cpu).Size(14, 14).Color(p.muted).Shrink(0)
			}
			ui.Text(name).FontSize(12.5).Weight(weight).Color(ink).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			ui.Text(strconv.Itoa(count)).FontSize(11).Color(p.faint).Shrink(0)
		})
		if btn.Clicked() {
			ui.After(onSelect)
		}
	})
}

// triStateCheckbox renders a crisp 16x16 checkbox supporting checked, indeterminate (minus), and
// unchecked states.
func (w *window) triStateCheckbox(checked, partial bool, label string, disabled bool) bool {
	p := &w.pal
	btn := ui.ButtonBase(label).Size(22, 22).Shrink(0).Radius(5).Center().
		Disabled(disabled).
		Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
	btn.Children(func() {
		box := ui.Row().Size(16, 16).Shrink(0).Radius(4).Center()
		if checked || partial {
			box = box.Background(p.accent)
		} else {
			box = box.Background(p.card).Border(1, p.line)
		}
		box.Children(func() {
			if checked {
				ui.Icon(icons.Check).Size(11, 11).Color(p.accentFg)
			} else if partial {
				ui.Icon(icons.Minus).Size(11, 11).Color(p.accentFg)
			}
		})
	})
	return !disabled && btn.Clicked()
}

// modelsDialog is the two-pane curator dialog that lets the user select which global-provider and
// built-in models appear in this agent's model list, without affecting any other agent.
func (w *window) modelsDialog() {
	m := w.model
	p := &w.pal
	d := &m.agentsUI.models
	pr := &m.providers
	owner, _ := pr.providersAgent(d.agent)
	agentName := m.agentName(d.agent)
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.manageTitle", map[string]string{"agent": agentName})

	hasGlobal := hasCompatibleGlobalModels(owner, m.globalProviders.providers)
	hasBuiltin := modelListed(owner)
	showBuiltinOn := pr.switchOn(hideBuiltinItem(d.agent), !owner.HideBuiltinModels)
	includeBuiltin := hasBuiltin && showBuiltinOn

	groups, shownAll, totalAll := agentProviderGroups(owner, m.globalProviders.providers, modelBrowserFilter{
		query:                    d.query,
		onlyShown:                d.filterShown,
		includeCurrentWhenHidden: false,
		onlyTickedGlobal:         d.onlySelectedGlobal,
		includeBuiltin:           includeBuiltin,
	})
	if d.selectedGroup != "" && !hasProviderGroup(groups, d.selectedGroup) {
		d.selectedGroup = ""
	}
	rows := flattenProviderGroups(groups, d.selectedGroup, d.collapsed)
	scopeGroups := groups
	if d.selectedGroup != "" {
		scopeGroups = nil
		for _, g := range groups {
			if g.key == d.selectedGroup {
				scopeGroups = []providerGroup{g}
				break
			}
		}
	}
	scopeShown, scopeTotal := 0, 0
	for _, g := range scopeGroups {
		scopeShown += g.shown
		scopeTotal += g.total
	}
	scopeHidden := scopeTotal - scopeShown
	batch := pr.busy(showModelsItem(d.agent))

	ui.Modal(&d.open, title, ui.ModalSpec{Width: modelsDialogWidth}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			ui.Part("texts")
			ui.Column().FillWidth().Gap(2).Children(func() {
				subtitle := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.perAgentScopeHint", map[string]string{"agent": agentName})
				ui.Wrap(subtitle).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
				if owner.Supports(agents.ProviderOpSetModelMenu) {
					ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.models.menuFollows")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
				}
			})
			if hasBuiltin {
				ui.Part("builtinToggle")
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					show := showBuiltinOn
					label := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.showBuiltin", map[string]string{"agent": agentName})
					if w.toggle(&show, label, pr.busy(hideBuiltinItem(d.agent))) {
						agent := d.agent
						hide := !show
						ui.After(func() { m.setHideBuiltinModels(agent, hide) })
					}
					ui.Text(label).FontSize(12.5).Color(p.fg2)
				})
			}
			if pr.notice != "" {
				ui.Part("notice")
				w.noticeBanner(pr.notice, func() { pr.notice = "" })
			}
			// Search + All/Shown segmented filter + count bar.
			ui.Part("bar")
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Part("search")
				w.modelSearch(&d.query, false)
				ui.Part("filter")
				w.modelFilterPills(&d.filterShown)
				ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
					"shown": strconv.Itoa(shownAll), "total": strconv.Itoa(totalAll),
				})).FontSize(11.5).Color(p.faint).Shrink(0)
			})
			// Two-pane split card: left clickable provider nav + right structured model table.
			ui.Part("frame")
			ui.Row().FillWidth().Height(modelsPaneHeight).Shrink(0).Radius(10).Border(1, p.line).Background(p.card).Children(func() {
				// Left provider sidebar with tri-state checkboxes.
				ui.Part("left")
				ui.Column().Width(modelSidebarWidth).FillHeight().Shrink(0).Background(p.card2).Children(func() {
					ui.List(&d.leftList, len(groups)+1, func(r ui.ListRow) {
						if r.Index == 0 {
							allChecked := totalAll > 0 && shownAll == totalAll
							allPartial := shownAll > 0 && shownAll < totalAll
							allLabel := i18n.Shared(w.lang, "desktop.aiWindow.models.allProviders")
							toggleLabel := i18n.Shared(w.lang, "desktop.aiWindow.models.toggleAllProviders")
							w.curatorProviderNavRow(r, allLabel, nil, "", true, shownAll, totalAll, d.selectedGroup == "", allChecked, allPartial, toggleLabel, batch || totalAll == 0,
								func() { d.selectedGroup = "" },
								func() {
									agent := d.agent
									target := !allChecked
									gs := append([]providerGroup(nil), groups...)
									m.setGroupsModelsShown(agent, gs, target)
								})
							return
						}
						g := groups[r.Index-1]
						name := w.groupDisplayName(g)
						key := g.key
						checked := g.total > 0 && g.shown == g.total
						partial := g.shown > 0 && g.shown < g.total
						toggleLabel := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.toggleProvider", map[string]string{"provider": name})
						w.curatorProviderNavRow(r, name, g.icon, g.iconPath, false, g.shown, g.total, d.selectedGroup == key, checked, partial, toggleLabel, batch,
							func() { d.selectedGroup = key },
							func() {
								agent := d.agent
								grp := g
								m.setGroupModelsShown(agent, grp, !checked)
							})
					}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 4, 4, 4).Label(i18n.Shared(w.lang, "desktop.aiWindow.models.tableProvider"))
				})
				ui.Part("divider")
				ui.Column().Width(1).FillHeight().Shrink(0).Background(p.line)
				// Right structured model table.
				ui.Part("right")
				ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
					showProviderCol := d.selectedGroup == ""
					w.modelTableHeader(showProviderCol, hasGlobal, true)
					if len(rows) == 0 {
						w.modelEmptyState(d.query)
						return
					}
					d.list.Header = func(i int) bool { return i >= 0 && i < len(rows) && rows[i].isHead }
					d.list.Label = func(i int) string {
						if i < 0 || i >= len(rows) || rows[i].isHead {
							return ""
						}
						return modelTitle(rows[i].model)
					}
					ui.Part("models")
					ui.List(&d.list, len(rows), func(r ui.ListRow) {
						row := rows[r.Index]
						if row.isHead {
							gkey := row.groupKey
							w.collapsibleGroupHeading(r, row, d.collapsed[gkey], func() {
								if d.collapsed == nil {
									d.collapsed = map[string]bool{}
								}
								d.collapsed[gkey] = !d.collapsed[gkey]
							})
							return
						}
						w.modelCurateTableRow(r, d.agent, row, showProviderCol, hasGlobal)
					}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 4, 4, 4).Label(i18n.Shared(w.lang, "desktop.aiWindow.providers.model"))
				})
			})
			// Bottom toggles and bulk Hide all / Show all actions.
			ui.Part("bottomBar")
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				if hasGlobal {
					ui.Part("onlySelected")
					only := d.onlySelectedGlobal
					if ui.Checkbox(&only, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.onlySelectedModels")).Changed() {
						d.onlySelectedGlobal = only
					}
				}
				ui.Spacer()
				ui.Part("hideAll")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.hideAll"), icons.EyeOff, buttonGhost, scopeShown == 0 || batch) {
					agent := d.agent
					gs := append([]providerGroup(nil), scopeGroups...)
					ui.After(func() { m.setGroupsModelsShown(agent, gs, false) })
				}
				ui.Part("showAll")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.showAll"), icons.Eye, buttonAction, scopeHidden == 0 || batch) {
					agent := d.agent
					gs := append([]providerGroup(nil), scopeGroups...)
					ui.After(func() { m.setGroupsModelsShown(agent, gs, true) })
				}
			})
		})
	}, func() {
		ui.Part("done")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.done"), gfx.Icon{}, buttonPrimary, false) {
			ui.After(func() { d.open = false })
		}
	})
}

func (w *window) modelFilterPills(onlyShown *bool) {
	p := &w.pal
	ui.Row().Shrink(0).Radius(7).Border(1, p.line).Background(p.card2).Pad(2).Gap(2).Items(ui.Center).Children(func() {
		pill := func(part, text string, active bool, onClick func()) {
			ui.Part(part)
			bg := gfx.Color{}
			ink := p.muted
			weight := float32(0)
			if active {
				bg = p.card
				ink = p.fg
				weight = gfx.WeightMedium
			}
			btn := ui.ButtonBase(text).Height(22).PadX(8).Radius(5).Background(bg).Center().
				Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
			btn.Children(func() {
				ui.Text(text).FontSize(11.5).Weight(weight).Color(ink)
			})
			if btn.Clicked() {
				ui.After(onClick)
			}
		}
		pill("all", i18n.Shared(w.lang, "desktop.aiWindow.models.filterAll"), !*onlyShown, func() { *onlyShown = false })
		pill("shown", i18n.Shared(w.lang, "desktop.aiWindow.models.filterShown"), *onlyShown, func() { *onlyShown = true })
	})
}

// curatorProviderNavRow draws one left-sidebar provider item with a clickable selection area and
// an independent right-side tri-state checkbox.
func (w *window) curatorProviderNavRow(
	r ui.ListRow,
	name string,
	iconSpec *agents.GlobalIcon,
	iconPath string,
	isAll bool,
	shown, total int,
	selected, checked, partial bool,
	toggleLabel string,
	disabled bool,
	onSelect, onToggle func(),
) {
	p := &w.pal
	bg := gfx.Color{}
	weight := float32(0)
	ink := p.fg2
	if selected {
		bg = p.sel
		weight = gfx.WeightMedium
		ink = p.fg
	}
	count := strconv.Itoa(shown) + "/" + strconv.Itoa(total)
	r.Element.Height(34).PadSides(2, 4, 2, 4).Gap(4).Radius(6).Background(bg).Items(ui.Center).Children(func() {
		ui.Part("select")
		btn := ui.ButtonBase(name).Grow(1).Shrink(1).MinWidth(0).Height(28).PadSides(0, 6, 0, 6).Gap(6).Radius(5).Items(ui.Center).
			Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
		btn.Children(func() {
			if isAll {
				ui.Icon(icons.Layers).Size(14, 14).Color(p.muted).Shrink(0)
			} else if iconSpec != nil || iconPath != "" {
				w.renderProviderIcon(name, iconSpec, iconPath, gfx.Icon{}, 16, false)
			} else {
				ui.Icon(icons.Cpu).Size(14, 14).Color(p.muted).Shrink(0)
			}
			ui.Text(name).FontSize(12.5).Weight(weight).Color(ink).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			ui.Text(count).FontSize(11).Color(p.faint).Shrink(0)
		})
		if btn.Clicked() {
			ui.After(onSelect)
		}
		ui.Part("toggle")
		if w.triStateCheckbox(checked, partial, toggleLabel, disabled) {
			ui.After(onToggle)
		}
	})
}

// modelCurateTableRow is one model row in the two-pane curator's right-hand table.
func (w *window) modelCurateTableRow(r ui.ListRow, agent string, row modelRow, showProvider, showProtocol bool) {
	p := &w.pal
	pr := &w.model.providers
	model := row.model

	var item string
	if row.globalProviderID != "" {
		item = globalModelItem(agent, globalModelKey(row.globalProviderID, model.ID))
	} else {
		item = modelItem(agent, model.ID)
	}
	on := pr.switchOn(item, model.Shown)
	busy := pr.busy(item) || pr.busy(showModelsItem(agent))

	r.Element.Height(38).PadSides(0, 8, 0, 8).Gap(8).Radius(6).Items(ui.Center).Hover(ui.Look{}.Background(p.pill))
	r.Element.Children(func() {
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.toggle", map[string]string{"name": modelTitle(model)})
		ui.Part("on")
		if w.triStateCheckbox(on, false, label, busy) {
			next := !on
			if row.globalProviderID != "" {
				pid, mid := row.globalProviderID, model.ID
				ui.After(func() { w.model.activateGlobalModel(agent, pid, mid, next) })
			} else {
				id := model.ID
				ui.After(func() { w.model.showModel(agent, id, next) })
			}
		}
		ui.Part("body")
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
			weight := float32(0)
			if row.current {
				weight = gfx.WeightMedium
			}
			text := ui.Text(modelTitle(model)).FontSize(12.5).Weight(weight).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			if model.Name == "" {
				text.Mono().FontSize(12)
			}
			if row.current {
				ui.Icon(icons.Check).Size(12, 12).Color(p.accent).Shrink(0)
			}
		})
		if showProvider {
			prov := row.providerName
			if prov == "" {
				prov = i18n.Shared(w.lang, "desktop.aiWindow.models.noProvider")
			}
			ui.Text(prov).FontSize(11.5).Color(p.muted).Ellipsis().Width(88).Shrink(0)
		}
		ctxText := ""
		if model.ContextWindow > 0 {
			ctxText = compact(uint64(model.ContextWindow))
		}
		ui.Row().Width(48).Shrink(0).Justify(ui.End).Items(ui.Center).Children(func() {
			if ctxText != "" {
				ui.Text(ctxText).FontSize(11).Color(p.faint)
			}
		})
		if showProtocol {
			ui.Part("wire")
			ui.Row().Width(66).Shrink(0).Justify(ui.End).Items(ui.Center).Children(func() {
				if row.globalWire != "" {
					w.tag(w.wireProtocolShortLabel(row.globalWire), tagFaint)
				}
			})
		}
	})
}

// detailModels is the line of an agent's details summarizing visible providers/models and opening
// the two-pane model list curator.
func (w *window) detailModels(agent Agent, owner agents.ProvidersAgent) {
	p := &w.pal
	m := w.model
	hasGlobal := hasCompatibleGlobalModels(owner, m.globalProviders.providers)
	w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.models"), func() {
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
			if hasGlobal {
				groups, shownAll, totalAll := agentProviderGroups(owner, m.globalProviders.providers, modelBrowserFilter{
					includeBuiltin: !owner.HideBuiltinModels,
				})
				chipsShown := 0
				extraGroups := 0
				for _, g := range groups {
					if g.shown == 0 {
						continue
					}
					if chipsShown >= 3 {
						extraGroups++
						continue
					}
					ui.KeyInt(chipsShown)
					name := w.groupDisplayName(g)
					ui.Row().Height(22).PadSides(0, 8, 0, 6).Gap(5).Radius(6).Background(p.card).Border(1, p.line).Items(ui.Center).Shrink(0).Children(func() {
						if g.isGlobal {
							w.renderProviderIcon(name, g.icon, g.iconPath, gfx.Icon{}, 14, false)
						} else {
							ui.Icon(icons.Cpu).Size(12, 12).Color(p.muted).Shrink(0)
						}
						ui.Text(name).FontSize(11.5).Color(p.fg).Ellipsis().MaxWidth(120)
						ui.Text(strconv.Itoa(g.shown)).FontSize(11).Color(p.faint).Shrink(0)
					})
					chipsShown++
				}
				if extraGroups > 0 {
					ui.Text("+" + strconv.Itoa(extraGroups)).FontSize(11.5).Color(p.muted).Shrink(0)
				}
				if hidden := totalAll - shownAll; hidden > 0 {
					ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.hiddenCount", map[string]string{
						"count": strconv.Itoa(hidden),
					})).FontSize(11.5).Color(p.faint).Shrink(0)
				} else if chipsShown == 0 {
					ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
						"shown": strconv.Itoa(shownAll), "total": strconv.Itoa(totalAll),
					})).FontSize(11.5).Color(p.faint).Shrink(0)
				}
				ui.Part("curate")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.curate"), icons.ChevronDown, buttonGhost, false) {
					key := agent.Key
					ui.After(func() { m.openModels(key) })
				}
				return
			}
			shown, total := shownModels(owner)
			ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
				"shown": strconv.Itoa(shown), "total": strconv.Itoa(total),
			})).FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			ui.Part("manage")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.manage"), icons.Settings, buttonGhost, false) {
				key := agent.Key
				ui.After(func() { m.openModels(key) })
			}
		})
	})
}

func (w *window) groupDisplayName(g providerGroup) string {
	if g.unnamed {
		return i18n.Shared(w.lang, "desktop.aiWindow.models.noProvider")
	}
	return g.name
}

func hasProviderGroup(groups []providerGroup, key string) bool {
	for _, g := range groups {
		if g.key == key {
			return true
		}
	}
	return false
}

func countVisibleRows(groups []providerGroup) int {
	n := 0
	for _, g := range groups {
		n += len(g.rows)
	}
	return n
}
