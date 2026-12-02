package workbench

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// warmRecordHarness shows a recorded session's viewer whose agent can resume it.
func warmRecordHarness(t *testing.T) (*harness, *agentCore, *agentRecord) {
	t.Helper()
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
	record := h.app.recordViewer(&agentRecord{agent: agent.Key(), pluginID: agent.PluginID, agentID: agent.AgentID,
		sessionID: "recorded-1", title: "Earlier work", cwd: h.app.project.root})
	h.app.agentsView.history.record = record
	h.app.agentsView.tab = agentsTabHistory
	return h, fake, record
}

// Focusing the field under a recorded session resumes it in the background: the viewer stays,
// the running session's settings show under the field, and the message typed after goes to that
// session without a second start.
func TestAgentRecordFocusResumesQuietlyAndShowsTheSessionsSettings(t *testing.T) {
	h, fake, record := warmRecordHarness(t)
	h.app.warmRecord(h.app.project, record)
	if !record.warming || len(h.app.agentsView.starts) != 1 {
		t.Fatal("focusing the field did not resume the session")
	}
	h.settleUntil("the warmed session", func() bool { return !record.warming && len(h.app.agentsView.conversations) == 2 })
	if h.app.agentsView.history.record != record || h.app.agentsView.tab != agentsTabHistory || fake.count("agents.prompt") != 0 {
		t.Fatalf("the background resume took the window: viewer=%v tab=%v prompts=%d",
			h.app.agentsView.history.record == record, h.app.agentsView.tab, fake.count("agents.prompt"))
	}
	live := h.app.resumedConversation(record.pluginID, record.agentID, record.sessionID)
	if live == nil {
		t.Fatal("the warmed session is not the viewer's")
	}
	live.transcript.Model = "warm-model"
	h.redraw()
	if !h.shows("warm-model") {
		t.Fatal("the viewer does not show the running session's settings")
	}
	h.app.warmRecord(h.app.project, record)
	record.conversation.prompt = "Continue the earlier work"
	h.app.continueRecord(h.app.project, record)
	h.settleUntil("the message sent to the warmed session", func() bool { return fake.count("agents.prompt") == 1 })
	if fake.count("agents.start") != 1 || h.app.agentsView.history.record != nil || h.app.agentsView.warmKey != "" {
		t.Fatalf("starts=%d viewer open=%v warm=%q", fake.count("agents.start"), h.app.agentsView.history.record != nil, h.app.agentsView.warmKey)
	}
	if h.app.currentConversation() != live {
		t.Fatal("the window did not turn to the conversation the message went to")
	}
}

// Clicking into the viewer's field is what resumes the session; reading the viewer starts nothing.
func TestAgentRecordClickingTheFieldResumesTheSession(t *testing.T) {
	h, fake, record := warmRecordHarness(t)
	h.redraw()
	h.settle()
	if record.warmed || fake.count("agents.start") != 0 {
		t.Fatal("showing the viewer resumed its session")
	}
	h.click(center(h.hitLabeled("Prompt")))
	h.settleUntil("the warmed session", func() bool { return record.warmed && !record.warming && fake.count("agents.start") == 1 })
	if h.app.agentsView.history.record != record {
		t.Fatal("focusing the field closed the viewer")
	}
}

// A message sent while the background resume still runs waits for it rather than starting a
// second session, and the window turns to the conversation then.
func TestAgentRecordSendWhileWarmingWaitsForTheSameStart(t *testing.T) {
	h, fake, record := warmRecordHarness(t)
	h.app.warmRecord(h.app.project, record)
	record.conversation.prompt = "Go on"
	h.app.continueRecord(h.app.project, record)
	if !record.continuing {
		t.Fatal("the viewer does not show that its message waits")
	}
	h.settleUntil("the waiting message", func() bool { return fake.count("agents.prompt") == 1 })
	if fake.count("agents.start") != 1 || h.app.agentsView.history.record != nil || h.app.agentsView.tab != agentsTabChat {
		t.Fatalf("starts=%d viewer open=%v tab=%v", fake.count("agents.start"), h.app.agentsView.history.record != nil, h.app.agentsView.tab)
	}
}

// A session resumed for a viewer that is left without sending anything is closed.
func TestAgentRecordWarmSessionClosesWithAnAbandonedViewer(t *testing.T) {
	h, fake, record := warmRecordHarness(t)
	h.app.warmRecord(h.app.project, record)
	h.settleUntil("the warmed session", func() bool { return !record.warming && len(h.app.agentsView.conversations) == 2 })
	h.app.endAgentRecordFrame()
	if len(h.app.agentsView.conversations) != 2 {
		t.Fatal("the session closed while its viewer was still shown")
	}
	h.app.closeRecord()
	h.app.endAgentRecordFrame()
	h.settleUntil("the closed session", func() bool { return fake.count("agents.close") == 1 })
	if len(h.app.agentsView.conversations) != 1 || h.app.agentsView.warmKey != "" {
		t.Fatalf("conversations=%d warm=%q", len(h.app.agentsView.conversations), h.app.agentsView.warmKey)
	}
}

// A warmed session opened in an editor tab is the user's conversation: closing the viewer keeps it.
func TestAgentRecordWarmSessionOpenedInTheEditorStays(t *testing.T) {
	h, fake, record := warmRecordHarness(t)
	h.app.warmRecord(h.app.project, record)
	h.settleUntil("the warmed session", func() bool { return !record.warming && len(h.app.agentsView.conversations) == 2 })
	h.app.openRecordInEditor(h.app.project, record)
	h.app.closeRecord()
	h.app.endAgentRecordFrame()
	h.settle()
	if fake.count("agents.close") != 0 || fake.count("agents.start") != 1 || len(h.app.agentsView.conversations) != 2 {
		t.Fatalf("closes=%d starts=%d conversations=%d", fake.count("agents.close"), fake.count("agents.start"), len(h.app.agentsView.conversations))
	}
}

// Focusing the field starts nothing for a session of another project, which goes on in that
// project's tab.
func TestAgentRecordFocusStartsNothingForAnotherProject(t *testing.T) {
	h, fake, record := warmRecordHarness(t)
	record.cwd = filepath.Join(t.TempDir(), "elsewhere")
	h.app.warmRecord(h.app.project, record)
	if record.warmed || len(h.app.agentsView.starts) != 0 || fake.count("agents.start") != 0 {
		t.Fatal("focusing a viewer of another project's session resumed it here")
	}
}
