package workbench

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// A viewer's background resume does not hold back a new conversation: both start. A second new
// conversation of the same agent waits for the first, as a double click must not start two.
func TestAgentWarmupDoesNotHoldBackANewConversation(t *testing.T) {
	h, fake, record := warmRecordHarness(t)
	agent := h.app.agentsView.catalog[0]
	h.app.warmRecord(h.app.project, record)
	if !record.warming {
		t.Fatal("focusing the field did not resume the session")
	}
	if h.app.agentsView.starting() {
		t.Fatal("a background resume shows as a start")
	}
	if !h.app.canStartConversation(agent) {
		t.Fatal("a background resume holds back a new conversation")
	}
	h.app.startConversation(h.app.project, agent, "")
	if !h.app.agentsView.starting() || h.app.canStartConversation(agent) {
		t.Fatal("a new conversation that is starting does not show as one, or lets a second start beside it")
	}
	h.app.startConversation(h.app.project, agent, "")
	h.settleUntil("both sessions", func() bool { return len(h.app.agentsView.starts) == 0 && len(h.app.agentsView.conversations) == 3 })
	if got := fake.count("agents.start"); got != 2 {
		t.Fatalf("agents.start ran %d times, want the resume and one new conversation", got)
	}
	if !h.app.canStartConversation(agent) || h.app.agentsView.starting() {
		t.Fatal("the starts that ended still hold back a new conversation")
	}
}

// An event the build cannot decode is passed over: the conversation's later events apply, the
// reader moves past it, and the user is told once for its kind.
func TestAgentUndecodableEventIsSkippedAndReportedOnce(t *testing.T) {
	conversation := sampleAgentConversation()
	h := showAgentConversation(t, conversation)
	var batch agents.EventBatch
	if err := json.Unmarshal([]byte(`{"events":[
		{"sequence":1,"session":"agent-1","event":{"kind":"futureKind","turn":"not a number"}},
		{"sequence":2,"session":"agent-1","event":{"kind":"message","turn":1,"role":"assistant","messageID":"m1","text":"Still here"}},
		{"sequence":3,"session":"agent-1","event":{"kind":"futureKind","turn":"not a number"}}
	],"next":3}`), &batch); err != nil {
		t.Fatalf("the batch did not decode: %v", err)
	}
	h.app.reportUndecodedAgentEvents(batch)
	fixtureBatch(&h.app.agentsView, batch, h.app.now())
	if conversation.seen != 3 || h.app.agentsView.cursor != 3 {
		t.Fatalf("seen = %d, cursor = %d, want both past the batch", conversation.seen, h.app.agentsView.cursor)
	}
	entries := conversation.transcript.Entries
	if len(entries) != 1 || entries[0].Text != "Still here" {
		t.Fatalf("entries = %+v, want only the message that decoded", entries)
	}
	want := i18n.SharedFormat(h.app.language(), "desktop.agents.eventSkipped", map[string]string{"kind": "futureKind"})
	told := 0
	for _, entry := range h.app.notifications.list {
		if entry.text == want {
			told++
		}
	}
	if told != 1 {
		t.Fatalf("the skipped kind was reported %d times, want once: %+v", told, h.app.notifications.list)
	}
}

// The viewers of a session that goes on in a conversation close unless they hold a draft of
// their own: attachments alone are a draft, and what was sent is not.
func TestAgentResumeViewersWithADraftStayOpen(t *testing.T) {
	h, _, record := warmRecordHarness(t)
	key := agentResumeKey(record.pluginID, record.agentID, record.sessionID)
	v := &h.app.agentsView

	record.conversation.attachments = []string{"/notes/a.txt"}
	h.app.closeResumeViewers(key, "", []string{"/notes/b.txt"})
	if v.history.record != record || len(record.conversation.attachments) != 1 {
		t.Fatal("a viewer holding attachments of its own was closed with a message that had none of them")
	}
	record.conversation.prompt = "A draft of its own"
	h.app.closeResumeViewers(key, "What was sent", nil)
	if v.history.record != record || record.conversation.prompt != "A draft of its own" {
		t.Fatal("a viewer holding a draft of its own was closed")
	}
	h.app.closeResumeViewers(agentResumeKey(record.pluginID, record.agentID, "another-session"), "", nil)
	if v.history.record != record {
		t.Fatal("a viewer of another session was closed")
	}
	h.app.closeResumeViewers(key, "A draft of its own", []string{"/notes/a.txt"})
	if v.history.record != nil {
		t.Fatal("the viewer holding exactly what was sent stayed open")
	}

	empty := h.app.recordViewer(&agentRecord{agent: record.agent, pluginID: record.pluginID, agentID: record.agentID, sessionID: record.sessionID})
	v.history.record = empty
	h.app.closeResumeViewers(key, "What was sent", nil)
	if v.history.record != nil {
		t.Fatal("a viewer with nothing typed under it stayed open beside the conversation")
	}
}

// A search hit opened in the editor shows the tab the session already has: a reader not resumed
// yet reads again from the match and keeps its draft, and a running conversation scrolls to the
// matched message. Neither opens a second tab.
func TestAgentHistoryHitOpensTheSessionsOwnTab(t *testing.T) {
	h, fake, session := liveAgentConversations(t, 1)
	v := &h.app.agentsView
	hit := agents.SearchHit{
		Agent: session.Agent, PluginID: session.PluginID, AgentID: session.AgentID, SessionID: session.SessionID,
		Path: session.Path, Range: agents.ByteRange{Start: 50, End: 100}, AtMs: 2000, ReadBytes: 100,
	}

	h.app.openHistoryInEditor(h.app.project, session)
	h.settleUntil("the reader's page", func() bool {
		return len(v.conversations) == 2 && len(v.conversations[1].transcript.Entries) == 2
	})
	reader := v.conversations[1]
	reader.prompt = "A draft under the reader"
	tab, pages := reader.tab, fake.count("agentSessions.page")
	h.app.openHistoryHitInEditor(h.app.project, hit)
	h.settleUntil("the reader read from the match", func() bool { return fake.count("agentSessions.page") == pages+1 && reader.history.read })
	if len(v.conversations) != 2 || reader.tab != tab || !reader.isDormantHistory() {
		t.Fatalf("conversations = %d, tab %d (was %d): the match opened a second tab or changed the reader", len(v.conversations), reader.tab, tab)
	}
	if reader.history.start != 50 || reader.prompt != "A draft under the reader" {
		t.Fatalf("the reader starts at %d with draft %q, want the match at 50 and its draft", reader.history.start, reader.prompt)
	}

	// The reader goes on with its session, then the same match is asked for again.
	h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	// Continue while the first hit is loading, then replace that reader before its reply.
	h.app.openHistoryHitInEditor(h.app.project, hit)
	h.app.continueConversation(h.app.project, reader, surfaceButton)
	h.app.openHistoryHitInEditor(h.app.project, hit)
	h.settleUntil("the reader's session", func() bool { return fake.count("agents.prompt") == 1 && !reader.busy })
	record := reader.history
	if !reader.transcript.Live() || reader.isDormantHistory() || record == nil {
		t.Fatalf("the reader did not go on with its session: live=%v record=%v", reader.transcript.Live(), record != nil)
	}
	record.keep, record.keepPending = 0, false
	h.app.openHistoryHitInEditor(h.app.project, hit)
	if len(v.conversations) != 2 || reader.tab != tab {
		t.Fatalf("conversations = %d, tab %d (was %d): the match opened a second tab beside the running one", len(v.conversations), reader.tab, tab)
	}
	var matched uint64
	for _, entry := range reader.transcript.Entries {
		if entry.AtMs == 2000 {
			matched = entry.Serial
		}
	}
	if matched == 0 || !record.keepPending || record.keep != matched || record.seek != nil {
		t.Fatalf("keep = %d pending %v seek %v, want the running conversation scrolled to entry %d", record.keep, record.keepPending, record.seek, matched)
	}
}

// The failing operation is selected per session, so both reads can execute in any order.
type agentProjectionFault struct {
	agentCore
	op       string
	attempts int
}

func (f *agentProjectionFault) Execute(ctx context.Context, command string, args, result any) error {
	query := args.(map[string]any)
	if query["session"] == "first" && query["op"] == f.op {
		f.attempts++
		if f.attempts == 1 {
			return &core.Error{Details: "agentSessions.invalidPage"}
		}
	}
	return f.agentCore.Execute(ctx, command, args, result)
}

func TestAgentProjectionFailureRetriesOnlyItsOwnSession(t *testing.T) {
	for _, op := range []string{"clearHistory", "read"} {
		t.Run(op, func(t *testing.T) {
			a := &App{}
			first := &agentConversation{transcript: agents.NewTranscript("first", "", "")}
			healthy := &agentConversation{transcript: agents.NewTranscript("second", "", "")}
			v := &a.agentsView
			v.conversations = []*agentConversation{first, healthy}
			if op == "clearHistory" {
				first.transcript.Entries = []agents.Entry{{Recorded: true, Text: "private"}}
				first.clearRecordTicket = 2
				first.transcript.HideHistory(2)
			}
			fake := &agentProjectionFault{op: op}
			fake.answers = map[string]string{"agents.projection": `{"revision":5,"ticket":2,"reset":true,"rows":[{"serial":1,"text":"live"}]}`}
			kernel := agents.NewClient(fake)
			now := time.Unix(100, 0)
			step := func(at time.Time, next uint64) time.Duration {
				versions, reads, timeout := v.projectionReads(at)
				batch := agents.EventBatch{Next: next, Projections: map[string]agents.ProjectionBatch{}, Events: []agents.SessionEvent{{Session: "second", Sequence: next}}}
				readAgentProjections(context.Background(), kernel, &batch, versions, reads)
				a.finishAgentProjectionReads(&batch, reads, at)
				applyAgentBatch(v, batch, at)
				return timeout
			}
			step(now, 1)
			if fake.attempts != 1 || len(first.transcript.Entries) != 0 || len(healthy.transcript.Entries) != 1 || v.cursor != 1 {
				t.Fatal("the failed session blocked another projection or restored hidden rows")
			}
			if timeout := step(now, 2); timeout != agentRetryDelay || fake.attempts != 1 || healthy.seen != 2 || v.cursor != 2 {
				t.Fatalf("other events or the retry delay were lost: timeout=%v attempts=%d", timeout, fake.attempts)
			}
			if timeout := step(now.Add(agentRetryDelay), 3); timeout != 0 || fake.attempts != 2 || first.clearRecordTicket != 0 || !first.projectionRetryAt.IsZero() || len(first.transcript.Entries) != 1 || first.transcript.Entries[0].Text != "live" {
				t.Fatal("the session did not recover at its retry deadline")
			}
		})
	}
}
