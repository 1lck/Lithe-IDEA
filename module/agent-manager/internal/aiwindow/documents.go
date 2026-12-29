package aiwindow

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Subagents, slash commands and rules: documents the user keeps once in the library, each of which
// Core writes into an agent as one file in its CLI's own format, in the directory the agent's
// plugin declares for the category. Core reads no CLI's format, so it tells whether an agent holds
// the library's document by what it recorded when it wrote the file: a file changed since, or a
// document edited in the library since, is a conflict until it is put again.

// The limits of a library document, as agentLibrary.save checks them.
const (
	maxDocumentName        = 64
	maxDocumentDescription = 8192
	maxDocumentBody        = 128 << 10
	maxDocumentField       = 512
	maxDocumentEntries     = 64
)

// tabDocuments is the document category tab keeps, and whether it keeps one.
func tabDocuments(tab libraryTab) (string, bool) {
	switch tab {
	case librarySubagents:
		return agents.CategorySubagents, true
	case libraryCommands:
		return agents.CategoryCommands, true
	case libraryRules:
		return agents.CategoryRules, true
	}
	return "", false
}

// documentsTab is the tab of the document category.
func documentsTab(category string) libraryTab {
	switch category {
	case agents.CategoryCommands:
		return libraryCommands
	case agents.CategoryRules:
		return libraryRules
	}
	return librarySubagents
}

// categoryDocuments is the document category of the item category, and whether it is one.
func categoryDocuments(category itemCategory) (string, bool) {
	switch category {
	case categorySubagents:
		return agents.CategorySubagents, true
	case categoryCommands:
		return agents.CategoryCommands, true
	case categoryRules:
		return agents.CategoryRules, true
	}
	return "", false
}

// documentItem is the name a change of the library's document of category named name marks busy.
func documentItem(category, name string) string { return category + ":" + name }

// documentDialog edits a library document of category: a new one, or the one named editing. The
// text fields are model, effort and argumentHint; tools, skills, servers and paths hold one entry
// per line. Only the fields of the category are saved.
type documentDialog struct {
	open                        bool
	category, editing           string
	name, description, body     string
	model, effort, argumentHint string
	tools, skills, servers      string
	paths                       string
	problem                     string
}

// shownDocuments are the library's documents of category the page shows: Core's matches of the
// filter, else all.
func (l *libraryModel) shownDocuments(category string) []agents.LibraryDocument {
	var keys []string
	if l.filtered() {
		keys = l.view.Matches.Documents(category)
	}
	return matched(l.view.Library.Documents(category), func(document agents.LibraryDocument) string { return document.Name }, keys, l.filtered())
}

// libraryDocument is the library's document of category named name, and whether there is one.
func (l *libraryModel) libraryDocument(category, name string) (agents.LibraryDocument, bool) {
	for _, document := range l.view.Library.Documents(category) {
		if document.Name == name {
			return document, true
		}
	}
	return agents.LibraryDocument{}, false
}

// documentsUsable says the agent's directory of category was read, so its documents can be put
// in it or taken out.
func documentsUsable(category string, agent agents.LibraryAgent) bool {
	documents := agent.Documents(category)
	return documents != nil && documents.Error == ""
}

// openDocument opens the document dialog on the library's document of category named name, or on
// a new one for "".
func (m *Model) openDocument(category, name string) {
	d := documentDialog{open: true, category: category, editing: name}
	if document, ok := m.library.libraryDocument(category, name); ok {
		f := document.Fields
		d.name, d.description, d.body = document.Name, document.Description, document.Body
		d.model, d.effort, d.argumentHint = f.Model, f.Effort, f.ArgumentHint
		d.tools, d.skills, d.servers = strings.Join(f.Tools, "\n"), strings.Join(f.Skills, "\n"), strings.Join(f.MCPServers, "\n")
		d.paths = strings.Join(f.Paths, "\n")
	}
	m.library.document = d
}

// document is the document the dialog describes, or the i18n key of why it is not one. A
// description, a body and the text fields lose the spaces at their ends, as Core compares them.
func (d *documentDialog) document() (agents.LibraryDocument, string) {
	document := agents.LibraryDocument{Name: strings.TrimSpace(d.name), Body: strings.TrimSpace(d.body)}
	if !validDocumentName(document.Name) {
		return document, "desktop.aiWindow.library.documents.problem.name"
	}
	if d.category != agents.CategoryRules {
		document.Description = strings.TrimSpace(d.description)
	}
	switch {
	case d.category == agents.CategorySubagents && document.Description == "":
		return document, "desktop.aiWindow.library.documents.problem.descriptionRequired"
	case utf8.RuneCountInString(document.Description) > maxDocumentDescription || strings.ContainsRune(document.Description, 0):
		return document, "desktop.aiWindow.library.documents.problem.description"
	}
	if document.Body == "" || len(document.Body) > maxDocumentBody || strings.ContainsRune(document.Body, 0) {
		return document, "desktop.aiWindow.library.documents.problem.body"
	}
	var ok bool
	f := &document.Fields
	switch d.category {
	case agents.CategorySubagents:
		f.Model, ok = documentText(d.model)
		if ok {
			f.Effort, ok = documentText(d.effort)
		}
		if ok {
			f.Tools, ok = fieldList(d.tools)
		}
		if ok {
			f.Skills, ok = fieldList(d.skills)
		}
		if ok {
			f.MCPServers, ok = fieldList(d.servers)
		}
	case agents.CategoryCommands:
		f.ArgumentHint, ok = documentText(d.argumentHint)
		if ok {
			f.Model, ok = documentText(d.model)
		}
	default:
		f.Paths, ok = fieldList(d.paths)
	}
	if !ok {
		return document, "desktop.aiWindow.library.documents.problem.field"
	}
	return document, ""
}

// documentText is a text field as the dialog edits it: none when blank, else one line of at most 512
// characters without control characters.
func documentText(text string) (string, bool) {
	text = strings.TrimSpace(text)
	return text, validFieldLine(text) || text == ""
}

// fieldList is a list field as the dialog edits it, one entry per line: blank lines are dropped,
// and an entry given twice is kept once.
func fieldList(text string) ([]string, bool) {
	var entries []string
	for _, line := range strings.Split(text, "\n") {
		entry := strings.TrimSpace(line)
		if entry == "" || slices.Contains(entries, entry) {
			continue
		}
		if !validFieldLine(entry) || len(entries) >= maxDocumentEntries {
			return nil, false
		}
		entries = append(entries, entry)
	}
	return entries, true
}

// validFieldLine says text is one line of a document's field: 1 to 512 characters without control
// characters.
func validFieldLine(text string) bool {
	return text != "" && utf8.RuneCountInString(text) <= maxDocumentField && !strings.ContainsFunc(text, unicode.IsControl)
}

// validDocumentName says name may name a library document: 1 to 64 lowercase ASCII letters, digits,
// "-" and "_", starting and ending with a letter or digit, and not a name Windows keeps for a
// device, so it names the same file on every system.
func validDocumentName(name string) bool {
	if name == "" || len(name) > maxDocumentName {
		return false
	}
	edge := func(r byte) bool { return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' }
	if !edge(name[0]) || !edge(name[len(name)-1]) {
		return false
	}
	for i := 0; i < len(name); i++ {
		if r := name[i]; !edge(r) && r != '-' && r != '_' {
			return false
		}
	}
	switch name {
	case "con", "prn", "aux", "nul":
		return false
	}
	if len(name) == 4 && (strings.HasPrefix(name, "com") || strings.HasPrefix(name, "lpt")) && name[3] >= '1' && name[3] <= '9' {
		return false
	}
	return true
}

// sameDocument says two library documents write the same into an agent.
func sameDocument(a, b agents.LibraryDocument) bool {
	f, g := a.Fields, b.Fields
	return a.Name == b.Name && a.Description == b.Description && a.Body == b.Body &&
		f.Model == g.Model && f.Effort == g.Effort && f.ArgumentHint == g.ArgumentHint &&
		slices.Equal(f.Tools, g.Tools) && slices.Equal(f.Skills, g.Skills) &&
		slices.Equal(f.MCPServers, g.MCPServers) && slices.Equal(f.Paths, g.Paths)
}

// saveDocument saves the dialog's document in the library and writes it again into the agents
// that held the document it edits: Core tells a document it wrote by what it wrote, so an edited
// one is a conflict until it is put again. A renamed document leaves those agents under its old
// name and goes in under its new one. The library is saved first, so a failure part way leaves
// it saved and the next read shows each agent as it is.
func (m *Model) saveDocument() {
	l := &m.library
	d := &l.document
	category, old := d.category, d.editing
	document, problem := d.document()
	library := l.savedLibrary()
	documents := library.Documents(category)
	at := -1
	for i, other := range documents {
		switch {
		case other.Name == old && old != "":
			at = i
		case other.Name == document.Name && problem == "":
			problem = "desktop.aiWindow.library.documents.problem.nameTaken"
		}
	}
	if problem == "" && at < 0 && len(documents) >= maxLibraryItems {
		problem = "desktop.aiWindow.library.documents.problem.full"
	}
	if d.problem = problem; problem != "" {
		return
	}
	rewrite := false
	if at >= 0 {
		rewrite = !sameDocument(documents[at], document)
		document = documents[at].Edit(document)
		documents[at] = document
	} else {
		documents = append(documents, document)
	}
	library.SetDocuments(category, documents)
	var on []string
	if rewrite {
		on = agentsWith(l.view.States.Documents(category)[old], agents.ItemOn)
	}
	renamed := old != "" && old != document.Name
	revision := l.view.Revision
	d.open = false
	name := document.Name
	m.change("agentLibrary.save", []string{documentItem(category, old), documentItem(category, name)}, func(ctx context.Context, source Source) error {
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			return err
		}
		for _, key := range on {
			if renamed {
				if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: category, Op: "remove", Name: old}); err != nil {
					return err
				}
			}
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: category, Op: "put", Name: name}); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record("aiWindow.library." + category + ".save")
			m.savedToast()
		}
	})
}

// removeDocuments takes the library's documents of category named names out of the agents that
// hold them as the library wrote them, then out of the library, which one save does for all of
// them. A name the library does not hold is left out; action is what the host's log records.
func (m *Model) removeDocuments(category string, names []string, action string) {
	l := &m.library
	gone := make(map[string]bool, len(names))
	var items []string
	var removals []agentChange
	for _, name := range names {
		if _, ok := l.libraryDocument(category, name); !ok {
			continue
		}
		gone[name] = true
		items = append(items, documentItem(category, name))
		for _, key := range agentsWith(l.view.States.Documents(category)[name], agents.ItemOn) {
			removals = append(removals, agentChange{agent: key, change: agents.LibraryChange{Category: category, Op: "remove", Name: name}})
		}
	}
	if len(items) == 0 {
		return
	}
	library := l.savedLibrary()
	kept := slices.DeleteFunc(library.Documents(category), func(document agents.LibraryDocument) bool { return gone[document.Name] })
	library.SetDocuments(category, kept)
	revision := l.view.Revision
	l.document.open = false
	m.change("agentLibrary.save", items, func(ctx context.Context, source Source) error {
		for _, removal := range removals {
			if _, err := source.ApplyLibrary(ctx, removal.agent, removal.change); err != nil {
				return err
			}
		}
		_, err := source.SaveLibrary(ctx, revision, library)
		return err
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.removedToast()
		}
	})
}

// toggleDocument puts the library's document of category named name into an agent or takes it
// out, by the agent's state of it.
func (m *Model) toggleDocument(category, name, agent, state string) {
	change := agents.LibraryChange{Category: category, Op: "put", Name: name}
	switch state {
	case agents.ItemOn:
		change.Op = "remove"
	case agents.ItemOff, agents.ItemConflict:
	default:
		return
	}
	m.apply(agent, documentItem(category, name), change)
}

// documentSource is a document an import takes into the library: the agent's own document of name.
type documentSource struct {
	agent, name string
}

// bringDocuments has Core copy the agents' own documents of category into the library, one after
// the other: each import names the revision the one before it left, and the first failure stops
// the rest. action is what the host's log records.
func (m *Model) bringDocuments(category string, found []documentSource, action string) {
	l := &m.library
	if len(found) == 0 {
		return
	}
	items := []string{tabBusyKey(documentsTab(category))}
	for _, document := range found {
		items = append(items, documentItem(category, document.name))
	}
	revision := l.view.Revision
	m.change("agentLibrary.apply", items, func(ctx context.Context, source Source) error {
		for _, document := range found {
			imported, err := source.ImportItem(ctx, document.agent, category, document.name, revision)
			if err != nil {
				return err
			}
			revision = imported.Revision
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record(action)
			m.savedToast()
		}
	})
}

// heldDocument is a document an agent holds that the library does not hold as it is, with the copy
// Core lists it as and the found group Core put it in.
type heldDocument struct {
	agent    agents.LibraryAgent
	document agents.AgentDocument
	copy     agents.FoundDocumentCopy
	group    *agents.FoundDocument
}

// foundDocumentGroups are the documents of category agents hold that the library does not, as Core
// groups them in found: one group for each name. A copy whose agent or place the read does not list
// is left out.
func (l *libraryModel) foundDocumentGroups(category string) []foundGroup[heldDocument] {
	var groups []foundGroup[heldDocument]
	found := l.view.Found.Documents(category)
	for i := range found {
		group := foundGroup[heldDocument]{key: found[i].Name}
		for _, copy := range found[i].Copies {
			agent, ok := l.libraryAgent(copy.Agent)
			documents := agent.Documents(category)
			if !ok || documents == nil || copy.Index < 0 || copy.Index >= len(documents.Items) {
				continue
			}
			group.holders = append(group.holders, heldDocument{agent, documents.Items[copy.Index], copy, &found[i]})
		}
		if len(group.holders) > 0 {
			groups = append(groups, group)
		}
	}
	return groups
}

// documentImport is where Core takes a found document into the library from, and whether it can:
// the agent Core names, the first whose own file holds it.
func documentImport(group foundGroup[heldDocument]) (documentSource, bool) {
	if len(group.holders) == 0 || !group.holders[0].group.Importable || group.holders[0].group.ImportFrom == "" {
		return documentSource{}, false
	}
	return documentSource{agent: group.holders[0].group.ImportFrom, name: group.key}, true
}

// documentRemovable says the agent's copy of a document can be removed from it: it is in one of the
// user's own files, and the page may change the agent's files.
func documentRemovable(category string, agent agents.LibraryAgent, document agents.AgentDocument) bool {
	return document.Origin == agents.OriginUser && document.File != "" && agent.Editable && documentsUsable(category, agent)
}

// documentsName is the name of the document category, as the tab and the toasts say it.
func documentsName(lang i18n.Language, category string) string {
	switch category {
	case agents.CategoryCommands:
		return i18n.Shared(lang, "desktop.aiWindow.library.commands")
	case agents.CategoryRules:
		return i18n.Shared(lang, "desktop.aiWindow.library.rules")
	}
	return i18n.Shared(lang, "desktop.aiWindow.library.subagents")
}
