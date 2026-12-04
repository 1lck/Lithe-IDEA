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
func (w *window) modelPickerField(c ui.C, agent Agent, spec agentFieldSpec, label string) {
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
	button := w.selectButton(c.Part("pick"), label, value, ink, mono, busy, f.problem != "")
	clicked := button.Clicked()
	wasOpen := u.picking == key
	if wasOpen {
		open := true
		ui.Popover(c.Part("list"), button, &open, ui.PopoverSpec{Align: ui.Start, Offset: 4, Width: modelPickerWidth, Padding: modelPickerInset, ConsumeOutsidePress: true}, func() {
			w.modelPicker(c.Part("picker"), agent, owner, spec, f)
		})
		if !open {
			u.picking = ""
		}
	}
	if clicked && !wasOpen {
		c.After(func() {
			u.picking, f.problem = key, ""
			u.picker = modelPicker{}
		})
	}
}

// modelPicker is the body of the picker: a search field, the models grouped by provider, and a foot
// with how many models are shown and the entry to the dialog that shows or hides them. The search
// narrows what was read; it asks nothing of Core.
func (w *window) modelPicker(c ui.C, agent Agent, owner agents.ProvidersAgent, spec agentFieldSpec, f *agentField) {
	m := w.model
	p := &w.pal
	u := &m.agentsUI
	picker := &u.picker
	rows := modelRows(owner, picker.query, true)
	picked := ""
	ui.Column(c).Width(modelPickerWidth - 2*modelPickerInset).Height(modelPickerHeight).Children(func() {
		ui.Row(c.Part("searchBar")).FillWidth().Height(modelPickerSearchHeight).Shrink(0).PadX(10).Items(ui.Center).Children(func() {
			w.modelSearch(c.Part("search"), &picker.query, true)
		})
		w.rule(c.Part("above"))
		if len(rows) == 0 {
			text := i18n.Shared(w.lang, "desktop.aiWindow.models.noneShown")
			if picker.query != "" {
				text = i18n.SharedFormat(w.lang, "desktop.aiWindow.models.noMatch", map[string]string{"query": picker.query})
			}
			ui.Column(c.Part("none")).FillWidth().Grow(1).Shrink(1).MinHeight(0).PadX(24).Center().Children(func() {
				ui.Wrap(c, text).FontSize(12).Color(p.muted).LineHeight(18).TextCenter()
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
			ui.List(c.Part("models"), &picker.list, len(rows), func(r ui.ListRow) {
				row := rows[r.Index]
				if row.isHead {
					w.modelHeading(r, row)
					return
				}
				w.modelPickRow(r, row, focused)
				if r.Element.Clicked() {
					picked = row.model.ID
				}
			}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 4, 4, 4).Label(i18n.Shared(w.lang, "desktop.aiWindow.providers.model"))
			if i, ok := picker.list.Submitted(); ok && i >= 0 && i < len(rows) && !rows[i].isHead {
				picked = rows[i].model.ID
			}
		}
		w.rule(c.Part("below"))
		ui.Row(c.Part("foot")).FillWidth().Height(modelPickerFootHeight).Shrink(0).PadSides(0, 6, 0, 12).Gap(8).Items(ui.Center).Children(func() {
			shown, total := shownModels(owner)
			ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
				"shown": strconv.Itoa(shown), "total": strconv.Itoa(total),
			})).FontSize(11.5).Color(p.faint).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			if w.textButton(c.Part("manage"), i18n.Shared(w.lang, "desktop.aiWindow.models.manage"), icons.Settings, buttonGhost, false) {
				key := agent.Key
				c.After(func() { m.openModels(key) })
			}
		})
	})
	if picked != "" {
		id, agentKey, op, chosen := picked, agent.Key, spec.op, spec.chosen
		c.After(func() {
			u.picking = ""
			if id != chosen {
				f.problem = m.setAgentValue(agentKey, op, id)
			}
		})
	}
}

// modelSearch is the field whose text narrows a list of models, with a button that clears it.
// autoFocus takes the keyboard when the field appears, for the picker, where typing is the first
// thing the user does.
func (w *window) modelSearch(c ui.C, query *string, autoFocus bool) {
	p := &w.pal
	label := i18n.Shared(w.lang, "desktop.aiWindow.models.search")
	ui.Row(c.Part("field")).Grow(1).Basis(0).MinWidth(0).Height(28).PadX(8).Gap(6).
		Radius(7).Background(p.card).Border(1, p.line).Items(ui.Center).Children(func() {
		ui.Icon(c, icons.Search).Size(13, 13).Color(p.faint).Shrink(0)
		field := ui.TextFieldBase(c.Part("text"), query, label, label).Grow(1).Shrink(1).MinWidth(0).FontSize(12)
		if autoFocus {
			field.AutoFocus()
		}
		if *query != "" && w.iconButton(c.Part("clear"), icons.X, i18n.Shared(w.lang, "desktop.aiWindow.sessions.clearSearch"), false) {
			c.After(func() { *query = "" })
		}
	})
}

// modelHeading is the row that heads a provider's models. A heading stays at the top of the list
// while its models scroll under it, so it is painted on the color of the panel.
func (w *window) modelHeading(r ui.ListRow, row modelRow) {
	p := &w.pal
	name := row.heading
	if row.unnamed {
		name = i18n.Shared(w.lang, "desktop.aiWindow.models.noProvider")
	}
	r.Element.Height(modelHeadingHeight).PadSides(0, 10, 0, 10).Background(p.card).Items(ui.Center).Children(func() {
		ui.Text(r.C, name).FontSize(11).Weight(gfx.WeightMedium).Color(p.muted).Ellipsis().Shrink(1).MinWidth(0)
	})
}

// modelPickRow is a model in the picker: a check while the CLI uses it, its name, a tag when the user
// hid it from the picker, its context window at the end and, under the name, its description.
func (w *window) modelPickRow(r ui.ListRow, row modelRow, listFocused bool) {
	p := &w.pal
	k := r.C
	model := row.model
	r.Element.PadSides(7, 10, 7, 10).Gap(8).Radius(6).Items(ui.Start).Hover(ui.Look{}.Background(p.pill))
	if listFocused && r.Current() {
		r.Element.Background(p.sel)
	}
	r.Element.Children(func() {
		ui.Row(k.Part("check")).Size(14, 18).Shrink(0).Center().Children(func() {
			if row.current {
				ui.Icon(k, icons.Check).Size(13, 13).Color(p.accent)
			}
		})
		ui.Column(k.Part("body")).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(k.Part("title")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				weight := float32(0)
				if row.current {
					weight = gfx.WeightMedium
				}
				text := ui.Text(k, modelTitle(model)).FontSize(13).Weight(weight).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
				if model.Name == "" {
					text.Mono().FontSize(12.5)
				}
				if row.current && !model.Shown {
					w.tag(k.Part("hidden"), i18n.Shared(w.lang, "desktop.aiWindow.models.hiddenTag"), tagFaint)
				}
				ui.Spacer(k)
				if model.ContextWindow > 0 {
					ui.Text(k, i18n.SharedFormat(w.lang, "desktop.aiWindow.models.context", map[string]string{"size": compact(uint64(model.ContextWindow))})).
						FontSize(11).Color(p.faint).Shrink(0)
				}
			})
			if model.Description != "" {
				ui.Text(k, model.Description).FontSize(11.5).LineHeight(16).Color(p.muted).MaxLines(2).EllipsisTooltip(true).FillWidth()
			}
		})
	})
}

// modelsDialog is the dialog that shows or hides the models of one agent in Lithe's pickers: a switch
// for each model of the plugin's list and one button that shows them all again. A switch is a change
// to Core, which keeps it, and the page reads again after it; the dialog says nothing the switches do
// not, and a refusal shows in it.
func (w *window) modelsDialog(c ui.C) {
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
	ui.Modal(c, &d.open, title, ui.ModalSpec{Width: modelsDialogWidth}, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			// Two sentences, each its own text: the second only when the agent's own menu follows.
			ui.Column(c.Part("texts")).FillWidth().Gap(2).Children(func() {
				ui.Wrap(c.Part("text"), i18n.Shared(w.lang, "desktop.aiWindow.models.manageText")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
				if owner.Supports(agents.ProviderOpSetModelMenu) {
					ui.Wrap(c.Part("follows"), i18n.Shared(w.lang, "desktop.aiWindow.models.menuFollows")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
				}
			})
			if pr.notice != "" {
				w.noticeBanner(c.Part("notice"), pr.notice, func() { pr.notice = "" })
			}
			ui.Row(c.Part("bar")).FillWidth().Gap(10).Items(ui.Center).Children(func() {
				w.modelSearch(c.Part("search"), &d.query, false)
				shown, total := shownModels(owner)
				ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
					"shown": strconv.Itoa(shown), "total": strconv.Itoa(total),
				})).FontSize(11.5).Color(p.faint).Shrink(0)
				if w.textButton(c.Part("showAll"), i18n.Shared(w.lang, "desktop.aiWindow.models.showAll"), icons.Eye, buttonAction, hidden == 0 || batch) {
					agent := d.agent
					c.After(func() { m.showAllModels(agent) })
				}
			})
			if len(rows) == 0 {
				text := i18n.Shared(w.lang, "desktop.aiWindow.models.noneShown")
				if d.query != "" {
					text = i18n.SharedFormat(w.lang, "desktop.aiWindow.models.noMatch", map[string]string{"query": d.query})
				}
				ui.Wrap(c.Part("none"), text).FontSize(12).Color(p.muted).LineHeight(18).FillWidth().PadSides(20, 0, 20, 0).TextCenter()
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
			ui.Column(c.Part("frame")).FillWidth().Height(min(height, modelsListMax)).Shrink(0).Radius(10).Border(1, p.line).Background(p.card).Children(func() {
				ui.List(c.Part("models"), &d.list, len(rows), func(r ui.ListRow) {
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
		if w.textButton(c.Part("done"), i18n.Shared(w.lang, "desktop.aiWindow.models.done"), gfx.Icon{}, buttonPrimary, false) {
			c.After(func() { d.open = false })
		}
	})
}

// modelSwitchRow is a model in the dialog: the switch that shows it in the pickers, its name, its ID
// under the name when the plugin gave a name, and its context window at the end. The switch shows what
// its change asks for until the change ends.
func (w *window) modelSwitchRow(r ui.ListRow, agent string, model agents.ListedModel) {
	p := &w.pal
	k := r.C
	pr := &w.model.providers
	item := modelItem(agent, model.ID)
	on := pr.switchOn(item, model.Shown)
	busy := pr.busy(item) || pr.busy(showModelsItem(agent))
	r.Element.PadSides(5, 10, 5, 10).Gap(10).Radius(6).Items(ui.Center).Hover(ui.Look{}.Background(p.pill))
	r.Element.Children(func() {
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.toggle", map[string]string{"name": modelTitle(model)})
		if w.toggle(k.Part("on"), &on, label, busy) {
			id, show := model.ID, on
			k.After(func() { w.model.showModel(agent, id, show) })
		}
		ui.Column(k.Part("body")).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			text := ui.Text(k, modelTitle(model)).FontSize(13).Color(p.fg).Ellipsis().FillWidth()
			if model.Name == "" {
				text.Mono().FontSize(12.5)
			}
			if model.Name != "" {
				ui.Text(k, model.ID).Mono().FontSize(11).Color(p.faint).Ellipsis().FillWidth()
			}
		})
		if model.ContextWindow > 0 {
			ui.Text(k, i18n.SharedFormat(w.lang, "desktop.aiWindow.models.context", map[string]string{"size": compact(uint64(model.ContextWindow))})).
				FontSize(11).Color(p.faint).Shrink(0)
		}
	})
}

// detailModels is the line of an agent's details that says how many of the models its plugin lists
// are shown in the pickers, with the button that opens the dialog that shows or hides them.
func (w *window) detailModels(c ui.C, agent Agent, owner agents.ProvidersAgent) {
	p := &w.pal
	shown, total := shownModels(owner)
	w.detailLine(c, i18n.Shared(w.lang, "desktop.aiWindow.agents.detail.models"), func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.models.shownCount", map[string]string{
				"shown": strconv.Itoa(shown), "total": strconv.Itoa(total),
			})).FontSize(12).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			if w.textButton(c.Part("manage"), i18n.Shared(w.lang, "desktop.aiWindow.models.manage"), icons.Settings, buttonGhost, false) {
				key := agent.Key
				c.After(func() { w.model.openModels(key) })
			}
		})
	})
}
