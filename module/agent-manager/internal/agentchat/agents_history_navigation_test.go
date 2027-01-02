package agentchat

import (
	"testing"
)

func TestAgentHistoryNavigationRevealsEditorConversation(t *testing.T) {
	c := sampleAgentConversation()
	h := showAgentConversation(t, c)
	a, p := h.app, h.app.project()
	file := h.openProjectFile("note.txt", "note\n")
	a.openAgentTab(p, c)
	v := &a.agentsView
	v.tab = agentsTabHistory
	v.history.query = "sidebar"
	c.resumeID = "recorded"
	for _, action := range []string{"focus", "context", "resume"} {
		panel := &agentHistory{query: "editor"}
		c.historyOpen, c.historyPanel = true, panel
		a.openAgentTab(p, c)
		if !c.historyOpen || c.historyPanel != panel || a.agentConversationVisible(c) {
			t.Fatal("selecting a History tab should keep its list and hide the conversation")
		}
		switch action {
		case "focus":
			a.focusAgentConversation(p, c)
		case "context":
			a.AddContext(p, file, "")
		case "resume":
			a.resumeRecorded(p, c.agent.PluginID, c.agent.AgentID, c.resumeID, false)
		}
		if c.historyOpen || c.historyPanel != nil || !a.agentConversationVisible(c) {
			t.Fatalf("%s did not reveal the conversation and release its History", action)
		}
		if v.tab != agentsTabHistory || v.history.query != "sidebar" {
			t.Fatalf("%s changed sidebar History", action)
		}
	}
}

func TestAgentHistoryNavigationCloseAndDock(t *testing.T) {
	for _, dock := range []bool{false, true} {
		c := sampleAgentConversation()
		h := showAgentConversation(t, c)
		a, p := h.app, h.app.project()
		a.openAgentTab(p, c)
		c.historyOpen, c.historyPanel = true, &agentHistory{}
		a.agentsView.tab = agentsTabHistory
		if dock {
			a.dockAgentTab(p, c)
		} else {
			a.CloseTab(p, c)
		}
		if c.tab != 0 || c.historyOpen || c.historyPanel != nil {
			t.Fatalf("dock=%v left editor History attached", dock)
		}
		if (a.agentsView.tab == agentsTabChat) != dock {
			t.Fatalf("dock=%v unexpected sidebar tab %v", dock, a.agentsView.tab)
		}
		if dock && a.SidebarConversation() != c {
			t.Fatal("docking an editor tab did not restore it in the sidebar")
		}
		if !dock && len(a.agentsView.conversations) != 0 {
			t.Fatalf("closing an editor tab left %d conversations open", len(a.agentsView.conversations))
		}
	}
}

func TestAgentHistoryNavigationNewConversation(t *testing.T) {
	c := sampleAgentConversation()
	h := showAgentConversation(t, c)
	a, p := h.app, h.app.project()
	v := &a.agentsView
	v.pumping = true
	v.tab = agentsTabHistory
	a.finishConversationStart(p, c.agent, "editor", 0, false, true, nil)
	if opened := a.TabConversation(h.window.shown.agent); opened == nil || opened.transcript.Session != "editor" || v.tab != agentsTabHistory {
		t.Fatal("starting an editor conversation should leave sidebar History open")
	}
	a.finishConversationStart(p, c.agent, "sidebar", 0, false, false, nil)
	if shown := a.SidebarConversation(); shown == nil || shown.transcript.Session != "sidebar" || v.tab != agentsTabChat {
		t.Fatal("starting a sidebar conversation should show its chat")
	}
}
