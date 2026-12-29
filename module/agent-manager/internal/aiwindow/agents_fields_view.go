package aiwindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The metrics of the fields of a row.
const (
	// agentFieldHeight is the height of a field's control.
	agentFieldHeight = 25
	// agentFieldGap is the space between two fields, and between a field's name and its control.
	agentFieldGap, agentFieldNameGap = 8, 2
	// agentFieldMin is the least width a field shrinks to in a narrow window, agentOptionMin that of the
	// effort, the speed, the provider and the profile, whose values are the shortest. Five fields and
	// the button that updates the CLI have to fit the narrowest window beside the name.
	agentFieldMin, agentOptionMin = 60, 54
	// agentMenuWidth is the width of the menu a provider or profile field opens, agentOptionMenuWidth
	// that of the menu an effort or speed field opens.
	agentMenuWidth, agentOptionMenuWidth = 260, 180
)

// fieldWidth is the width of the column that holds the field that op sets: the model's name is the
// longest, the profile's the shortest. The five widths add up to what fits beside a full name in the
// window's default size.
func fieldWidth(op string) float32 {
	switch op {
	case agents.ProviderOpSetModel:
		return 152
	case agents.ProviderOpSetCurrent:
		return 120
	case agents.ProviderOpSetEffort:
		return 76
	case agents.ProviderOpSetSpeed:
		return 92
	}
	return 72
}

// fieldMin is the least width of the column that holds the field that op sets.
func fieldMin(op string) float32 {
	if op == agents.ProviderOpSetModel {
		return agentFieldMin
	}
	return agentOptionMin
}

// agentFields are the fields in the middle of a row: the model, its effort and speed, the provider and
// the profile the agent's CLI uses, as its plugin reported them, each under its name. Each is a control that changes
// it when the plugin declares the change and there is something to set, and plain text otherwise. The
// columns are the ones the whole list has, so an agent with no provider leaves its place empty and the
// fields of the rows below stay in line.
func (w *window) agentFields(agent Agent, owner agents.ProvidersAgent, reported bool, cols agentColumns) {
	if len(cols.fields) == 0 {
		return
	}
	specs := map[string]agentFieldSpec{}
	if reported {
		for _, spec := range agentFieldSpecs(owner) {
			specs[spec.op] = spec
		}
	}
	var total float32
	for i, op := range cols.fields {
		if i > 0 {
			total += agentFieldGap
		}
		total += fieldWidth(op)
	}
	var least float32
	for i, op := range cols.fields {
		if i > 0 {
			least += agentFieldGap
		}
		least += fieldMin(op)
	}
	ui.Row().Width(total).Shrink(1).MinWidth(least).Gap(agentFieldGap).Items(ui.Center).Children(func() {
		for _, op := range cols.fields {
			spec, ok := specs[op]
			if !ok {
				ui.Key(op)
				ui.Row().Width(fieldWidth(op)).Shrink(1).MinWidth(fieldMin(op))
				continue
			}
			ui.Key(op)
			w.agentField(agent, spec)
		}
	})
}

// fieldLabel is the name of the field that op sets.
func (w *window) fieldLabel(op string) string {
	switch op {
	case agents.ProviderOpSetModel:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.model")
	case agents.ProviderOpSetCurrent:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.provider")
	case agents.ProviderOpSetEffort:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.effort")
	case agents.ProviderOpSetSpeed:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers.speed")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.providers.profile")
}

// agentField is one field of a row: its name, and under it its control.
func (w *window) agentField(agent Agent, spec agentFieldSpec) {
	label := w.fieldLabel(spec.op)
	ui.Column().Width(fieldWidth(spec.op)).Shrink(1).MinWidth(fieldMin(spec.op)).Gap(agentFieldNameGap).Children(func() {
		ui.Text(label).FontSize(11).LineHeight(13).Color(w.pal.muted).Ellipsis().FillWidth()
		switch spec.kind {
		case fieldText:
			ui.Part("input")
			w.modelField(agent, spec, label)
		case fieldPicker:
			ui.Part("picker")
			w.modelPickerField(agent, spec, label)
		case fieldMenu:
			ui.Part("menu")
			w.menuField(agent, spec, label)
		default:
			ui.Part("value")
			w.fixedField(spec)
		}
	})
}

// modelField is the model, typed. Enter, or the check that shows once the text differs from the
// model the CLI uses, sets it through the Providers page's change; Core's checks of the name are
// the page's, and a name it refuses marks the field. An agent whose plugin lists no models keeps
// this typed field also when compatible global providers exist: the button beside it opens the
// model picker, so a global model is chosen there while Core still takes any model ID typed here.
func (w *window) modelField(agent Agent, spec agentFieldSpec, label string) {
	m := w.model
	p := &w.pal
	u := &m.agentsUI
	key := fieldKey(agent.Key, spec.op)
	f := u.field(agent.Key, spec.op)
	owner, _ := m.providers.providersAgent(agent.Key)
	picks := hasCompatibleGlobalModels(owner, m.globalProviders.providers)
	text := f.showing(spec.value)
	busy := m.providers.busy(key)
	typed := strings.TrimSpace(*text)
	dirty := typed != spec.value
	border := p.line
	if f.problem != "" {
		border = p.red
	}
	row := ui.Row().FillWidth().Shrink(0).Height(agentFieldHeight).PadSides(0, 3, 0, 8).Gap(4).Radius(7).
		Background(p.card).Border(1, border).Items(ui.Center)
	if busy {
		row = row.Opacity(0.6)
	}
	var browse ui.Box
	row.Children(func() {
		ui.Part("text")
		field := ui.TextFieldBase(text, label, i18n.Shared(w.lang, "desktop.aiWindow.agents.field.unset")).
			Grow(1).Shrink(1).MinWidth(0).FontSize(12).Mono().ReadOnly(busy)
		commit := field.Submitted()
		if f.problem != "" {
			tip := w.providerProblemText(f.problem)
			ui.Part("problem")
			ui.Row().Size(16, 16).Shrink(0).Center().Hit(ui.ID(), tip).Tooltip(tip).Children(func() {
				ui.Icon(icons.CircleAlert).Size(13, 13).Color(p.red)
			})
		}
		if dirty {
			tip := i18n.Shared(w.lang, "desktop.aiWindow.agents.field.apply")
			ui.Part("apply")
			apply := ui.ButtonBase(tip).Size(19, 19).Shrink(0).Radius(5).Center().Disabled(busy).
				Background(p.accentSoft).Hover(ui.Look{}.Opacity(0.8)).Pressed(ui.Look{}.Opacity(0.65)).Focus(w.focusRing()).Tooltip(tip)
			apply.Children(func() { ui.Icon(icons.Check).Size(13, 13).Color(p.accent) })
			commit = commit || apply.Clicked()
		}
		if commit && dirty && !busy {
			agentKey, op := agent.Key, spec.op
			ui.After(func() { f.problem = m.setAgentValue(agentKey, op, typed) })
		}
		if picks {
			tip := i18n.Shared(w.lang, "desktop.aiWindow.models.manage")
			ui.Part("browse")
			browse = ui.ButtonBase(tip).Size(19, 19).Shrink(0).Radius(5).Center().Disabled(busy).Tooltip(tip).
				Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
			browse.Children(func() { ui.Icon(icons.ChevronDown).Size(12, 12).Color(p.faint) })
		}
	})
	if picks {
		if browse.Clicked() && u.picking != key {
			ui.After(func() { u.picking, f.problem = key, "" })
		}
		w.modelPickList(browse, agent, owner, spec, f)
	}
}

// menuField is the effort, the speed, the provider or the profile, chosen among those the plugin
// reported: a button that shows the one the CLI uses and opens the list under it.
func (w *window) menuField(agent Agent, spec agentFieldSpec, label string) {
	m := w.model
	p := &w.pal
	u := &m.agentsUI
	key := fieldKey(agent.Key, spec.op)
	f := u.field(agent.Key, spec.op)
	busy := m.providers.busy(key)
	value, ink := spec.value, p.fg
	if value == "" {
		value, ink = i18n.Shared(w.lang, "desktop.aiWindow.agents.field.unset"), p.faint
	}
	ui.Part("pick")
	button := w.selectButton(label, value, ink, spec.op == agents.ProviderOpSetProfile, busy, f.problem != "")
	clicked := button.Clicked()
	wasOpen := u.picking == key
	if wasOpen {
		open := true
		width := float32(agentMenuWidth)
		if spec.op == agents.ProviderOpSetEffort || spec.op == agents.ProviderOpSetSpeed {
			width = agentOptionMenuWidth
		}
		ui.Part("list")
		ui.Popover(button, &open, ui.PopoverSpec{Align: ui.Start, Offset: 4, Width: width, Padding: 4, ConsumeOutsidePress: true}, func() {
			ui.Part("choices")
			w.fieldChoices(agent, spec, f)
		})
		if !open {
			u.picking = ""
		}
	}
	if clicked && !wasOpen {
		ui.After(func() { u.picking, f.problem = key, "" })
	}
}

// selectButton is the button of a field chosen from a list: the value in use and a chevron, red at
// the border after a refusal, dimmed while a change runs. It is the anchor of the list the field
// opens.
func (w *window) selectButton(label, value string, ink gfx.Color, mono, busy, refused bool) ui.Box {
	p := &w.pal
	border := p.line
	if refused {
		border = p.red
	}
	button := ui.ButtonBase(label).FillWidth().Shrink(0).Height(agentFieldHeight).PadX(8).Gap(6).Radius(7).
		Background(p.card).Border(1, border).Items(ui.Center).Disabled(busy).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing())
	if busy {
		button = button.Opacity(0.6)
	}
	button.Children(func() {
		text := ui.Text(value).FontSize(12).Color(ink).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if mono {
			text.Mono()
		}
		ui.Icon(icons.ChevronDown).Size(12, 12).Color(p.faint).Shrink(0)
	})
	return button
}

// fieldChoices is the list a menu field opens: the values the plugin reported, the one the CLI uses
// ticked. A choice sets it through the Providers page's change and closes the list.
func (w *window) fieldChoices(agent Agent, spec agentFieldSpec, f *agentField) {
	m := w.model
	ui.Scroll().Scrollbars().FillWidth().MaxHeight(menuListHeight).Gap(1).Children(func() {
		for i, choice := range spec.choices {
			note := choice.model
			switch {
			case choice.disabled:
				note = i18n.Shared(w.lang, "desktop.aiWindow.providers.disabled")
			case choice.savedOnly:
				note = i18n.Shared(w.lang, "desktop.aiWindow.providers.savedOnly")
			}
			ui.KeyInt(i)
			if w.menuRow(choice.name, choice.id == spec.chosen, nil, note) {
				id, agentKey, op := choice.id, agent.Key, spec.op
				ui.After(func() {
					m.agentsUI.picking = ""
					if id != spec.chosen {
						f.problem = m.setAgentValue(agentKey, op, id)
					}
				})
			}
		}
	})
}

// fixedField is a value with no control: what the CLI uses, and when an environment variable sets
// it, the glyph that says why a change of the file would not reach the CLI.
func (w *window) fixedField(spec agentFieldSpec) {
	p := &w.pal
	ui.Row().FillWidth().Shrink(0).Height(agentFieldHeight).Gap(4).Items(ui.Center).Children(func() {
		ink := p.fg
		if spec.overridden {
			ink = p.amber
		}
		ui.Text(spec.value).Mono().FontSize(12).Color(ink).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(), spec.value).Tooltip(spec.value)
		if spec.overridden {
			ui.Part("why")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.overriddenHelp"))
		}
	})
}
