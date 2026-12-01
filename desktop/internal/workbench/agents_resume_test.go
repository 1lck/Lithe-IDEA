package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func resumeHistoryAnswers() map[string]string {
	return map[string]string{
		"agentSessions.list": `{"sessions":[{"agent":"dev.lithe.test.agent/sample","pluginID":"dev.lithe.test.agent","agentID":"sample","sessionID":"recorded-1","path":"/s1.jsonl","readBytes":100,"title":"Earlier work"}]}`,
		"agentSessions.page": `{"start":0,"end":100,"messages":[{"id":"u1","role":"user","text":"Earlier question"},{"id":"a1","role":"assistant","text":"Earlier answer"}]}`,
		"agents.start":       `{"session":"agent-1"}`,
		"agents.prompt":      `{"turn":1}`,
	}
}

// Restoring a record shows its existing messages and sends a new prompt to the resumed
// backend session. Historical prompts never become pending prompts of the new live turn.
func TestAgentResumeShowsHistoryAndContinuesTheSameSession(t *testing.T) {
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
	// Event streaming has separate coverage; keep its pump owned by this test so no
	// immediate test-double response can create an unbounded event polling loop.
	h.app.agentsView.pumping = true
	h.app.startConversation(h.app.project, agent, "recorded-1")
	h.settleUntil("the restored conversation", func() bool { return len(h.app.agentsView.conversations) == 2 })
	resumed := h.app.agentsView.conversations[1]
	if !h.shows("Earlier question") || !h.shows("Earlier answer") || resumed.title != "Earlier work" {
		t.Fatal("restoring the conversation did not display its history and title")
	}
	if entries := resumed.transcript.Entries; resumed.transcript.AgentSessionID != "recorded-1" || len(entries) != 2 ||
		!agents.RecordedTurn(entries[0].Turn) || entries[0].Kind != agents.EntryUser || entries[1].Kind != agents.EntryAssistant {
		// The record's turn folds into the transcript ahead of the live turns.
		t.Fatalf("restored live transcript = %+v", resumed.transcript)
	}
	starts := fake.sent("agents.start")
	var start agents.StartRequest
	if len(starts) != 1 || json.Unmarshal(starts[0], &start) != nil || start.Resume != "recorded-1" || start.Cwd != h.app.project.root {
		t.Fatalf("resume request = %s", starts)
	}
	h.app.submitPrompt(h.app.project, resumed, "agents.prompt", surfaceButton, "Continue the earlier work", nil, false)
	h.settleUntil("the accepted continuation", func() bool { return !resumed.busy })
	var prompt struct{ Session, Text string }
	if sent := fake.sent("agents.prompt"); len(sent) != 1 || json.Unmarshal(sent[0], &prompt) != nil || prompt.Session != "agent-1" || prompt.Text != "Continue the earlier work" {
		t.Fatalf("continuation request = %s", sent)
	}
	entries := resumed.transcript.Entries
	if len(entries) != 3 || entries[2].Turn != 1 || entries[2].Text != "Continue the earlier work" ||
		entries[0].Text != "Earlier question" || !agents.RecordedTurn(entries[0].Turn) {
		t.Fatal("the new turn changed or accepted a historical prompt")
	}
	h.app.resumeRecorded(h.app.project, agent.PluginID, agent.AgentID, "recorded-1")
	if len(h.app.agentsView.conversations) != 2 || fake.count("agents.start") != 1 {
		t.Fatal("restoring an already open conversation started a duplicate session")
	}
}

func TestAgentResumeHistoryLookupFailureCanBeRetried(t *testing.T) {
	conversation := sampleAgentConversation()
	h, fake := showAgentConversationWith(t, conversation)
	agent := conversation.agent
	agent.ReadsSessions, agent.MayReadSessions = true, true
	h.app.agentsView.catalog = []agents.CatalogAgent{agent}
	fake.mu.Lock()
	fake.answers = resumeHistoryAnswers()
	fake.failures = map[string]error{"agentSessions.list": errors.New("temporary read failure")}
	fake.mu.Unlock()
	result := readResumeHistory(context.Background(), h.app.agentKernel, nil, agent, "recorded-1")
	h.app.applyResumeHistory(conversation, result)
	h.redraw()
	h.settle()
	if !h.shows("Retry") || fake.count("agentSessions.list") != 1 {
		t.Fatal("a failed lookup did not pause with a retry action")
	}
	fake.mu.Lock()
	delete(fake.failures, "agentSessions.list")
	fake.mu.Unlock()
	h.click(center(h.hitLabeled("Retry")))
	h.settleUntil("the retried history", func() bool { return h.shows("Earlier answer") })
	if conversation.history.failure != "" || conversation.history.path == "" || fake.count("agentSessions.list") != 2 {
		t.Fatal("Retry did not repeat the metadata lookup and read the history")
	}
}
