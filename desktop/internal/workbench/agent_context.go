package workbench

import (
	"fmt"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file moves context between the editor and the Agent conversations (agentchat): "Add to
// Agent" in the editor's context menu and the command palette hands them the open file and the
// lines selected in it, and the Insert button of a reply's code block puts the code into the
// last writable file. Neither paths, selected text nor code are logged; only the action names are.

// canSendEditorContextToAgent reports whether document d of project p can be added to an Agent
// conversation: a file of a local project whose window shows the Agent buttons.
func (a *App) canSendEditorContextToAgent(p *project, d *document) bool {
	return p != nil && !p.standalone && p.remote == nil && a.chat.HeaderShown(p.chatProject()) &&
		d != nil && !d.virtual && d.path != ""
}

// sendToAgentLabel is the name of the action that adds d to an Agent conversation: with its
// selection when text is selected.
func (a *App) sendToAgentLabel(d *document) string {
	lang := a.language()
	if d != nil && d.view != nil {
		if _, _, _, _, ok := d.view.SelectionUTF16(); ok {
			return i18n.Shared(lang, "desktop.agents.sendSelectionToAgent")
		}
	}
	return i18n.Shared(lang, "desktop.agents.sendToAgent")
}

// agentSelectionReference is the "@path#L3" or "@path#L3-7" reference of the lines selected in
// d, with the path relative to the project; "" when nothing is selected. A selection ending at
// the start of a line does not take that line.
func agentSelectionReference(p *project, d *document) string {
	if d == nil || d.view == nil {
		return ""
	}
	startLine, _, endLine, endCol, ok := d.view.SelectionUTF16()
	if !ok {
		return ""
	}
	from, to := startLine+1, endLine+1
	if endCol == 0 && endLine > startLine {
		to = endLine
	}
	shown := filepath.ToSlash(agentchat.ShownPath(p.chatProject(), d.path))
	if from == to {
		return fmt.Sprintf("@%s#L%d", shown, from)
	}
	return fmt.Sprintf("@%s#L%d-%d", shown, from, to)
}

// writableAgentInsertDocument is the file a code block of a reply is inserted into: the one the
// editor group shows when it can be edited, else the writable file shown last. nil when no
// open file can be edited.
func writableAgentInsertDocument(p *project) *document {
	if p == nil {
		return nil
	}
	writable := func(d *document) bool {
		return d != nil && d.view != nil && !d.virtual && !d.tabless && !d.view.ReadOnly()
	}
	if d := p.selectedDocument(p.docs.group); writable(d) {
		return d
	}
	var last *document
	for _, d := range p.docs.list {
		if writable(d) && (last == nil || d.used > last.used) {
			last = d
		}
	}
	return last
}

// insertAgentCodeIntoEditor puts code at the caret of writableAgentInsertDocument, replacing its
// selection, as one edit the editor's Undo takes back, and shows the file.
func (a *App) insertAgentCodeIntoEditor(p *project, code string) {
	d := writableAgentInsertDocument(p)
	if d == nil {
		a.operationRejected("agents_insert_code", "no_writable_document")
		a.notify(i18n.Shared(a.language(), "desktop.agents.insertCodeUnavailable"))
		return
	}
	a.performed("agents.insertCode", surfaceButton)
	anchor, caret := d.view.SelectionOffsets()
	edit := editorview.TextEdit{Range: editorview.Range{Start: min(anchor, caret), End: max(anchor, caret)}, Text: code}
	if err := d.view.ApplyEdits([]editorview.TextEdit{edit}); err != nil {
		a.operationFailed("agents_insert_code", err)
		return
	}
	a.selectDocument(p, d.id)
	a.invalidator.Invalidate()
}

// sendEditorContextToAgent adds document d, and the lines selected in it, to a conversation.
func (a *App) sendEditorContextToAgent(p *project, d *document, surface actionSurface) {
	if !a.canSendEditorContextToAgent(p, d) {
		return
	}
	a.performed("agents.sendToAgent", surface)
	a.chat.AddContext(p.chatProject(), d.path, agentSelectionReference(p, d))
}

// agentCommands are the Agent actions the command palette lists for a local project whose
// window shows the Agent buttons.
func (a *App) agentCommands(p *project) []command {
	if p == nil || p.standalone || p.remote != nil || !a.chat.HeaderShown(p.chatProject()) {
		return nil
	}
	lang := a.language()
	group := a.text.Tools.Agents
	keys := a.settings.Keymap
	startable := a.chat.CanStart()
	list := []command{
		{id: "agents.new", group: group, title: i18n.Shared(lang, "desktop.agents.command.new"), enabled: startable, run: func() {
			a.chat.StartNew(p.chatProject(), false)
		}},
		{id: "agents.newInEditor", group: group, title: i18n.Shared(lang, "desktop.agents.command.newInEditor"), enabled: startable, run: func() {
			a.chat.StartNew(p.chatProject(), true)
		}},
		{id: "agents.openHistory", group: group, title: i18n.Shared(lang, "desktop.agents.command.openHistory"), enabled: true, run: func() {
			a.chat.ShowHistory(p.chatProject())
		}},
	}
	d := p.selectedDocument(p.docs.group)
	list = append(list, command{
		id: "agents.sendToAgent", group: group, title: a.sendToAgentLabel(d), enabled: a.canSendEditorContextToAgent(p, d),
		runFrom: func(surface actionSurface) { a.sendEditorContextToAgent(p, d, surface) },
	})
	for i := range list {
		list[i].shortcut = keys.Label(a.text, list[i].id)
	}
	return list
}
