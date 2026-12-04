package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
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
func (w *window) documentsTab(c ui.C, category string) {
	l := &w.model.library
	tab := documentsTab(category)
	documents := l.view.Library.Documents(category)
	w.intro(c, w.documentsIntro(category))
	add := func() {
		if w.textButton(c.Part("add"), w.documentsAdd(category), icons.Plus, buttonAction, len(documents) >= maxLibraryItems) {
			c.After(func() { w.model.openDocument(category, "") })
		}
	}
	if len(documents) == 0 {
		title, text := w.documentsEmpty(category)
		w.empty(c, title, text, add)
	} else {
		shown := l.shownDocuments(category)
		w.libraryFilterBar(c)
		w.itemsHead(c, tab, i18n.Shared(w.lang, "desktop.aiWindow.library.inLibrary"), libraryShown(len(shown), len(documents), l.filtered()), add)
		if len(shown) == 0 {
			w.noMatches(c)
		} else {
			w.card(c).Children(func() {
				for i, document := range shown {
					ui.Column(c.Key(document.Name)).FillWidth().Children(func() {
						if i > 0 {
							w.rule(c)
						}
						w.documentRow(c, category, document)
					})
				}
			})
		}
	}
	w.foundDocuments(c, category)
}

// documentRow is a library document's row: a click on it or its pencil edits it, its switches
// write it into agents or take it out, and the bin removes it. The buttons show while the pointer
// or the keyboard is on the row.
func (w *window) documentRow(c ui.C, category string, document agents.LibraryDocument) {
	l := &w.model.library
	name := document.Name
	item := documentItem(category, name)
	title := documentTitle(category, name)
	row := hoverRow(c, ui.Row(c).FillWidth().Height(itemRowHeight).Shrink(0).PadSides(0, 10, 0, itemInset).Gap(10).Items(ui.Center))
	row.Children(func() {
		w.pickBox(c, documentsTab(category), name, title, false)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.documents.edit", map[string]string{"name": title})
		open := w.itemOpen(c.Part("open"), label)
		open.Children(func() {
			w.itemGlyph(c, documentIcon(category))
			w.itemText(c, title, func() { w.documentTags(c.Part("tags"), document.Fields) }, documentLine(document.Description, document.Body), false)
		})
		w.chips(c.Part("agents"), tabCategory(documentsTab(category)), name, item, l.view.States.Documents(category)[name], func(agent, state string) {
			w.documentChip(category, name, agent, state)
		})
		var edit, remove ui.Box
		reveal(c.Part("actions"), row).Children(func() {
			edit = w.rowButton(c.Part("edit"), icons.Pencil, label, false)
			remove = w.rowButton(c.Part("remove"), icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), l.busy(item))
		})
		if open.Clicked() || edit.Clicked() {
			c.After(func() { w.model.openDocument(category, name) })
		}
		if remove.Clicked() {
			c.After(func() { w.askRemoveDocument(category, name) })
		}
	})
}

// documentTags are the tags of a document's fields: the model, the argument a command takes, and
// the tools a subagent may use or the paths a rule applies to, counted, with the names in the
// tooltip.
func (w *window) documentTags(c ui.C, fields agents.DocumentFields) {
	if fields.Model != "" {
		w.rowCodeTag(c, fields.Model, tagFaint)
	}
	if fields.ArgumentHint != "" {
		w.rowCodeTag(c, fields.ArgumentHint, tagFaint)
	}
	if n := len(fields.Tools); n > 0 {
		text := plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.subagents.toolsCountOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.subagents.toolsCount", map[string]string{"count": strconv.Itoa(n)}))
		w.tipTag(c.Part("tools"), text, strings.Join(fields.Tools, "\n"), tagPlain)
	}
	if n := len(fields.Paths); n > 0 {
		text := plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.rules.pathsCountOne"),
			i18n.SharedFormat(w.lang, "desktop.aiWindow.library.rules.pathsCount", map[string]string{"count": strconv.Itoa(n)}))
		w.tipTag(c.Part("paths"), text, strings.Join(fields.Paths, "\n"), tagPlain)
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
func (w *window) documentDialog(c ui.C) {
	p := &w.pal
	l := &w.model.library
	d := &l.document
	category := d.category
	title := w.documentDialogTitle(category, d.editing == "")
	ui.Modal(c, &d.open, title, ui.ModalSpec{Width: documentDialogWidth}, func() {
		ui.Scroll(c.Part("body")).Scrollbars().FillWidth().MaxHeight(serverDialogBodyHeight).PadRight(10).Gap(12).Children(func() {
			nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.name")
			w.field(c.Part("nameField"), nameLabel, func() {
				ui.TextField(c.Part("name"), &d.name, nameLabel, w.documentNamePlaceholder(category)).FillWidth().Mono()
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.nameHelp")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
			})
			if category != agents.CategoryRules {
				label := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.description")
				if category == agents.CategoryCommands {
					label = i18n.Shared(w.lang, "desktop.aiWindow.library.documents.descriptionOptional")
				}
				w.field(c.Part("descriptionField"), label, func() {
					ui.TextArea(c.Part("description"), &d.description, label, w.documentDescriptionPlaceholder(category)).FillWidth().Height(documentDescriptionHeight).FontSize(12.5)
				})
			}
			bodyLabel := w.documentBodyLabel(category)
			w.field(c.Part("bodyField"), bodyLabel, func() {
				ui.TextArea(c.Part("body"), &d.body, bodyLabel, w.documentBodyPlaceholder(category)).FillWidth().Height(documentBodyHeight).FontSize(12.5)
			})
			w.documentFields(c.Part("fields"), d)
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.fieldsNote")).FontSize(11.5).Color(p.faint).LineHeight(17).FillWidth()
			if d.problem != "" {
				ui.Wrap(c, w.documentProblemText(d.problem)).FontSize(12).Color(p.red).FillWidth()
			}
		})
	}, func() {
		if d.editing != "" {
			if w.textButton(c.Part("remove"), i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), gfx.Icon{}, buttonDanger, false) {
				name := d.editing
				c.After(func() {
					d.open = false
					w.askRemoveDocument(category, name)
				})
			}
		}
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			c.After(func() { d.open = false })
		}
		if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, false) {
			c.After(w.model.saveDocument)
		}
	})
}

// documentFields are the dialog's fields of the document's category: a subagent's model, effort,
// tools, skills and MCP servers; a command's argument hint and model; a rule's paths. Each field
// is the CLI's to read, so it is typed as the agent's CLI names it.
func (w *window) documentFields(c ui.C, d *documentDialog) {
	text := func(part string, value *string, label, help, placeholder string) {
		w.helpField(c.Part(part+"Field"), label, help, func() {
			ui.TextField(c.Part(part), value, label, placeholder).FillWidth().Mono()
		})
	}
	list := func(part string, value *string, label, help string) {
		w.helpField(c.Part(part+"Field"), label, help, func() {
			ui.TextArea(c.Part(part), value, label, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.listPlaceholder")).FillWidth().Height(documentListHeight).FontSize(12)
		})
	}
	model := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.model")
	modelHelp := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.modelHelp")
	defaultValue := i18n.Shared(w.lang, "desktop.aiWindow.library.documents.defaultPlaceholder")
	switch d.category {
	case agents.CategorySubagents:
		ui.Row(c.Part("models")).FillWidth().Gap(10).Children(func() {
			ui.Column(c.Part("model")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				text("model", &d.model, model, modelHelp, defaultValue)
			})
			ui.Column(c.Part("effort")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				text("effort", &d.effort, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.effort"),
					i18n.Shared(w.lang, "desktop.aiWindow.library.documents.effortHelp"), defaultValue)
			})
		})
		// The three lists lie side by side: their entries are short names.
		ui.Row(c.Part("lists")).FillWidth().Gap(10).Children(func() {
			ui.Column(c.Part("tools")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				list("tools", &d.tools, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.tools"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.toolsHelp"))
			})
			ui.Column(c.Part("skills")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				list("skills", &d.skills, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.skills"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.skillsHelp"))
			})
			ui.Column(c.Part("servers")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				list("servers", &d.servers, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.mcpServers"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.mcpServersHelp"))
			})
		})
	case agents.CategoryCommands:
		ui.Row(c.Part("hints")).FillWidth().Gap(10).Children(func() {
			ui.Column(c.Part("hint")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				text("argumentHint", &d.argumentHint, i18n.Shared(w.lang, "desktop.aiWindow.library.documents.argumentHint"),
					i18n.Shared(w.lang, "desktop.aiWindow.library.documents.argumentHintHelp"), i18n.Shared(w.lang, "desktop.aiWindow.library.documents.argumentHintPlaceholder"))
			})
			ui.Column(c.Part("model")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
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
func (w *window) foundDocuments(c ui.C, category string) {
	l := &w.model.library
	for _, agent := range l.view.Agents {
		if documents := agent.Documents(category); documents != nil && documents.Error != "" {
			w.aside(c.Key("unread\x00"+agent.Agent), i18n.SharedFormat(w.lang, "desktop.aiWindow.library.documents.unreadable",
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
	w.foundBanner(c.Part("found"), documentsTab(category), names, func() {
		for _, group := range groups {
			ui.Column(c.Key(group.key)).FillWidth().Children(func() {
				w.rule(c)
				w.foundDocumentGroup(c, category, group)
			})
		}
	})
}

// foundDocumentGroup is the row of a document by name, and under it, when opened, each agent's
// copy. Core says whether the library can take it in and from which agent's file, or why not.
func (w *window) foundDocumentGroup(c ui.C, category string, group foundGroup[heldDocument]) {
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
		w.copiesTag(c, len(group.holders))
		if found.Variants > 1 {
			w.rowTag(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.variants", map[string]string{"count": strconv.Itoa(found.Variants)}), tagFaint)
		}
	}
	trailing := func() {
		if !importable {
			w.documentFoundReason(c.Part("reason"), found.Reason)
			return
		}
		busy := l.busy(documentItem(category, group.key)) || l.busy(tabBusyKey(documentsTab(category)))
		if w.textButton(c.Part("bring"), i18n.Shared(w.lang, "desktop.aiWindow.library.bringIn"), gfx.Icon{}, buttonAction, busy) {
			c.After(func() {
				w.model.bringDocuments(category, []documentSource{source}, "aiWindow.library."+category+".bringIn")
			})
		}
	}
	w.foundGroupRow(c, documentsTab(category), group.key, documentIcon(category), documentTitle(category, group.key), tags, description, false,
		holders, importable, trailing, func() {
			var keys rowkey.Keys
			for _, held := range group.holders {
				// An agent can hold two documents of one name, its own and one its CLI installed.
				base := held.agent.Agent + "\x00" + held.document.Origin + "\x00" + held.document.File
				ui.Column(c.Key(keys.Next(base))).FillWidth().Children(func() {
					w.rule(c)
					w.foundDocument(c, category, held)
				})
			}
		})
}

// documentFoundReason is why the library cannot take a found document in, as a tag: a name it
// holds already, a full library, a document only the CLI installed, or, in its tooltip, any other
// code Core gives.
func (w *window) documentFoundReason(c ui.C, reason string) {
	switch reason {
	case "agentLibrary.itemExists":
		w.tipTag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.servers.nameTaken"),
			i18n.Shared(w.lang, "desktop.aiWindow.library.documents.nameTakenTip"), tagFaint)
	case "agentLibrary.libraryFull":
		w.rowTag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.found.libraryFull"), tagFaint)
	case "agentLibrary.notInAgent":
		w.rowTag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.installedByAgent"), tagFaint)
	default:
		w.tipTag(c, i18n.Shared(w.lang, "desktop.aiWindow.library.found.notImportable"), w.failureText(reason), tagWarn)
	}
}

// foundDocument is the row of one agent's copy of a document: which of the group's distinct copies
// it is, the file that holds it, and, for one of the user's own files, a remove from the agent.
func (w *window) foundDocument(c ui.C, category string, held heldDocument) {
	l := &w.model.library
	agent, document := held.agent, held.document
	sub := document.Description
	if document.File != "" {
		sub = document.File
	}
	w.foundRow(c, documentIcon(category), documentTitle(category, document.Name), sub, document.File != "", agent, func() {
		if held.group.Variants > 1 {
			w.rowTag(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.found.variant", map[string]string{"number": strconv.Itoa(held.copy.Variant + 1)}), tagFaint)
		}
		if document.Origin == agents.OriginAgent {
			w.origin(c, document.Provider)
			return
		}
		if !documentRemovable(category, agent, document) {
			return
		}
		name, key := document.Name, agent.Agent
		item := "agentDocument:" + key + "\x00" + category + "\x00" + name
		shown := w.libraryName(agent)
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.removeFromAgent", map[string]string{"agent": shown})
		if w.textButton(c.Part("removeFrom"), label, gfx.Icon{}, buttonDanger, l.busy(item)) {
			title := documentTitle(category, name)
			c.After(func() {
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
