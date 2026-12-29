package agentchat

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// liveAgentConversations fills the window with count running conversations of the sample agent
// besides the one it shows, and readies it to open the recorded session the answers describe.
func liveAgentConversations(t *testing.T, count int) (*harness, *agentstest.Core, agents.RecordedSession) {
	t.Helper()
	first := sampleAgentConversation()
	first.transcript.Session = "agent-live-0"
	h, fake := showAgentConversationWith(t, first)
	agent := first.agent
	agent.Modes, agent.ReadsSessions, agent.MayReadSessions = []string{"native"}, true, true
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{agent}
	for at := 1; at < count; at++ {
		each := sampleAgentConversation()
		each.transcript.Session = fmt.Sprintf("agent-live-%d", at)
		v.conversations = append(v.conversations, each)
	}
	v.pumping = true
	fake.AnswerAll(agentstest.ResumeAnswers())
	return h, fake, agents.RecordedSession{
		Agent: agent.Key(), PluginID: agent.PluginID, AgentID: agent.AgentID,
		SessionID: "recorded-1", Path: "/s1.jsonl", ReadBytes: 100, Title: "Earlier work", Cwd: h.app.project().Root,
	}
}

// Closing a conversation listed before the one the window shows keeps that one shown.
func TestAgentCloseEarlierConversationKeepsTheShownOne(t *testing.T) {
	h, fake, _ := liveAgentConversations(t, 3)
	v := &h.app.agentsView
	first, shown := v.conversations[0], v.conversations[1]
	h.app.selectConversation(shown)

	h.app.closeConversation(h.app.project(), first)
	h.settleUntil("the session closed", func() bool { return fake.Count("agents.close") == 1 })
	if got := h.app.currentConversation(); got != shown {
		t.Fatalf("the window shows session %q after closing an earlier conversation, want %q", got.transcript.Session, shown.transcript.Session)
	}

	// Closing the shown one shows the one that takes its place.
	last := v.conversations[1]
	h.app.closeConversation(h.app.project(), shown)
	h.settleUntil("the second session closed", func() bool { return fake.Count("agents.close") == 2 })
	if got := h.app.currentConversation(); got != last {
		t.Fatalf("the window shows %v after closing the shown conversation, want the next one", got)
	}
}

// A recorded session opened in an editor tab while the window is full of running conversations
// is the conversation its tab shows, and no running conversation leaves the window.
func TestAgentFullWindowOfRunningConversationsStillOpensHistory(t *testing.T) {
	h, fake, session := liveAgentConversations(t, maxAgentConversations)
	v := &h.app.agentsView
	running := slices.Clone(v.conversations)

	h.app.openHistorySession(h.app.project(), session, true)
	h.settleUntil("the recorded session's page loaded", func() bool {
		opened := h.app.findSessionConversation(session.PluginID, session.AgentID, session.SessionID)
		return opened != nil && len(opened.transcript.Entries) == 2
	})
	opened := h.app.findSessionConversation(session.PluginID, session.AgentID, session.SessionID)
	if opened.tab == 0 || v.tabConversation(opened.tab) != opened || h.app.currentConversation() != opened {
		t.Fatalf("the recorded session is not the conversation its editor tab shows: tab=%d", opened.tab)
	}
	for _, each := range running {
		if !slices.Contains(v.conversations, each) {
			t.Fatalf("running session %q left the window without being closed", each.transcript.Session)
		}
	}
	if fake.Count("agents.close") != 0 {
		t.Fatalf("making room closed %d running sessions", fake.Count("agents.close"))
	}
}

// Making room takes out the oldest ended conversation and closes its editor tab with it.
func TestAgentMakingRoomClosesTheEndedConversationsEditorTab(t *testing.T) {
	h, _, session := liveAgentConversations(t, maxAgentConversations)
	v := &h.app.agentsView
	ended := v.conversations[2]
	ended.transcript.Exit = &agents.Exit{Reason: "exited"}
	h.app.openAgentTab(h.app.project(), ended)
	id := ended.tab
	if !h.window.HasTab(h.app.project(), id) {
		t.Fatal("the ended conversation has no editor tab to begin with")
	}

	h.app.openHistorySession(h.app.project(), session, true)
	h.settleUntil("the recorded session's page loaded", func() bool {
		opened := h.app.findSessionConversation(session.PluginID, session.AgentID, session.SessionID)
		return opened != nil && len(opened.transcript.Entries) == 2
	})
	if slices.Contains(v.conversations, ended) || len(v.conversations) != maxAgentConversations {
		t.Fatalf("the window keeps %d conversations, ended one still listed: %v", len(v.conversations), slices.Contains(v.conversations, ended))
	}
	if h.window.HasTab(h.app.project(), id) || ended.tab != 0 {
		t.Fatal("the ended conversation taken out of the window left its editor tab open")
	}
	opened := h.app.findSessionConversation(session.PluginID, session.AgentID, session.SessionID)
	if h.app.currentConversation() != opened {
		t.Fatal("the window does not show the recorded session it just opened")
	}
}

// A request that ran out of time names the reason in the interface language.
func TestAgentFailureTranslatesATimeout(t *testing.T) {
	h := showAgentConversation(t, sampleAgentConversation())
	err := fmt.Errorf("agents.start: %w", context.DeadlineExceeded)
	if got, want := h.app.agentFailure(err), i18n.Shared(h.window.lang, "desktop.agents.reason.timedOut"); got != want {
		t.Fatalf("timeout reason = %q, want %q", got, want)
	}
}
