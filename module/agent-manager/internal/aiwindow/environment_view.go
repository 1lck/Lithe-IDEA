package aiwindow

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// environmentTab keeps the library's environment variables, each with its agents' switches, then
// lists the variables agents hold that the library does not.
func (w *window) environmentTab() {
	l := &w.model.library
	variables := l.view.Library.Environment
	w.intro(i18n.Shared(w.lang, "desktop.aiWindow.library.environment.intro"))
	add := func() {
		ui.Part("add")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.environment.add"), icons.Plus, buttonAction, len(variables) >= maxLibraryItems) {
			ui.After(func() { w.model.openVariable("") })
		}
	}
	if len(variables) == 0 {
		w.empty(i18n.Shared(w.lang, "desktop.aiWindow.library.environment.emptyTitle"), i18n.Shared(w.lang, "desktop.aiWindow.library.environment.emptyText"), add)
	} else {
		shown := l.shownVariables()
		w.libraryFilterBar()
		w.itemsHead(libraryEnvironment, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(variables), l.filtered()), add)
		if len(shown) == 0 {
			w.noMatches()
		} else {
			w.card().Children(func() {
				for i, variable := range shown {
					ui.Key(variable.Name)
					ui.Column().FillWidth().Children(func() {
						if i > 0 {
							w.rule()
						}
						w.variableRow(variable)
					})
				}
			})
		}
	}
	w.foundVariables()
}

// variableRow is a library variable's row: a click on it or its pencil edits it, its switches put
// it into agents or take it out, and the bin removes it. A variable without a value says so, since
// no agent can take it until it has one.
func (w *window) variableRow(variable agents.LibraryVariable) {
	l := &w.model.library
	name := variable.Name
	item := variableItem(name)
	row := hoverRow(ui.Row().FillWidth().Height(itemRowHeight).Shrink(0).PadSides(0, 10, 0, itemInset).Gap(10).Items(ui.Center))
	row.Children(func() {
		w.pickBox(libraryEnvironment, name, name, false)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.documents.edit", map[string]string{"name": name})
		ui.Part("open")
		open := w.itemOpen(label)
		open.Children(func() {
			w.itemGlyph(icons.Variable)
			w.itemText(name, func() {
				if !variable.ValueSet {
					ui.Part("missing")
					w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.environment.valueMissing"),
						i18n.Shared(w.lang, "desktop.aiWindow.library.environment.valueMissingTip"), tagWarn)
				}
			}, firstLine(variable.Note), false)
		})
		ui.Part("agents")
		w.chips(categoryEnvironment, name, item, l.view.States.Environment[name], func(agent, state string) {
			w.variableChip(name, agent, state)
		})
		var edit, remove ui.Box
		ui.Part("actions")
		reveal(row).Children(func() {
			ui.Part("edit")
			edit = w.rowButton(icons.Pencil, label, false)
			ui.Part("remove")
			remove = w.rowButton(icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), l.busy(item))
		})
		if open.Clicked() || edit.Clicked() {
			ui.After(func() { w.model.openVariable(name) })
		}
		if remove.Clicked() {
			ui.After(func() { w.askRemoveVariable(name) })
		}
	})
}

// variableChip puts the library's variable into an agent or takes it out; over a variable of the
// name with another value, it asks first, since putting replaces it.
func (w *window) variableChip(name, agent, state string) {
	m := w.model
	if state != agents.ItemConflict {
		m.toggleVariable(name, agent, state)
		return
	}
	shown := w.agentLabel(agent)
	m.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.environment.confirmReplaceTitle", map[string]string{"name": name, "agent": shown}),
		i18n.SharedFormat(w.lang, "desktop.aiWindow.library.environment.confirmReplaceText", map[string]string{"agent": shown}),
		i18n.Shared(w.lang, "desktop.aiWindow.library.replace"),
		func() { m.toggleVariable(name, agent, state) })
}

// variableChipTip is an agent's switch on a variable's row: whether it holds the library's
// variable, and why it cannot take it.
func (w *window) variableChipTip(agent agents.LibraryAgent, state string, detail agents.ItemDetail) (string, bool) {
	name := w.libraryName(agent)
	switch {
	case agent.ReadError != "" || !variablesUsable(agent) || state == "":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.unread", map[string]string{"agent": name}), false
	case !agent.Editable:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.notEditable", map[string]string{"agent": name}), false
	case state == agents.ItemOn:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.on", map[string]string{"agent": name}), true
	case state == agents.ItemOff:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.off", map[string]string{"agent": name}), true
	case state == agents.ItemConflict && detail.Reason == "":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.variableConflict", map[string]string{"agent": name}), true
	}
	return w.variableBlockedTip(name, detail.Reason), false
}

// variableBlockedTip says why the library's variable cannot go into an agent, by the reason Core
// gives.
func (w *window) variableBlockedTip(agent, reason string) string {
	switch reason {
	case "agentLibrary.noTarget":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.variableNoTarget", map[string]string{"agent": agent})
	case "agentLibrary.valueMissing":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.variableValueMissing", map[string]string{"agent": agent})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.variableUnsupported", map[string]string{"agent": agent})
}

// askRemoveVariable asks before the library's variable goes, saying which agents lose it.
func (w *window) askRemoveVariable(name string) {
	on := w.agentLabels(agentsWith(w.model.library.view.States.Environment[name], agents.ItemOn))
	w.model.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.environment.confirmRemoveTitle", map[string]string{"name": name}), w.removeText(on),
		i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), func() {
			w.model.removeVariables([]string{name}, "aiWindow.library.environment.remove")
		})
}

// variableDialog adds a variable to the library or edits one: its name, its value, which it never
// shows, and the user's note on it.
func (w *window) variableDialog() {
	p := &w.pal
	d := &w.model.library.variable
	title := i18n.Shared(w.lang, "desktop.aiWindow.library.environment.addTitle")
	if d.editing != "" {
		title = i18n.Shared(w.lang, "desktop.aiWindow.library.environment.editTitle")
	}
	ui.Modal(&d.open, title, ui.ModalSpec{Width: dialogWidth}, func() {
		ui.Part("body")
		ui.Column().FillWidth().Gap(12).Children(func() {
			nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.environment.name")
			ui.Part("nameField")
			w.field(nameLabel, func() {
				ui.Part("name")
				ui.TextField(&d.name, nameLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.environment.namePlaceholder")).FillWidth().Mono()
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.environment.nameHelp")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
			})
			valueLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.environment.value")
			ui.Part("valueField")
			w.field(valueLabel, func() {
				placeholder := valueLabel
				if d.held {
					placeholder = i18n.Shared(w.lang, "desktop.aiWindow.library.servers.valueKept")
				}
				ui.Part("value")
				ui.TextField(&d.value, valueLabel, placeholder).Secure().FillWidth()
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.environment.valueHelp")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
			})
			noteLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.environment.note")
			ui.Part("noteField")
			w.field(noteLabel, func() {
				ui.Part("note")
				ui.TextField(&d.note, noteLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.environment.notePlaceholder")).FillWidth()
			})
			if d.problem != "" {
				ui.Wrap(w.variableProblemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
			}
		})
	}, func() {
		if d.editing != "" {
			ui.Part("remove")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDanger, false) {
				name := d.editing
				ui.After(func() {
					d.open = false
					w.askRemoveVariable(name)
				})
			}
		}
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			ui.After(func() { d.open = false })
		}
		ui.Part("save")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
			ui.After(w.model.saveVariable)
		}
	})
}

// variableProblemText says why the dialog's variable was not saved.
func (w *window) variableProblemText(key string) string {
	switch key {
	case "desktop.aiWindow.library.environment.problem.name":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.environment.problem.name")
	case "desktop.aiWindow.library.environment.problem.nameTaken":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.environment.problem.nameTaken")
	case "desktop.aiWindow.library.environment.problem.value":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.environment.problem.value")
	case "desktop.aiWindow.library.environment.problem.valueRequired":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.environment.problem.valueRequired")
	case "desktop.aiWindow.library.environment.problem.note":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.environment.problem.note")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.environment.problem.full")
}

// What agents hold outside the library.

// foundVariables lists the variables agents hold that the library does not hold with their value,
// one row for each name with the agents that hold it. Each can be brought into the library, value
// included, or, when it is the user's own, removed from the agent in the copies under the row.
func (w *window) foundVariables() {
	groups := w.model.library.foundVariableGroups()
	if len(groups) == 0 {
		return
	}
	names := make([]string, len(groups))
	for i, group := range groups {
		names[i] = group.key
	}
	ui.Part("found")
	w.foundBanner(libraryEnvironment, names, func() {
		for _, group := range groups {
			ui.Key(group.key)
			ui.Column().FillWidth().Children(func() {
				w.rule()
				w.foundVariableGroup(group)
			})
		}
	})
}

// foundVariableGroup is the row of a variable by name, and under it, when opened, each agent's
// copy. Core says whether the library can take it in and from which agent's copy, or why not.
func (w *window) foundVariableGroup(group foundGroup[heldVariable]) {
	l := &w.model.library
	found := group.holders[0].group
	source, importable := variableImport(group)
	holders := heldAgents(group, func(held heldVariable) agents.LibraryAgent { return held.agent })
	tags := func() {
		w.copiesTag(len(group.holders))
		if found.Variants > 1 {
			w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.variants", map[string]string{"count": strconv.Itoa(found.Variants)}), tagFaint)
		}
	}
	trailing := func() {
		if !importable {
			ui.Part("reason")
			w.variableFoundReason(found.Reason)
			return
		}
		if found.ValuesMissing {
			ui.Part("missing")
			w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.environment.valueMissing"),
				i18n.Shared(w.lang, "desktop.aiWindow.library.environment.importValueMissingTip"), tagWarn)
		}
		busy := l.busy(variableItem(group.key)) || l.busy(tabBusyKey(libraryEnvironment))
		ui.Part("bring")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, busy) {
			ui.After(func() {
				w.model.bringVariables([]variableSource{source}, "aiWindow.library.environment.bringIn")
			})
		}
	}
	w.foundGroupRow(libraryEnvironment, group.key, icons.Variable, group.key, tags, "", false, holders, importable, trailing, func() {
		var keys rowkey.Keys
		for _, held := range group.holders {
			// An agent can hold two variables of one name, its own and one its CLI brings.
			base := held.agent.Agent + "\x00" + held.variable.Origin + "\x00" + held.variable.Provider
			ui.Key(keys.Next(base))
			ui.Column().FillWidth().Children(func() {
				w.rule()
				w.foundVariable(held)
			})
		}
	})
}

// variableFoundReason is why the library cannot take a found variable in, as a tag: a name it holds
// already, a full library, or, in its tooltip, any other code Core gives.
func (w *window) variableFoundReason(reason string) {
	switch reason {
	case "agentLibrary.itemExists":
		w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.nameTaken"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.environment.nameTakenTip"), tagFaint)
	case "agentLibrary.libraryFull":
		w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.found.libraryFull"), tagFaint)
	default:
		w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.found.notImportable"), w.failureText(reason), tagWarn)
	}
}

// foundVariable is the row of one agent's copy of a variable: which of the group's distinct copies
// it is, whether the plugin reported its value, where the CLI holds it from when it is not the
// user's own, and, for one of the user's own, a remove from the agent.
func (w *window) foundVariable(held heldVariable) {
	l := &w.model.library
	agent, variable := held.agent, held.variable
	w.foundRow(icons.Variable, variable.Name, "", false, agent, func() {
		if held.group.Variants > 1 {
			w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.variant", map[string]string{"number": strconv.Itoa(held.copy.Variant + 1)}), tagFaint)
		}
		if !variable.ValueSet {
			ui.Part("unreported")
			w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.environment.valueUnreported"),
				i18n.Shared(w.lang, "desktop.aiWindow.library.environment.valueUnreportedTip"), tagFaint)
		}
		if variable.Origin == agents.OriginAgent {
			w.origin(variable.Provider)
			return
		}
		if !variableRemovable(agent, variable) {
			return
		}
		name, key := variable.Name, agent.Agent
		item := "agentVariable:" + key + "\x00" + name
		shown := w.libraryName(agent)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.removeFromAgent", map[string]string{"agent": shown})
		ui.Part("removeFrom")
		if w.textButton(label, gfx.Icon{}, buttonDanger, l.busy(item)) {
			ui.After(func() {
				w.model.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.confirmRemoveFromAgentTitle", map[string]string{"name": name, "agent": shown}),
					i18n.Shared(w.lang, "desktop.aiWindow.library.environment.confirmRemoveFromAgentText"),
					i18n.Shared(w.lang, "desktop.aiWindow.library.remove"),
					func() {
						w.model.apply(key, item, agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "remove", Name: name})
					})
			})
		}
	})
}
