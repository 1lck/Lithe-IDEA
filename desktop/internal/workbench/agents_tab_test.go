package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// Opening a recorded history session in an editor tab shows it without starting a CLI,
// closing a dormant history tab removes it directly, and sending a prompt with attachments
// wakes and resumes the exact same editor tab in place.
func TestAgentHistoryOpensInEditorTabAndContinuesInPlace(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.transcript.Session = "agent-existing"
	h, fake := showAgentConversationWith(t, conversation)
	agent := conversation.agent
	agent.Modes, agent.ReadsSessions, agent.MayReadSessions = []string{"native"}, true, true
	h.app.agentsView.catalog = []agents.CatalogAgent{agent}
	fake.mu.Lock()
	fake.answers = resumeHistoryAnswers()
	fake.mu.Unlock()
	h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	h.app.agentsView.pumping = true

	session := agents.RecordedSession{
		Agent: agent.Key(), PluginID: agent.PluginID, AgentID: agent.AgentID,
		SessionID: "recorded-1", Path: "/s1.jsonl", ReadBytes: 100, Title: "Earlier work", Cwd: h.app.project.root,
	}
	h.app.openHistorySession(h.app.project, session, true)
	h.settleUntil("dormant history tab page loaded", func() bool {
		conv := h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1")
		return conv != nil && len(conv.transcript.Entries) == 2
	})
	dormant := h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1")
	if dormant == nil || dormant.tab == 0 || !dormant.isDormantHistory() {
		t.Fatalf("dormant conversation = %+v, want dormant history in editor tab", dormant)
	}
	if fake.count("agents.start") != 0 {
		t.Fatalf("opening history in editor tab started CLI eagerly: %d", fake.count("agents.start"))
	}
	if h.app.agentsView.tab == agentsTabHistory {
		t.Fatal("opening history from editor rail switched the sidebar to History")
	}

	// Closing a dormant history editor tab removes it instead of docking a dead viewer to sidebar.
	tabs, _ := h.app.groupTabs(h.app.project.terms.bench.GroupOf(agentMember(dormant.tab)).ID)
	at := slices.IndexFunc(tabs, func(s shownTab) bool { return s.agent == dormant })
	if at < 0 {
		t.Fatal("dormant history tab not found in tab strip")
	}
	h.app.closeTab(tabs[at])
	h.settle()
	if h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1") != nil {
		t.Fatal("closing a dormant history editor tab left it in conversations")
	}

	// Re-open in an editor tab, attach a file, type a follow-up prompt, and continue in place.
	h.app.openHistorySession(h.app.project, session, true)
	h.settleUntil("reopened history page", func() bool {
		conv := h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1")
		return conv != nil && len(conv.transcript.Entries) == 2
	})
	dormant = h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1")
	tabID := dormant.tab
	notePath := filepath.Join(h.app.project.root, "note.txt")
	if err := os.WriteFile(notePath, []byte("context\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dormant.prompt = "Continue in editor tab"
	// A picked text file becomes an inline mention once its preview read classifies it; Send
	// waits for that, so the prompt is continued only after it.
	h.app.addAttachments(dormant, []string{notePath})
	h.settleUntil("the attached file mentioned inline", func() bool {
		return len(dormant.composer.pendingFiles) == 0 && strings.Contains(dormant.prompt, "@note.txt")
	})
	h.app.continueConversation(h.app.project, dormant, surfaceShortcut)
	h.settleUntil("resumed prompt delivered", func() bool { return fake.count("agents.prompt") == 1 && !dormant.busy })

	if !dormant.transcript.Live() || dormant.tab != tabID || dormant.isDormantHistory() {
		t.Fatalf("after continue: live=%v tab=%d (want %d) dormant=%v", dormant.transcript.Live(), dormant.tab, tabID, dormant.isDormantHistory())
	}
	var started agents.StartRequest
	if requests := fake.sent("agents.start"); len(requests) != 1 || json.Unmarshal(requests[0], &started) != nil || started.PreviousView != "history-view" || started.Resume != session.SessionID {
		t.Fatalf("resume did not carry the loaded history view: %s", requests)
	}
	if entries := dormant.transcript.Entries; len(entries) < 2 || entries[0].Text != "Earlier question" || entries[1].Text != "Earlier answer" {
		t.Fatalf("resumed history: %+v", entries)
	}
	var sentPrompt struct {
		Session     string                   `json:"session"`
		Text        string                   `json:"text"`
		Attachments []agents.InputAttachment `json:"attachments"`
	}
	if sent := fake.sent("agents.prompt"); json.Unmarshal(sent[0], &sentPrompt) != nil ||
		sentPrompt.Session != "agent-1" || sentPrompt.Text != "Continue in editor tab @note.txt" ||
		len(sentPrompt.Attachments) != 1 || sentPrompt.Attachments[0].Path != notePath {
		t.Fatalf("prompt payload = %s", sent)
	}
}

// When every open conversation has moved into editor tabs, the sidebar keeps its header switcher
// and lists those editor conversations with jump and dock-back controls.
func TestAgentSidebarKeepsSwitcherAndEditorSessionsOverviewWhenAllInTabs(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.title = "Refactor parser"
	h, _ := showAgentConversationWith(t, conversation)
	p := h.app.project
	lang := h.app.language()

	h.app.openAgentTab(p, conversation)
	h.redraw()
	h.settle()
	if !h.app.agentsSwitcherShown(p) {
		t.Fatal("sidebar hid conversation switcher while an editor conversation is open")
	}
	h.shownText(i18n.Shared(lang, "desktop.agents.allInEditor"))
	h.shownText("Refactor parser")

	// Docking back via the sidebar's dock button restores it into the sidebar.
	h.clickNamed(i18n.Shared(lang, "desktop.agents.moveToSidebar"))
	h.settle()
	if conversation.tab != 0 || h.app.sidebarConversation() != conversation {
		t.Fatalf("after docking back from sidebar list: tab=%d sidebar=%v", conversation.tab, h.app.sidebarConversation())
	}
}

// Editor tab splitters clamp dragged rail and inspector widths within bounds, and Escape closes
// an open narrow drawer without cancelling an active turn.
func TestAgentTabSplittersClampAndEscapeClosesDrawer(t *testing.T) {
	conversation := sampleAgentConversation()
	fixturePrompt(conversation.transcript, "Work on feature")
	fixtureAccepted(conversation.transcript, 1)
	h, fake := showAgentConversationWith(t, conversation)
	p := h.app.project
	h.app.openAgentTab(p, conversation)

	v := &h.app.agentsView
	v.railWidth = 50
	v.inspectorWidth = 900
	v.inspectorHasBody = true
	v.inspectorShown = true
	v.inspectorBodyRect = gfx.Rect{Width: 960, Height: 600}
	v.captureAgentTabSplits()
	if v.railWidth != agentRailMinWidth {
		t.Fatalf("railWidth = %v, want clamped min %v", v.railWidth, agentRailMinWidth)
	}
	v.inspectorBodyWidth = 960
	v.inspectorSplit.Pos = 800
	v.adoptAgentInspector()
	if v.inspectorWidth < agentInspectorMinWidth || v.inspectorWidth > agentInspectorMaxWidth {
		t.Fatalf("inspectorWidth = %v, out of [%v, %v]", v.inspectorWidth, agentInspectorMinWidth, agentInspectorMaxWidth)
	}

	conversation.drawer = agentDrawerInspector
	res := h.app.onKey(gfx.KeyEvent{Key: gfx.KeyEscape})
	if !res.Handled || conversation.drawer != agentDrawerNone {
		t.Fatalf("Escape result = %+v drawer = %v, want handled and drawer closed", res, conversation.drawer)
	}
	if fake.count("agents.cancel") != 0 {
		t.Fatal("Escape closing a drawer must not cancel the active turn")
	}
}
