package agentchat

// A conversation shows in the Agent tool window or in an editor tab, and moves between them both
// ways: ↗ in the tool window's bar opens it in a tab, ↙ in the tab's bar takes it back. The tab
// is a member of a tab group named agentMember of the conversation's tab number, which numbers
// the tabs a project opened, so a conversation moved back and out again gets a new tab. Closing
// the tab only moves the conversation back: its session keeps running until the conversation is
// closed, which closes its tab too. Tabs are not saved with the editor session, whose sessions
// end with the window.

// tabConversation is the conversation editor tab number id shows, nil when none does.
func (v *agentsState) tabConversation(id int) *Conversation {
	if id == 0 {
		return nil
	}
	for _, conversation := range v.conversations {
		if conversation.tab == id {
			return conversation
		}
	}
	return nil
}

// openAgentTab moves the conversation into an editor tab in the group a file opens in, or shows
// its tab when it has one.
func (a *Chat) openAgentTab(p *Project, conversation *Conversation) {
	if p == nil || conversation == nil {
		return
	}
	if conversation.tab != 0 && a.host.HasTab(p, conversation.tab) {
		a.host.SelectTab(p, conversation.tab)
		return
	}
	v := &a.agentsView
	id := v.nextTab + 1
	if !a.host.OpenTab(p, id) {
		return
	}
	v.nextTab, conversation.tab = id, id
	a.performed("agents.openInEditor", SurfaceButton)
	a.host.SelectTab(p, id)
}

// closeAgentTab closes the conversation's editor tab, which moves it back to the Agent tool
// window; its group shows the neighbouring tab.
func (a *Chat) closeAgentTab(p *Project, conversation *Conversation) {
	if conversation.tab == 0 {
		return
	}
	if p != nil && !a.host.CloseTab(p, conversation.tab) {
		return
	}
	conversation.tab = 0
	conversation.historyOpen, conversation.historyPanel = false, nil
}

// dockAgentTab moves the conversation from its editor tab back to the Agent tool window and
// shows it there.
func (a *Chat) dockAgentTab(p *Project, conversation *Conversation) {
	a.closeAgentTab(p, conversation)
	if conversation.tab != 0 {
		return
	}
	a.performed("agents.moveToSidebar", SurfaceButton)
	a.selectConversation(conversation)
	a.agentsView.tab = agentsTabChat
	a.host.OpenToolWindow()
}

// CloseTab handles closing a conversation's editor tab from the workbench tab strip:
// a dormant recorded history tab has no live CLI process so it closes directly; a live or ended
// session tab moves back to the Agent tool window without ending its session.
func (a *Chat) CloseTab(p *Project, conversation *Conversation) {
	if conversation == nil {
		return
	}
	if conversation.isDormantHistory() {
		a.closeConversation(p, conversation)
		return
	}
	a.closeAgentTab(p, conversation)
}

// SidebarConversation is the conversation the Agent tool window shows: the current one unless
// an editor tab shows it, else the first an editor tab does not show; nil when every one is in a
// tab.
func (a *Chat) SidebarConversation() *Conversation {
	if conversation := a.currentConversation(); conversation != nil && conversation.tab == 0 {
		return conversation
	}
	for _, conversation := range a.agentsView.conversations {
		if conversation.tab == 0 {
			return conversation
		}
	}
	return nil
}

// editorConversations lists the window's conversations that are currently shown in editor tabs,
// in conversation order.
func (a *Chat) editorConversations() []*Conversation {
	var list []*Conversation
	for _, conversation := range a.agentsView.conversations {
		if conversation.tab != 0 {
			list = append(list, conversation)
		}
	}
	return list
}
