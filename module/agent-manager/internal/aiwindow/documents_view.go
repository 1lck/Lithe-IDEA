package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The document dialog's metrics: its width, which leaves room for a subagent's three lists side by
// side, the height of the body's field, of a description's and of a list field's. The body comes
// first and stays short enough that the fields under it show in the dialog at the window's
// smallest height.
const (
	documentDialogWidth       = 600
	documentBodyHeight        = 150
	documentDescriptionHeight = 44
	documentListHeight        = 64
)

// documentIcon is the icon of the document category.
func documentIcon(category string) gfx.Icon {
	switch category {
	case agents.CategoryCommands:
		return icons.SquareSlash
	case agents.CategoryRules:
		return icons.ScrollText
	}
	return icons.BotMessageSquare
}

// documentTitle is what a document's row is called: a command as the user types it, after a "/".
func documentTitle(category, name string) string {
	if category == agents.CategoryCommands {
		return "/" + name
	}
	return name
}

// documentLine is the line under a document's row: its description, or the first line of its
// body when it has none, as a rule never does.
func documentLine(description, body string) string {
	if description != "" {
		return firstLine(description)
	}
	return firstLine(body)
}

// documentsTab keeps the library's documents of category, each with its agents' switches, then
// lists the documents agents hold that the library does not.
func (w *window) documentsTab(category string) {
	l := &w.model.library
	tab := documentsTab(category)
	documents := l.view.Library.Documents(category)
	w.intro(w.documentsIntro(category))
	add := func() {
		ui.Part("add")
		if w.textButton(w.documentsAdd(category), icons.Plus, buttonAction, len(documents) >= maxLibraryItems) {
			ui.After(func() { w.model.openDocument(category, "") })
		}
	}
	if len(documents) == 0 {
		title, text := w.documentsEmpty(category)
		w.empty(title, text, add)
	} else {
		shown := l.shownDocuments(category)
		w.libraryFilterBar()
		w.itemsHead(tab, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(documents), l.filtered()), add)
		if len(shown) == 0 {
			w.noMatches()
		} else {
			w.card().Children(func() {
				for i, document := range shown {
					ui.Key(document.Name)
					ui.Column().FillWidth().Children(func() {
						if i > 0 {
							w.rule()
						}
						w.documentRow(category, document)
					})
				}
			})
		}
	}
	w.foundDocuments(category)
}

// documentRow is a library document's row: a click on it or its pencil edits it, its switches
// write it into agents or take it out, and the bin removes it. The buttons show while the pointer
// or the keyboard is on the row.
func (w *window) documentRow(category string, document agents.LibraryDocument) {
	l := &w.model.library
	name := document.Name
	item := documentItem(category, name)
	title := documentTitle(category, name)
	row := hoverRow(ui.Row().FillWidth().Height(itemRowHeight).Shrink(0).PadSides(0, 10, 0, itemInset).Gap(10).Items(ui.Center))
	row.Children(func() {
		w.pickBox(documentsTab(category), name, title, false)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.documents.edit", map[string]string{"name": title})
		ui.Part("open")
		open := w.itemOpen(label)
		open.Children(func() {
			w.itemGlyph(documentIcon(category))
			w.itemText(title, func() {
				ui.Part("tags")
				w.documentTags(document.Fields)
			}, documentLine(document.Description, document.Body), false)
		})
		ui.Part("agents")
		w.chips(tabCategory(documentsTab(category)), name, item, l.view.States.Documents(category)[name], func(agent, state string) {
			w.documentChip(category, name, agent, state)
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
			ui.After(func() { w.model.openDocument(category, name) })
		}
		if remove.Clicked() {
			ui.After(func() { w.askRemoveDocument(category, name) })
		}
	})
}

// documentTags are the tags of a document's fields: the model, the argument a command takes, and
// the tools a subagent may use or the paths a rule applies to, counted, with the names in the
// tooltip.
func (w *window) documentTags(fields agents.DocumentFields) {
	if fields.Model != "" {
		w.rowCodeTag(fields.Model, tagFaint)
	}
	if fields.ArgumentHint != "" {
		w.rowCodeTag(fields.ArgumentHint, tagFaint)
	}
	if n := len(fields.Tools); n > 0 {
		text := plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.toolsCountOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.subagents.toolsCount", map[string]string{"count": strconv.Itoa(n)}))
		ui.Part("tools")
		w.tipTag(text, strings.Join(fields.Tools, "\n"), tagPlain)
	}
	if n := len(fields.Paths); n > 0 {
		text := plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.rules.pathsCountOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.rules.pathsCount", map[string]string{"count": strconv.Itoa(n)}))
		ui.Part("paths")
		w.tipTag(text, strings.Join(fields.Paths, "\n"), tagPlain)
	}
}

// documentChip writes the library's document into an agent or takes it out; over a document of the
// name that is not the library's as Lithe wrote it, it asks first, since writing replaces it.
func (w *window) documentChip(category, name, agent, state string) {
	m := w.model
	if state != agents.ItemConflict {
		m.toggleDocument(category, name, agent, state)
		return
	}
	shown := w.agentLabel(agent)
	m.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.documents.confirmReplaceTitle", map[string]string{"name": documentTitle(category, name), "agent": shown}),
		i18n.SharedFormat(w.lang, "desktop.aiWindow.library.documents.confirmReplaceText", map[string]string{"agent": shown}),
		i18n.Shared(w.lang, "desktop.aiWindow.library.replace"),
		func() { m.toggleDocument(category, name, agent, state) })
}

// documentChipTip is an agent's switch on a document's row: whether it holds the library's
// document, why it cannot take it, and the fields of the document it does not keep.
func (w *window) documentChipTip(category string, agent agents.LibraryAgent, state string, detail agents.ItemDetail) (string, bool) {
	name := w.libraryName(agent)
	unread := agent.ReadError != "" || !documentsUsable(category, agent)
	var tip string
	usable := false
	switch {
	case unread || state == "":
		tip = i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.unread", map[string]string{"agent": name})
	case !agent.Editable:
		tip = i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.notEditable", map[string]string{"agent": name})
	case state == agents.ItemOn:
		tip, usable = i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.on", map[string]string{"agent": name}), true
	case state == agents.ItemOff:
		tip, usable = i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.off", map[string]string{"agent": name}), true
	case state == agents.ItemConflict && detail.Reason == "":
		tip, usable = i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.documentConflict", map[string]string{"agent": name}), true
	default:
		tip = w.documentBlockedTip(name, detail.Reason)
	}
	if len(detail.UnsupportedFields) > 0 && !unread {
		tip += "\n" + i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.serverFieldsLeft", map[string]string{"fields": w.documentFieldNames(detail.UnsupportedFields)})
	}
	return tip, usable
}

// documentBlockedTip says why the library's document cannot go into an agent, by the reason Core
// gives.
func (w *window) documentBlockedTip(agent, reason string) string {
	switch reason {
	case "agentLibrary.noTarget":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.documentNoTarget", map[string]string{"agent": agent})
	case "agentLibrary.fieldUnsupported":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.documentField", map[string]string{"agent": agent})
	case "agentLibrary.fileTaken":
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.documentFileTaken", map[string]string{"agent": agent})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.chip.documentUnsupported", map[string]string{"agent": agent})
}

// documentFieldNames names the fields of a document as the dialog does, in their order; a field
// Lithe has no words for is named as Core gives it.
func (w *window) documentFieldNames(fields []string) string {
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		switch field {
		case agents.FieldModel:
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.model"))
		case agents.FieldEffort:
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.effort"))
		case agents.FieldTools:
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.tools"))
		case agents.FieldSkills:
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.skills"))
		case agents.FieldMCPServers:
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.mcpServers"))
		case agents.FieldArgumentHint:
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.argumentHint"))
		case agents.FieldPaths:
			names = append(names, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.paths"))
		default:
			names = append(names, field)
		}
	}
	return strings.Join(names, i18n.Shared(w.lang, "desktop.aiWindow.library.separator"))
}

// askRemoveDocument asks before the library's document goes, saying which agents lose it.
func (w *window) askRemoveDocument(category, name string) {
	on := w.agentLabels(agentsWith(w.model.library.view.States.Documents(category)[name], agents.ItemOn))
	w.model.ask(w.documentRemoveTitle(category, documentTitle(category, name)), w.removeText(on),
		i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), func() {
			w.model.removeDocuments(category, []string{name}, "aiWindow.library."+category+".remove")
		})
}

// documentDialog adds a document to the library or edits one: its name, its description where the
// category has one, its text, and the fields of its category.
func (w *window) documentDialog() {
	p := &w.pal
	l := &w.model.library
	d := &l.document
	category := d.category
	title := w.documentDialogTitle(category, d.editing == "")
	ui.Modal(&d.open, title, ui.ModalSpec{Width: documentDialogWidth}, func() {
		ui.Part("body")
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(serverDialogBodyHeight).PadRight(10).Gap(12).Children(func() {
			nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.name")
			ui.Part("nameField")
			w.field(nameLabel, func() {
				ui.Part("name")
				ui.TextField(&d.name, nameLabel, w.documentNamePlaceholder(category)).FillWidth().Mono()
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.documents.nameHelp")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
			})
			if category != agents.CategoryRules {
				label := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.description")
				if category == agents.CategoryCommands {
					label = i18n.Shared(w.lang, "desktop.aiWindow.library.documents.descriptionOptional")
				}
				ui.Part("descriptionField")
				w.field(label, func() {
					ui.Part("description")
					ui.TextArea(&d.description, label, w.documentDescriptionPlaceholder(category)).FillWidth().Height(documentDescriptionHeight).FontSize(12.5)
				})
			}
			bodyLabel := w.documentBodyLabel(category)
			ui.Part("bodyField")
			w.field(bodyLabel, func() {
				ui.Part("body")
				ui.TextArea(&d.body, bodyLabel, w.documentBodyPlaceholder(category)).FillWidth().Height(documentBodyHeight).FontSize(12.5)
			})
			ui.Part("fields")
			w.documentFields(d)
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.library.documents.fieldsNote")).FontSize(11.5).Color(p.faint).LineHeight(17).FillWidth()
			if d.problem != "" {
				ui.Wrap(w.documentProblemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
			}
		})
	}, func() {
		if d.editing != "" {
			ui.Part("remove")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDanger, false) {
				name := d.editing
				ui.After(func() {
					d.open = false
					w.askRemoveDocument(category, name)
				})
			}
		}
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			ui.After(func() { d.open = false })
		}
		ui.Part("save")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
			ui.After(w.model.saveDocument)
		}
	})
}

// documentFields are the dialog's fields of the document's category: a subagent's model, effort,
// tools, skills and MCP servers; a command's argument hint and model; a rule's paths. Each field
// is the CLI's to read, so it is typed as the agent's CLI names it.
func (w *window) documentFields(d *documentDialog) {
	text := func(part string, value *string, label, help, placeholder string) {
		ui.Part(part + "Field")
		w.helpField(label, help, func() {
			ui.Part(part)
			ui.TextField(value, label, placeholder).FillWidth().Mono()
		})
	}
	list := func(part string, value *string, label, help string) {
		ui.Part(part + "Field")
		w.helpField(label, help, func() {
			ui.Part(part)
			ui.TextArea(value, label, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.listPlaceholder")).FillWidth().Height(documentListHeight).FontSize(12)
		})
	}
	model := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.model")
	modelHelp := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.modelHelp")
	defaultValue := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.defaultPlaceholder")
	switch d.category {
	case agents.CategorySubagents:
		ui.Part("models")
		ui.Row().FillWidth().Gap(10).Children(func() {
			ui.Part("model")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				text("model", &d.model, model, modelHelp, defaultValue)
			})
			ui.Part("effort")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				text("effort", &d.effort, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.effort"),
					i18n.Shared(w.lang, "desktop.aiWindow.library.documents.effortHelp"), defaultValue)
			})
		})
		// The three lists lie side by side: their entries are short names.
		ui.Part("lists")
		ui.Row().FillWidth().Gap(10).Children(func() {
			ui.Part("tools")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				list("tools", &d.tools, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.tools"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.toolsHelp"))
			})
			ui.Part("skills")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				list("skills", &d.skills, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.skills"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.skillsHelp"))
			})
			ui.Part("servers")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				list("servers", &d.servers, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.mcpServers"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.mcpServersHelp"))
			})
		})
	case agents.CategoryCommands:
		ui.Part("hints")
		ui.Row().FillWidth().Gap(10).Children(func() {
			ui.Part("hint")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				text("argumentHint", &d.argumentHint, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.argumentHint"),
					i18n.Shared(w.lang, "desktop.aiWindow.library.documents.argumentHintHelp"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.argumentHintPlaceholder"))
			})
			ui.Part("model")
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				text("model", &d.model, model, modelHelp, defaultValue)
			})
		})
	default:
		list("paths", &d.paths, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.paths"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.pathsHelp"))
	}
}

// documentProblemText says why the dialog's document was not saved.
func (w *window) documentProblemText(key string) string {
	switch key {
	case "desktop.aiWindow.library.documents.problem.name":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.documents.problem.name")
	case "desktop.aiWindow.library.documents.problem.nameTaken":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.documents.problem.nameTaken")
	case "desktop.aiWindow.library.documents.problem.descriptionRequired":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.documents.problem.descriptionRequired")
	case "desktop.aiWindow.library.documents.problem.description":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.documents.problem.description")
	case "desktop.aiWindow.library.documents.problem.body":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.documents.problem.body")
	case "desktop.aiWindow.library.documents.problem.field":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.documents.problem.field")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.documents.problem.full")
}

// What agents hold outside the library.

// foundDocuments lists the documents of category agents hold that the library does not hold as it
// is, one row for each name with the agents that hold it, after a note for each agent whose
// directory Lithe could not read. Each can be brought into the library or, when it is the user's
// own, removed from the agent in the copies under the row.
func (w *window) foundDocuments(category string) {
	l := &w.model.library
	for _, agent := range l.view.Agents {
		if documents := agent.Documents(category); documents != nil && documents.Error != "" {
			w.aside(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.documents.unreadable",
				map[string]string{"agent": w.libraryName(agent), "path": w.homeText(documents.Path)}))
		}
	}
	groups := l.foundDocumentGroups(category)
	if len(groups) == 0 {
		return
	}
	names := make([]string, len(groups))
	for i, group := range groups {
		names[i] = documentTitle(category, group.key)
	}
	ui.Part("found")
	w.foundBanner(documentsTab(category), names, func() {
		for _, group := range groups {
			ui.Key(group.key)
			ui.Column().FillWidth().Children(func() {
				w.rule()
				w.foundDocumentGroup(category, group)
			})
		}
	})
}

// foundDocumentGroup is the row of a document by name, and under it, when opened, each agent's
// copy. Core says whether the library can take it in and from which agent's file, or why not.
func (w *window) foundDocumentGroup(category string, group foundGroup[heldDocument]) {
	l := &w.model.library
	found := group.holders[0].group
	description := ""
	for _, held := range group.holders {
		if description == "" {
			description = held.document.Description
		}
	}
	source, importable := documentImport(group)
	holders := heldAgents(group, func(held heldDocument) agents.LibraryAgent { return held.agent })
	tags := func() {
		w.copiesTag(len(group.holders))
		if found.Variants > 1 {
			w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.variants", map[string]string{"count": strconv.Itoa(found.Variants)}), tagFaint)
		}
	}
	trailing := func() {
		if !importable {
			ui.Part("reason")
			w.documentFoundReason(found.Reason)
			return
		}
		busy := l.busy(documentItem(category, group.key)) || l.busy(tabBusyKey(documentsTab(category)))
		ui.Part("bring")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, busy) {
			ui.After(func() {
				w.model.bringDocuments(category, []documentSource{source}, "aiWindow.library."+category+".bringIn")
			})
		}
	}
	w.foundGroupRow(documentsTab(category), group.key, documentIcon(category), documentTitle(category, group.key), tags, description, false,
		holders, importable, trailing, func() {
			var keys rowkey.Keys
			for _, held := range group.holders {
				// An agent can hold two documents of one name, its own and one its CLI installed.
				base := held.agent.Agent + "\x00" + held.document.Origin + "\x00" + held.document.File
				ui.Key(keys.Next(base))
				ui.Column().FillWidth().Children(func() {
					w.rule()
					w.foundDocument(category, held)
				})
			}
		})
}

// documentFoundReason is why the library cannot take a found document in, as a tag: a name it
// holds already, a full library, a document only the CLI installed, or, in its tooltip, any other
// code Core gives.
func (w *window) documentFoundReason(reason string) {
	switch reason {
	case "agentLibrary.itemExists":
		w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.nameTaken"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.documents.nameTakenTip"), tagFaint)
	case "agentLibrary.libraryFull":
		w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.found.libraryFull"), tagFaint)
	case "agentLibrary.notInAgent":
		w.rowTag(i18n.Shared(w.lang, "desktop.aiWindow.library.installedByAgent"), tagFaint)
	default:
		w.tipTag(i18n.Shared(w.lang, "desktop.aiWindow.library.found.notImportable"), w.failureText(reason), tagWarn)
	}
}

// foundDocument is the row of one agent's copy of a document: which of the group's distinct copies
// it is, the file that holds it, and, for one of the user's own files, a remove from the agent.
func (w *window) foundDocument(category string, held heldDocument) {
	l := &w.model.library
	agent, document := held.agent, held.document
	sub := document.Description
	if document.File != "" {
		sub = document.File
	}
	w.foundRow(documentIcon(category), documentTitle(category, document.Name), sub, document.File != "", agent, func() {
		if held.group.Variants > 1 {
			w.rowTag(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.variant", map[string]string{"number": strconv.Itoa(held.copy.Variant + 1)}), tagFaint)
		}
		if document.Origin == agents.OriginAgent {
			w.origin(document.Provider)
			return
		}
		if !documentRemovable(category, agent, document) {
			return
		}
		name, key := document.Name, agent.Agent
		item := "agentDocument:" + key + "\x00" + category + "\x00" + name
		shown := w.libraryName(agent)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.removeFromAgent", map[string]string{"agent": shown})
		ui.Part("removeFrom")
		if w.textButton(label, gfx.Icon{}, buttonDanger, l.busy(item)) {
			title := documentTitle(category, name)
			ui.After(func() {
				w.model.ask(i18n.SharedFormat(w.lang, "desktop.aiWindow.library.confirmRemoveFromAgentTitle", map[string]string{"name": title, "agent": shown}),
					i18n.Shared(w.lang, "desktop.aiWindow.library.documents.confirmRemoveFromAgentText"),
					i18n.Shared(w.lang, "desktop.aiWindow.library.remove"),
					func() { w.model.apply(key, item, agents.LibraryChange{Category: category, Op: "remove", Name: name}) })
			})
		}
	})
}

// The words of each category.

// documentsIntro says what the documents of category are and how the tab gives them to agents.
func (w *window) documentsIntro(category string) string {
	switch category {
	case agents.CategoryCommands:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.intro")
	case agents.CategoryRules:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.rules.intro")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.intro")
}

// documentsAdd is the button that adds a document of category.
func (w *window) documentsAdd(category string) string {
	switch category {
	case agents.CategoryCommands:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.add")
	case agents.CategoryRules:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.rules.add")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.add")
}

// documentsEmpty is what the tab of an empty category says.
func (w *window) documentsEmpty(category string) (string, string) {
	switch category {
	case agents.CategoryCommands:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.emptyTitle"), i18n.Shared(w.lang, "desktop.aiWindow.library.commands.emptyText")
	case agents.CategoryRules:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.rules.emptyTitle"), i18n.Shared(w.lang, "desktop.aiWindow.library.rules.emptyText")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.emptyTitle"), i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.emptyText")
}

// documentDialogTitle is the title of the dialog that adds a document of category, or edits one.
func (w *window) documentDialogTitle(category string, adding bool) string {
	switch {
	case category == agents.CategoryCommands && adding:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.addTitle")
	case category == agents.CategoryCommands:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.editTitle")
	case category == agents.CategoryRules && adding:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.rules.addTitle")
	case category == agents.CategoryRules:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.rules.editTitle")
	case adding:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.addTitle")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.editTitle")
}

// documentRemoveTitle asks whether the document called title goes.
func (w *window) documentRemoveTitle(category, title string) string {
	switch category {
	case agents.CategoryCommands:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.commands.confirmRemoveTitle", map[string]string{"name": title})
	case agents.CategoryRules:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.rules.confirmRemoveTitle", map[string]string{"name": title})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.subagents.confirmRemoveTitle", map[string]string{"name": title})
}

// documentNamePlaceholder is an example name of a document of category.
func (w *window) documentNamePlaceholder(category string) string {
	switch category {
	case agents.CategoryCommands:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.namePlaceholder")
	case agents.CategoryRules:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.rules.namePlaceholder")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.namePlaceholder")
}

// documentDescriptionPlaceholder says what a description of a document of category is for.
func (w *window) documentDescriptionPlaceholder(category string) string {
	if category == agents.CategoryCommands {
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.descriptionPlaceholder")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.descriptionPlaceholder")
}

// documentBodyLabel names the text of a document of category.
func (w *window) documentBodyLabel(category string) string {
	switch category {
	case agents.CategoryCommands:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.body")
	case agents.CategoryRules:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.rules.body")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.body")
}

// documentBodyPlaceholder says what the text of a document of category holds.
func (w *window) documentBodyPlaceholder(category string) string {
	switch category {
	case agents.CategoryCommands:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.commands.bodyPlaceholder")
	case agents.CategoryRules:
		return i18n.Shared(w.lang, "desktop.aiWindow.library.rules.bodyPlaceholder")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.bodyPlaceholder")
}
