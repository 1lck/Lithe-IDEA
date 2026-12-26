package agentchat

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file gives the conversations files to work on:
//
//   - "Add to Agent" (the editor's context menu and the command palette) attaches the open file
//     to a conversation and, when text is selected, writes an "@path#Lstart-end" reference into
//     the prompt. With no conversation to take it, the first agent that can start does, and the
//     new conversation takes the file and reference (takePendingAgentContext).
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

// --- Editor to Agent ---

// agentContextUsable reports whether conversation can take a prompt: it runs, or it can resume
// in place.
func (a *Chat) agentContextUsable(conversation *Conversation) bool {
	return conversation != nil && conversation.transcript != nil &&
		(conversation.transcript.Live() || a.canContinueDormant(conversation))
}

// targetAgentConversationForContext is the conversation "Add to Agent" adds to: the one the
// editor group shows, else the one the Agent tool window shows, else the first of the window's
// conversations; each only when it can take a prompt. nil when none can.
func (a *Chat) targetAgentConversationForContext() *Conversation {
	if p := a.project(); p != nil {
		if conversation := a.TabConversation(a.host.SelectedTab(p)); a.agentContextUsable(conversation) {
			return conversation
		}
	}
	if conversation := a.SidebarConversation(); a.agentContextUsable(conversation) {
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
func (a *Chat) appendAgentContext(conversation *Conversation, path, ref string) {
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

// AddContext attaches the file at path to a conversation's next prompt and writes ref, its
// "@path#L3-7" reference unless empty, into it. The conversation is the one "Add to Agent" adds to
// (targetAgentConversationForContext); without one the Agent tool window opens and the first agent
// that can start does, and takes them (takePendingAgentContext).
func (a *Chat) AddContext(p *Project, path, ref string) {
	if conversation := a.targetAgentConversationForContext(); conversation != nil {
		a.appendAgentContext(conversation, path, ref)
		a.focusAgentConversation(p, conversation)
		return
	}
	v := &a.agentsView
	v.tab = agentsTabChat
	a.host.OpenToolWindow()
	at := slices.IndexFunc(v.catalog, a.canStartConversation)
	if at < 0 {
		return
	}
	v.pendingContextPath, v.pendingContextRef = path, ref
	a.startConversation(p, v.catalog[at], "")
}

// takePendingAgentContext gives a conversation that just started the file and reference "Add to
// Agent" asked for before it existed.
func (a *Chat) takePendingAgentContext(conversation *Conversation) {
	v := &a.agentsView
	path, ref := v.pendingContextPath, v.pendingContextRef
	v.pendingContextPath, v.pendingContextRef = "", ""
	if path == "" || conversation == nil {
		return
	}
	a.appendAgentContext(conversation, path, ref)
}

// --- Workspace file picker ---

func (a *Chat) triggerAgentFileSearch(p *Project, st *agentFileSearchState) {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.gen++
	gen := st.gen
	query := strings.TrimSpace(st.query)
	st.lastQuery, st.err = query, ""
	if p == nil || p.Remote || query == "" {
		st.loading, st.results = false, nil
		return
	}
	st.loading = true
	root := p.Root
	st.cancel = a.background(p, hostCallTimeout, func(ctx context.Context) func(*Chat) {
		found, err := a.host.FindFiles(ctx, root, query, agentContextResultLimit)
		return func(a *Chat) {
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
			results := make([]string, 0, len(found))
			for _, path := range found {
				if path == "" {
					continue
				}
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
func (a *Chat) agentContextOpenFiles(p *Project, query string) []string {
	if p == nil {
		return nil
	}
	query = strings.ToLower(query)
	var files []string
	for _, path := range a.host.OpenFiles(p) {
		if slices.Contains(files, path) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(filepath.ToSlash(ShownPath(p, path))), query) {
			continue
		}
		files = append(files, path)
		if len(files) >= agentContextResultLimit {
			break
		}
	}
	return files
}

// --- Commands ---
