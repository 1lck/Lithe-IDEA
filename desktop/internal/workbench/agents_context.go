package workbench

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// This file moves context between the editor and the Agent conversations, in both directions:
//
//   - Editor to Agent: "Add to Agent" (the editor's context menu and the command palette)
//     attaches the open file to a conversation and, when text is selected, writes an
//     "@path#Lstart-end" reference into the prompt. With no conversation to take it, the first
//     agent that can start does, and the new conversation takes the file and reference
//     (takePendingAgentContext).
//   - Agent to Editor: each code block of a reply has an Insert button that puts the code at the
//     caret of the last writable file, replacing its selection, as one undoable edit.
//   - The prompt card's @ candidates: the files open in the editor and the files Core
//     finds by name in the workspace (FindWorkspaceFiles, off the window thread), to attach to
//     the next prompt.
//
// Neither paths, selected text, prompts nor code are logged; only the action names are.

// agentContextResultLimit bounds the rows each section of the workspace file picker lists, and
// the files asked of Core.
const agentContextResultLimit = 40

// agentFileSearchState holds the @ popover's background workspace search.
// It belongs to the window thread.
type agentFileSearchState struct {
	// query is the search field's text; lastQuery is the trimmed query the last search was
	// started for.
	query, lastQuery string
	// gen counts the searches started; a result answering an older one is dropped.
	gen uint64
	// loading is set while Core searches; results are the absolute paths it found and err the
	// reason it could not search, as Core said it.
	loading bool
	results []string
	err     string
	// cancel stops the search in flight.
	cancel context.CancelFunc
}

// agentWorkspaceFinder is the part of the kernel that finds workspace files by name.
type agentWorkspaceFinder interface {
	FindWorkspaceFiles(context.Context, core.WorkspaceFindRequest) (core.WorkspaceFindPage, error)
}

// --- Editor to Agent ---

// canSendEditorContextToAgent reports whether document d of project p can be added to an Agent
// conversation: a file of a local project whose window shows the Agent buttons.
func (a *App) canSendEditorContextToAgent(p *project, d *document) bool {
	return p != nil && !p.standalone && p.remote == nil && a.agentsHeaderShown(p) &&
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
	shown := filepath.ToSlash(agentShownPath(p, d.path))
	if from == to {
		return fmt.Sprintf("@%s#L%d", shown, from)
	}
	return fmt.Sprintf("@%s#L%d-%d", shown, from, to)
}

// agentContextUsable reports whether conversation can take a prompt: it runs, or it can resume
// in place.
func (a *App) agentContextUsable(conversation *agentConversation) bool {
	return conversation != nil && conversation.transcript != nil &&
		(conversation.transcript.Live() || a.canContinueDormant(conversation))
}

// targetAgentConversationForContext is the conversation "Add to Agent" adds to: the one the
// editor group shows, else the one the Agent tool window shows, else the first of the window's
// conversations; each only when it can take a prompt. nil when none can.
func (a *App) targetAgentConversationForContext() *agentConversation {
	if p := a.project; p != nil {
		if conversation := a.selectedAgentTab(p.docs.group); a.agentContextUsable(conversation) {
			return conversation
		}
	}
	if conversation := a.sidebarConversation(); a.agentContextUsable(conversation) {
		return conversation
	}
	for _, conversation := range a.agentsView.conversations {
		if a.agentContextUsable(conversation) {
			return conversation
		}
	}
	return nil
}

// appendAgentContext attaches path to the next prompt of conversation and writes ref at the end
// of its prompt, once, set apart from what is typed there.
func (a *App) appendAgentContext(conversation *agentConversation, path, ref string) {
	// A selected range already has its own token. Do not also append the
	// basename when the file's preview finishes reading.
	a.addAgentAttachments(conversation, []string{path}, ref != "")
	if ref == "" || strings.Contains(conversation.prompt, ref) {
		return
	}
	label := strings.TrimPrefix(ref, "@")
	if !slices.ContainsFunc(conversation.composer.mentions, func(mention agentFileMention) bool { return mention.path == path && mention.label == label }) {
		conversation.composer.mentions = append(conversation.composer.mentions, agentFileMention{path, label})
	}
	prompt := conversation.prompt
	if prompt != "" {
		if last, _ := utf8.DecodeLastRuneInString(prompt); !unicode.IsSpace(last) {
			prompt += " "
		}
	}
	conversation.prompt = prompt + ref + " "
}

// sendEditorContextToAgent adds document d, and the lines selected in it, to the conversation
// targetAgentConversationForContext names and shows that conversation. With none, it opens the
// Agent tool window and starts the first agent that can start; the new conversation takes the
// file and reference.
func (a *App) sendEditorContextToAgent(p *project, d *document, surface actionSurface) {
	if !a.canSendEditorContextToAgent(p, d) {
		return
	}
	a.performed("agents.sendToAgent", surface)
	path, ref := d.path, agentSelectionReference(p, d)
	if conversation := a.targetAgentConversationForContext(); conversation != nil {
		a.appendAgentContext(conversation, path, ref)
		a.focusAgentConversation(p, conversation)
		if conversation.tab == 0 {
			a.agentsView.tab = agentsTabChat
			a.openToolWindow(itemAgents)
		} else {
			conversation.historyOpen = false
		}
		return
	}
	v := &a.agentsView
	v.tab = agentsTabChat
	a.openToolWindow(itemAgents)
	at := slices.IndexFunc(v.catalog, a.canStartConversation)
	if at < 0 {
		return
	}
	v.pendingContextPath, v.pendingContextRef = path, ref
	a.startConversation(p, v.catalog[at], "")
}

// takePendingAgentContext gives a conversation that just started the file and reference "Add to
// Agent" asked for before it existed.
func (a *App) takePendingAgentContext(conversation *agentConversation) {
	v := &a.agentsView
	path, ref := v.pendingContextPath, v.pendingContextRef
	v.pendingContextPath, v.pendingContextRef = "", ""
	if path == "" || conversation == nil {
		return
	}
	a.appendAgentContext(conversation, path, ref)
}

// --- Agent to Editor ---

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

// canInsertAgentCode reports whether a code block of a reply can be inserted into a file.
func (a *App) canInsertAgentCode(p *project) bool {
	return writableAgentInsertDocument(p) != nil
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

// --- Workspace file picker ---

func (a *App) triggerAgentFileSearch(p *project, st *agentFileSearchState) {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.gen++
	gen := st.gen
	query := strings.TrimSpace(st.query)
	st.lastQuery, st.err = query, ""
	finder, ok := a.kernel.(agentWorkspaceFinder)
	if p == nil || p.remote != nil || query == "" || !ok {
		st.loading, st.results = false, nil
		return
	}
	st.loading = true
	root, limit := p.root, agentContextResultLimit
	st.cancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		page, err := finder.FindWorkspaceFiles(ctx, core.WorkspaceFindRequest{Root: root, Query: query, Limit: &limit})
		return func(a *App) {
			if st.gen != gen {
				// A later search, or closing the picker, superseded this one.
				return
			}
			st.loading, st.cancel = false, nil
			if err != nil {
				if errors.Is(err, context.Canceled) {
					// log-exempt: 用户取消：新的搜索或关闭选择器取消了这次搜索，结果被丢弃。
					return
				}
				a.backgroundFailed("agents_workspace_files", err)
				st.results, st.err = nil, err.Error()
				return
			}
			results := make([]string, 0, len(page.Matches))
			for _, match := range page.Matches {
				if match.Path == "" {
					continue
				}
				path := match.Path
				if !filepath.IsAbs(path) {
					path = filepath.Join(root, filepath.FromSlash(path))
				}
				if !slices.Contains(results, path) {
					results = append(results, path)
				}
			}
			st.results = results
		}
	})
}

// agentContextOpenFiles are the files open in the editor whose project-relative path contains
// query, ignoring case, at most agentContextResultLimit.
func agentContextOpenFiles(p *project, query string) []string {
	if p == nil {
		return nil
	}
	query = strings.ToLower(query)
	var files []string
	for _, d := range p.docs.list {
		if d.virtual || d.scratch || d.path == "" || slices.Contains(files, d.path) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(filepath.ToSlash(agentShownPath(p, d.path))), query) {
			continue
		}
		files = append(files, d.path)
		if len(files) >= agentContextResultLimit {
			break
		}
	}
	return files
}

// --- Commands ---

// agentCommands are the Agent actions the command palette lists for a local project whose
// window shows the Agent buttons.
func (a *App) agentCommands(p *project) []command {
	if p == nil || p.standalone || p.remote != nil || !a.agentsHeaderShown(p) {
		return nil
	}
	lang := a.language()
	group := a.text.Tools.Agents
	keys := a.settings.Keymap
	v := &a.agentsView
	startable := slices.ContainsFunc(v.catalog, a.canStartConversation)
	// The agent is looked up again when the command runs: the catalog may change in between.
	agent := func() int { return slices.IndexFunc(v.catalog, a.canStartConversation) }
	list := []command{
		{id: "agents.new", group: group, title: i18n.Shared(lang, "desktop.agents.command.new"), enabled: startable, run: func() {
			if i := agent(); i >= 0 {
				a.openToolWindow(itemAgents)
				a.startConversation(p, v.catalog[i], "")
			}
		}},
		{id: "agents.newInEditor", group: group, title: i18n.Shared(lang, "desktop.agents.command.newInEditor"), enabled: startable, run: func() {
			if i := agent(); i >= 0 {
				a.startConversationIn(p, v.catalog[i], "", true)
			}
		}},
		{id: "agents.openHistory", group: group, title: i18n.Shared(lang, "desktop.agents.command.openHistory"), enabled: true, run: func() {
			a.chooseAgentsTab(p, agentsTabHistory)
			a.openToolWindow(itemAgents)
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
