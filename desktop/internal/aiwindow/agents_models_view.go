package aiwindow

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The metrics of the model picker and of the dialog that shows or hides models.
const (
	// modelPickerWidth and modelPickerHeight are the size of the picker the model field opens.
	modelPickerWidth, modelPickerHeight = 490, 420
	// modelPickerInset is how far the picker's content is inset from its surface. The panel's own
	// padding is the theme's 16 when zero, which would leave the search field and the rows short of
	// the panel's edges, so the picker asks for the least there is and lays its rows out to the edge.
	modelPickerInset = 1
	// modelPickerSearchHeight and modelPickerFootHeight are the strips above and below its list.
	modelPickerSearchHeight, modelPickerFootHeight = 46, 36
	// modelsDialogWidth is the width of the dialog that shows or hides models, modelsListMax the most
	// its list is tall.
	modelsDialogWidth, modelsListMax = 560, 300
	// modelHeadingHeight is the height of the heading of a provider's models.
	modelHeadingHeight = 24
)

// modelPickerField is the model of an agent whose plugin lists its models: a button that shows the
// model the CLI uses, by its name when the plugin gave one, and opens the picker under it. The
// picker offers the models the user left shown and the one in use, and a choice sets it through the
// Providers page's change, so that Core's checks and the read afterwards are the page's.
func (w *window) modelPickerField(agent Agent, spec agentFieldSpec, label string) {
	m := w.model
	p := &w.pal
	u := &m.agentsUI
	key := fieldKey(agent.Key, spec.op)
	f := u.field(agent.Key, spec.op)
	busy := m.providers.busy(key)
	owner, _ := m.providers.providersAgent(agent.Key)

	value, ink, mono := spec.value, p.fg, true
	if model, ok := listedModel(owner, spec.value); ok {
		value, mono = modelTitle(model), model.Name == ""
	}
	if value == "" {
		value, ink = i18n.Shared(w.lang, "desktop.aiWindow.agents.field.unset"), p.faint
	}
	ui.Part("pick")
	button := w.selectButton(label, value, ink, mono, busy, f.problem != "")
	clicked := button.Clicked()
	wasOpen := u.picking == key
	if wasOpen {
		open := true
		ui.Part("list")
		ui.Popover(button, &open, ui.PopoverSpec{Align: ui.Start, Offset: 4, Width: modelPickerWidth, Padding: modelPickerInset, ConsumeOutsidePress: true}, func() {
			ui.Part("picker")
			w.modelPicker(agent, owner, spec, f)
		})
		if !open {
			u.picking = ""
		}
	}
	if clicked && !wasOpen {
		ui.After(func() {
			u.picking, f.problem = key, ""
			u.picker = modelPicker{onlySelectedGlobal: true}
		})
	}
}

// modelPicker is the body of the picker: a search field, an optional "only show selected models"
// filter for compatible global providers, the models grouped by provider, and a foot with model
// counts and the entry to manage the agent's built-in models.
func (w *window) modelPicker(agent Agent, owner agents.ProvidersAgent, spec agentFieldSpec, f *agentField) {
	m := w.model
	p := &w.pal
	u := &m.agentsUI
	picker := &u.picker
	hasGlobal := hasCompatibleGlobalModels(owner, m.globalProviders.providers)
	globalRows := globalModelRows(owner, m.globalProviders.providers, picker.query, picker.onlySelectedGlobal)
	nativeRows := modelRows(owner, picker.query, true)
	rows := make([]modelRow, 0, len(globalRows)+len(nativeRows))
	rows = append(rows, globalRows...)
	rows = append(rows, nativeRows...)
	var pickedRow *modelRow
	ui.Column().Width(modelPickerWidth - 2*modelPickerInset).Height(modelPickerHeight).Children(func() {
		ui.Part("searchBar")
		ui.Row().FillWidth().Height(modelPickerSearchHeight).Shrink(0).PadX(10).Items(ui.Center).Children(func() {
			ui.Part("search")
			w.modelSearch(&picker.query, true)
		})
		if hasGlobal {
			ui.Part("onlySelected")
			ui.Row().FillWidth().Height(30).Shrink(0).PadSides(0, 12, 4, 12).Items(ui.Center).Children(func() {
				only := picker.onlySelectedGlobal
				if ui.Checkbox(&only, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.onlySelectedModels")).Changed() {
					picker.onlySelectedGlobal = only
				}
			})
		}
		ui.Part("above")
		w.rule()
		if len(rows) == 0 {
			text := i18n.Shared(w.lang, "desktop.aiWindow.models.noneShown")
			if picker.query != "" {
				text = i18n.SharedFormat(w.lang, "desktop.aiWindow.models.noMatch", map[string]string{"query": picker.query})
			}
			ui.Part("none")
			ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadX(24).Center().Children(func() {
				ui.Wrap(text).FontSize(12).Color(p.muted).LineHeight(18).TextCenter()
			})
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
	if pickedRow != nil {
		chosenRow := *pickedRow
		agentKey, op, chosen := agent.Key, spec.op, spec.chosen
		ui.After(func() {
			u.picking = ""
			if chosenRow.globalProviderID != "" {
				m.applyGlobalModel(agentKey, chosenRow.globalProviderID, chosenRow.model.ID)
				return
			}
			if chosenRow.model.ID != chosen {
				f.problem = m.setAgentValue(agentKey, op, chosenRow.model.ID)
			}
		})
	}
}

// modelSearch is the field whose text narrows a list of models, with a button that clears it.
// autoFocus takes the keyboard when the field appears, for the picker, where typing is the first
// thing the user does.
func (w *window) modelSearch(query *string, autoFocus bool) {
	w.searchBox(query, searchBoxSpec{label: i18n.Shared(w.lang, "desktop.aiWindow.models.search"), autoFocus: autoFocus})
}

// modelHeading is the row that heads a provider's models. A heading stays at the top of the list
// while its models scroll under it, so it is painted on the color of the panel.
func (w *window) modelHeading(r ui.ListRow, row modelRow) {
	p := &w.pal
	name := row.heading
	if row.unnamed {
		name = i18n.Shared(w.lang, "desktop.aiWindow.models.noProvider")
	}
	r.Element.Height(modelHeadingHeight).PadSides(0, 10, 0, 10).Gap(6).Background(p.card).Items(ui.Center).Children(func() {
		ui.Text(name).FontSize(11).Weight(gfx.WeightMedium).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
		if row.isGlobalHead {
			ui.Part("global")
			w.tag(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.globalTag"), tagPlain)
		}
	})
}

// modelPickRow is a model in the picker: a check while the CLI uses it, its name, a tag when the user
// hid it from the picker, its context window at the end and, under the name, its description.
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
				if row.globalWire != "" {
					ui.Text(w.wireProtocolShortLabel(row.globalWire)).FontSize(10.5).Color(p.muted).Shrink(0)
				}
			})
			if model.Description != "" {
				ui.Text(model.Description).FontSize(11.5).LineHeight(16).Color(p.muted).MaxLines(2).EllipsisTooltip(true).FillWidth()
			}
		})
	})
}

// modelsDialog is the dialog that shows or hides the models of one agent in Lithe's pickers: a switch
// for each model of the plugin's list and one button that shows them all again. A switch is a change
// to Core, which keeps it, and the page reads again after it; the dialog says nothing the switches do
// not, and a refusal shows in it.
func (w *window) modelsDialog() {
	m := w.model
	p := &w.pal
	d := &m.agentsUI.models
	pr := &m.providers
	owner, _ := pr.providersAgent(d.agent)
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.manageTitle", map[string]string{"agent": m.agentName(d.agent)})
	rows := modelRows(owner, d.query, false)
	hidden := 0
	for _, model := range owner.Models {
		if !model.Shown {
			hidden++
		}
	}
	batch := pr.busy(showModelsItem(d.agent))
	ui.Modal(&d.open, title, ui.ModalSpec{Width: modelsDialogWidth}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			// Two sentences, each its own text: the second only when the agent's own menu follows.
			ui.Part("texts")
			ui.Column().FillWidth().Gap(2).Children(func() {
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.models.manageText")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
				if owner.Supports(agents.ProviderOpSetModelMenu) {
					ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.models.menuFollows")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
				}
			})
			if pr.notice != "" {
				ui.Part("notice")
				w.noticeBanner(pr.notice, func() { pr.notice = "" })
			}
			ui.Part("bar")
			ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
				ui.Part("search")
				w.modelSearch(&d.query, false)
				shown, total := shownModels(owner)
				ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
					"shown": strconv.Itoa(shown), "total": strconv.Itoa(total),
				})).FontSize(11.5).Color(p.faint).Shrink(0)
				ui.Part("showAll")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.showAll"), icons.Eye, buttonAction, hidden == 0 || batch) {
					agent := d.agent
					ui.After(func() { m.showAllModels(agent) })
				}
			})
			if len(rows) == 0 {
				text := i18n.Shared(w.lang, "desktop.aiWindow.models.noneShown")
				if d.query != "" {
					text = i18n.SharedFormat(w.lang, "desktop.aiWindow.models.noMatch", map[string]string{"query": d.query})
				}
				ui.Wrap(text).FontSize(12).Color(p.muted).LineHeight(18).FillWidth().PadSides(20, 0, 20, 0).TextCenter()
				return
			}
			d.list.Header = func(i int) bool { return i >= 0 && i < len(rows) && rows[i].isHead }
			d.list.Label = func(i int) string {
				if i < 0 || i >= len(rows) || rows[i].isHead {
					return ""
				}
				return modelTitle(rows[i].model)
			}
			height := float32(8)
			for _, row := range rows {
				if row.isHead {
					height += modelHeadingHeight
				} else {
					height += 44
				}
			}
			ui.Part("frame")
			ui.Column().FillWidth().Height(min(height, modelsListMax)).Shrink(0).Radius(10).Border(1, p.line).Background(p.card).Children(func() {
				ui.Part("models")
				ui.List(&d.list, len(rows), func(r ui.ListRow) {
					row := rows[r.Index]
					if row.isHead {
						w.modelHeading(r, row)
						return
					}
					w.modelSwitchRow(r, d.agent, row.model)
				}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 4, 4, 4).Label(i18n.Shared(w.lang, "desktop.aiWindow.providers.model"))
			})
		})
	}, func() {
		ui.Part("done")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.done"), gfx.Icon{}, buttonPrimary, false) {
			ui.After(func() { d.open = false })
		}
	})
}

// modelSwitchRow is a model in the dialog: the switch that shows it in the pickers, its name, its ID
// under the name when the plugin gave a name, and its context window at the end. The switch shows what
// its change asks for until the change ends.
func (w *window) modelSwitchRow(r ui.ListRow, agent string, model agents.ListedModel) {
	p := &w.pal

	pr := &w.model.providers
	item := modelItem(agent, model.ID)
	on := pr.switchOn(item, model.Shown)
	busy := pr.busy(item) || pr.busy(showModelsItem(agent))
	r.Element.PadSides(5, 10, 5, 10).Gap(10).Radius(6).Items(ui.Center).Hover(ui.Look{}.Background(p.pill))
	r.Element.Children(func() {
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.toggle", map[string]string{"name": modelTitle(model)})
		ui.Part("on")
		if w.toggle(&on, label, busy) {
			id, show := model.ID, on
			ui.After(func() { w.model.showModel(agent, id, show) })
		}
		ui.Part("body")
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			text := ui.Text(modelTitle(model)).FontSize(13).Color(p.fg).Ellipsis().FillWidth()
			if model.Name == "" {
				text.Mono().FontSize(12.5)
			}
			if model.Name != "" {
				ui.Text(model.ID).Mono().FontSize(11).Color(p.faint).Ellipsis().FillWidth()
			}
		})
		if model.ContextWindow > 0 {
			ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.context", map[string]string{"size": compact(uint64(model.ContextWindow))})).
				FontSize(11).Color(p.faint).Shrink(0)
		}
	})
}

// detailModels is the line of an agent's details that says how many of the models its plugin lists
// are shown in the pickers, with the button that opens the dialog that shows or hides them.
func (w *window) detailModels(agent Agent, owner agents.ProvidersAgent) {
	p := &w.pal
	shown, total := shownModels(owner)
	w.detailLine(i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.models"), func() {
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
				"shown": strconv.Itoa(shown), "total": strconv.Itoa(total),
			})).FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			ui.Part("manage")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.models.manage"), icons.Settings, buttonGhost, false) {
				key := agent.Key
				ui.After(func() { w.model.openModels(key) })
			}
		})
	})
}
