package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestAgentResumedTurnKeepsItsFoldAndTiming(t *testing.T) {
	c := sampleAgentConversation()
	c.transcript.Entries = []agents.Entry{{Serial: 7, Turn: 1}}
	c.folded = map[uint64]bool{1: true}
	c.turnTimes = map[uint64]agentTurnTime{1: {}}
	next := agents.NewTranscript("new", "p", "a")
	const historyTurn = 1 << 62
	next.Entries = []agents.Entry{{Serial: 7, Turn: historyTurn}, {Serial: 8, Turn: 1}}
	c.installResumedTranscript(next)
	_, oldTime := c.turnTimes[1]
	_, historyTime := c.turnTimes[historyTurn]
	if c.folded[1] || !c.folded[historyTurn] || oldTime || !historyTime {
		t.Fatalf("turn state after resume: folds=%v times=%v", c.folded, c.turnTimes)
	}
}

func resumeHistoryAnswers() map[string]string {
	return map[string]string{
		"agentSessions.list": `{"sessions":[{"agent":"dev.lithe.test.agent/sample","pluginID":"dev.lithe.test.agent","agentID":"sample","sessionID":"recorded-1","path":"/s1.jsonl","readBytes":100,"title":"Earlier work"}]}`,
		"agentSessions.page": `{"start":0,"end":100,"messages":[{"id":"u1","role":"user","text":"Earlier question"},{"id":"a1","role":"assistant","text":"Earlier answer"}]}`,
		"agents.projection":  `{"session":"history-view","reset":true,"revision":1,"room":true,"rows":[{"serial":1,"kind":0,"turn":4611686018427387904,"recorded":true,"atMs":1000,"text":"Earlier question"},{"serial":2,"kind":1,"turn":4611686018427387904,"recorded":true,"atMs":2000,"text":"Earlier answer"}],"header":{"canPrompt":true}}`,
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
	h.app.resumeRecorded(h.app.project, agent.PluginID, agent.AgentID, "recorded-1", false)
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

// A message typed under a recorded session resumes it and is sent as the resumed session's
// first turn: the viewer closes for the live conversation, which holds the record and the turn.
func TestAgentRecordContinueResumesAndSendsTheTypedMessage(t *testing.T) {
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
	if !h.app.canResume(agent.PluginID, agent.AgentID) {
		t.Fatal("the sample agent cannot resume its sessions")
	}

	h.app.continueRecord(h.app.project, record)
	if fake.count("agents.start") != 0 || record.continuing {
		t.Fatal("an empty message resumed the session")
	}
	record.conversation.prompt = "  Continue the earlier work  "
	h.app.continueRecord(h.app.project, record)
	if !record.continuing {
		t.Fatal("the viewer does not show that the session is resuming")
	}
	h.app.continueRecord(h.app.project, record)
	h.settleUntil("the resumed conversation's first turn", func() bool { return fake.count("agents.prompt") == 1 })
	if fake.count("agents.start") != 1 {
		t.Fatalf("starts = %d, want one resume", fake.count("agents.start"))
	}
	var prompt struct{ Session, Text string }
	if sent := fake.sent("agents.prompt"); json.Unmarshal(sent[0], &prompt) != nil || prompt.Session != "agent-1" || prompt.Text != "Continue the earlier work" {
		t.Fatalf("continuation request = %s", sent)
	}
	if h.app.agentsView.history.record != nil {
		t.Fatal("the viewer stayed open after its session resumed")
	}
	resumed := h.app.agentsView.conversations[len(h.app.agentsView.conversations)-1]
	if resumed.transcript.AgentSessionID != "recorded-1" || resumed.prompt != "" || resumed.sendWhenReady {
		t.Fatalf("resumed conversation = %+v", resumed)
	}
	if len(h.app.agentsView.resumePrompts) != 0 {
		t.Fatal("the sent message is still waiting")
	}
}

// A session that does not start gives the message back to the viewer, still typed; a message
// waiting for a conversation that already has a draft goes in front of it and is not sent.
func TestAgentResumePromptFailureAndDraft(t *testing.T) {
	a := &App{}
	record := &agentRecord{pluginID: "p", agentID: "a", sessionID: "s", continuing: true,
		conversation: &agentConversation{prompt: "typed"}}
	a.agentsView.history.record = record
	a.queueResumePrompt(aiwindow.Resume{PluginID: "p", AgentID: "a", SessionID: "s", Prompt: "typed"})
	a.dropResumePrompt("p", "a", "s")
	if record.continuing || record.conversation.prompt != "typed" || len(a.agentsView.resumePrompts) != 0 || a.agentsView.history.record != record {
		t.Fatalf("after a failed start: continuing=%v prompt=%q waiting=%v", record.continuing, record.conversation.prompt, a.agentsView.resumePrompts)
	}

	a.queueResumePrompt(aiwindow.Resume{PluginID: "p", AgentID: "a", SessionID: "s", Prompt: "first"})
	live := &agentConversation{agent: agents.CatalogAgent{PluginID: "p", AgentID: "a"}, prompt: "draft"}
	a.takeResumePrompt(nil, live, "other")
	if live.prompt != "draft" || len(a.agentsView.resumePrompts) != 1 {
		t.Fatal("a message went to another session's conversation")
	}
	a.takeResumePrompt(nil, live, "s")
	if live.prompt != "first\n\ndraft" || live.sendWhenReady || a.agentsView.history.record != record {
		// The viewer's field holds other text than the message taken, so it stays open.
		t.Fatalf("draft conversation: prompt=%q send=%v", live.prompt, live.sendWhenReady)
	}

	// Attachments the user is putting together are not sent with the message.
	a.queueResumePrompt(aiwindow.Resume{PluginID: "p", AgentID: "a", SessionID: "s", Prompt: "second"})
	attached := &agentConversation{agent: agents.CatalogAgent{PluginID: "p", AgentID: "a"}, attachments: []string{"/tmp/shot.png"}}
	a.takeResumePrompt(nil, attached, "s")
	if attached.prompt != "second" || attached.sendWhenReady || len(attached.attachments) != 1 {
		t.Fatalf("attachment-only draft: prompt=%q send=%v attachments=%v", attached.prompt, attached.sendWhenReady, attached.attachments)
	}
}

// A message typed under a session of another project waits in its viewer until that project's
// tab takes it: a folder that is gone leaves it there to send again, and the tab that takes it
// closes the viewer in the tab it was typed in.
func TestAgentRecordContinueInAnotherProjectKeepsTheMessageUntilTaken(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, conversation)
	agent := conversation.agent
	agent.Modes, agent.ReadsSessions, agent.MayReadSessions = []string{"native"}, true, true
	h.app.agentsView.catalog = []agents.CatalogAgent{agent}
	record := h.app.recordViewer(&agentRecord{agent: agent.Key(), pluginID: agent.PluginID, agentID: agent.AgentID,
		sessionID: "recorded-1", cwd: filepath.Join(t.TempDir(), "moved")})
	h.app.agentsView.history.record = record
	record.conversation.prompt = "Go on"
	h.app.continueRecord(h.app.project, record)
	if h.app.agentsView.history.record != record || record.conversation.prompt != "Go on" || record.continuing {
		t.Fatalf("after a missing folder: viewer=%v prompt=%q continuing=%v", h.app.agentsView.history.record == record, record.conversation.prompt, record.continuing)
	}
	if len(h.app.agentsView.resumePrompts) != 0 {
		t.Fatal("a message for a folder that is gone still waits")
	}

	window := h.app.sessions
	if window == nil {
		t.Fatal("the harness window has no tab strip")
	}
	destination := &App{sessions: window}
	tabs := window.list
	window.list = append(append([]*App(nil), tabs...), destination)
	t.Cleanup(func() { window.list = tabs })
	destination.queueResumePrompt(aiwindow.Resume{PluginID: agent.PluginID, AgentID: agent.AgentID, SessionID: "recorded-1", Prompt: "Go on"})
	live := &agentConversation{agent: agent}
	destination.takeResumePrompt(nil, live, "recorded-1")
	if live.prompt != "Go on" || !live.sendWhenReady || h.app.agentsView.history.record != nil {
		t.Fatalf("after the other tab took it: prompt=%q send=%v viewer open=%v", live.prompt, live.sendWhenReady, h.app.agentsView.history.record != nil)
	}
}

// A message waiting for a busy conversation is sent when its turn ends in a result the window
// applies without any input: the repaint that follows runs no After callbacks.
func TestAgentResumeMessageSendsWhenTheTurnEndsWithoutInput(t *testing.T) {
	conversation := sampleAgentConversation()
	fixturePrompt(conversation.transcript, "first")
	fixtureAccepted(conversation.transcript, 1)
	h, fake := showAgentConversationWith(t, conversation)
	fake.mu.Lock()
	fake.answers = resumeHistoryAnswers()
	fake.mu.Unlock()
	h.app.agentsView.pumping = true
	conversation.prompt, conversation.sendWhenReady = "Go on", true
	h.redraw()
	if !conversation.sendWhenReady || fake.count("agents.prompt") != 0 {
		t.Fatal("the message did not wait for the turn to end")
	}
	h.app.post(func(*App) {
		fixtureEvent(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
	})
	h.app.drain()
	if conversation.sendWhenReady || !conversation.busy {
		t.Fatalf("after the turn ended: waiting=%v busy=%v", conversation.sendWhenReady, conversation.busy)
	}
	h.settleUntil("the waiting message", func() bool { return fake.count("agents.prompt") == 1 })
}

// View from the Start opens another reader of the same session; what was typed under the first
// stays in the field.
func TestAgentRecordViewFromStartKeepsTheMessage(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, conversation)
	agent := conversation.agent
	whole := agents.RecordedSession{Agent: agent.Key(), PluginID: agent.PluginID, AgentID: agent.AgentID, SessionID: "recorded-1", Path: "/s1.jsonl"}
	record := h.app.recordViewer(&agentRecord{agent: agent.Key(), pluginID: agent.PluginID, agentID: agent.AgentID,
		sessionID: "recorded-1", path: "/s1.jsonl", whole: &whole})
	h.app.agentsView.history.record = record
	record.conversation.prompt = "Half typed"
	h.app.viewRecordFromStart(h.app.project, record)
	shown := h.app.agentsView.history.record
	if shown == record || shown.conversation.prompt != "Half typed" {
		t.Fatalf("View from the Start: new reader=%v prompt=%q", shown != record, shown.conversation.prompt)
	}
}

// The History tab's viewer goes on with its session in an editor tab: Open in Editor resumes the
// session there with its record, sends nothing, and leaves what was typed under the viewer; a
// second click shows that conversation's tab rather than resuming the session again.
func TestAgentRecordOpenInEditorResumesTheSessionInAnEditorTab(t *testing.T) {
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
	record.conversation.prompt = "a draft"
	h.app.agentsView.history.record = record
	h.app.chooseAgentsTab(h.app.project, agentsTabHistory)
	h.redraw()
	h.settle()

	h.clickNamed(i18n.Shared(h.app.language(), "desktop.agents.openInEditor"))
	h.settleUntil("the resumed conversation", func() bool { return len(h.app.agentsView.conversations) == 2 })
	resumed := h.app.agentsView.conversations[1]
	h.settleUntil("the resumed conversation's record", func() bool { return len(resumed.transcript.Entries) == 2 })
	if resumed.tab == 0 || h.app.selectedAgentTab(h.app.project.docs.group) != resumed {
		t.Fatal("the resumed conversation is not shown in an editor tab")
	}
	var start agents.StartRequest
	if starts := fake.sent("agents.start"); len(starts) != 1 || json.Unmarshal(starts[0], &start) != nil || start.Resume != "recorded-1" {
		t.Fatalf("resume request = %s", starts)
	}
	if fake.count("agents.prompt") != 0 || resumed.prompt != "" {
		t.Fatal("opening the session in an editor tab sent or moved the viewer's draft")
	}
	if h.app.agentsView.history.record != record || record.conversation.prompt != "a draft" {
		t.Fatal("the viewer lost what was typed under it")
	}

	h.app.openRecordInEditor(h.app.project, record)
	h.settle()
	if len(h.app.agentsView.conversations) != 2 || fake.count("agents.start") != 1 {
		t.Fatal("opening the session again started a duplicate conversation")
	}
}
