package agentchat

import (
	"errors"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// subagentAt is a subagent whose first request is in path.
func subagentAt(thread, parent, title, path string) agents.Subagent {
	return agents.Subagent{ThreadID: thread, ParentThreadID: parent, Title: title,
		Calls: []agents.CallRow{{Path: path, ReadBytes: 10, Generation: 3}}}
}

// subagentReads is how many times Core was asked for a session's subagents.
func subagentReads(fake *agentstest.RecordCore) int {
	fake.Mu.Lock()
	defer fake.Mu.Unlock()
	return len(fake.SubagentReads)
}

// A subagent's own file opens from its start, one kept in the session's file at its first
// request, and one that made no request does not open.
func TestAgentSubagentHit(t *testing.T) {
	session := agents.RecordedSession{Agent: "p/a", PluginID: "p", AgentID: "a", SessionID: "s", Path: "/s.jsonl"}
	own := subagentAt("t", "", "", "/t.jsonl")
	own.Calls[0].Call.Range = agents.ByteRange{Start: 4, End: 8}
	hit, ok := subagentHit(session, own)
	if !ok || hit.Path != "/t.jsonl" || hit.SessionID != "s" || hit.Range != (agents.ByteRange{}) {
		t.Fatalf("own file: %+v, %v", hit, ok)
	}
	shared := own
	shared.Calls = slices.Clone(own.Calls)
	shared.Calls[0].Path = session.Path
	if hit, ok = subagentHit(session, shared); !ok || hit.Path != session.Path || hit.Range != (agents.ByteRange{Start: 4, End: 8}) {
		t.Fatalf("in the session's file: %+v, %v", hit, ok)
	}
	if _, ok = subagentHit(session, agents.Subagent{ThreadID: "t"}); ok {
		t.Fatal("a subagent without a request opens")
	}
}

// Subagents stay folded, unread, until the count under their session is clicked. That click does
// not open the session; one on a subagent opens the subagent's file. Folding again keeps what
// was read.
func TestAgentHistoryFoldsSubagentsUnderTheirSession(t *testing.T) {
	fake := &agentstest.RecordCore{Lines: []uint64{10}}
	session := recordedSession(fake, "Fix the cart total")
	session.SubagentCount = 2
	fake.Sessions = []agents.RecordedSession{session}
	fake.Subagents = map[string]agents.Subagents{"s1": {Subagents: []agents.Subagent{
		subagentAt("t1", "", "Find the callers", "/t1.jsonl"), subagentAt("t2", "t1", "Read the tests", "/t2.jsonl"),
	}}}
	h := showAgentHistory(t, fake)
	if h.shows("Find the callers") || subagentReads(fake) != 0 {
		t.Fatal("subagents were read or shown before the user unfolded them")
	}

	h.clickNamed("2 subagents")
	h.settleUntil("the subagents", func() bool { return h.shows("Find the callers") && h.shows("Read the tests") })
	if h.app.agentsView.history.record != nil {
		t.Fatal("unfolding the subagents opened the session")
	}
	parent, child := h.shownText("Find the callers"), h.shownText("Read the tests")
	if title := h.shownText("Fix the cart total"); parent.Y <= title.Y || child.Y <= parent.Y || child.X <= parent.X || parent.X <= title.X {
		t.Fatalf("session %v, subagent %v, its own subagent %v are not nested", title, parent, child)
	}

	h.clickNamed("2 subagents")
	h.settleChain()
	if h.shows("Find the callers") {
		t.Fatal("the subagents did not fold")
	}
	h.clickNamed("2 subagents")
	h.settleUntil("the subagents again", func() bool { return h.shows("Find the callers") })
	if got := subagentReads(fake); got != 1 {
		t.Fatalf("read the subagents %d times, want once", got)
	}

	h.click(center(h.shownText("Read the tests")))
	h.settleUntil("the subagent's conversation", func() bool { return fake.PageCount() > 0 && h.app.agentsView.history.record != nil })
	fake.Mu.Lock()
	defer fake.Mu.Unlock()
	if path := fake.Pages[len(fake.Pages)-1]["path"]; path != "/t2.jsonl" {
		t.Fatalf("opened %v, want the subagent's file", path)
	}
}

// A session that changed has its subagents read again; a read that failed says so and is tried
// again by a click, not on its own.
func TestAgentHistoryRereadsSubagents(t *testing.T) {
	fake := &agentstest.RecordCore{Lines: []uint64{10}, SubagentsError: errors.New("reader stopped")}
	session := recordedSession(fake, "Fix the cart total")
	session.SubagentCount = 1
	fake.Sessions = []agents.RecordedSession{session}
	fake.Subagents = map[string]agents.Subagents{"s1": {Subagents: []agents.Subagent{subagentAt("t1", "", "Find the callers", "/t1.jsonl")}}}
	h := showAgentHistory(t, fake)
	failed := h.shared("desktop.agents.history.subagentsFailed")
	h.clickNamed("1 subagent")
	h.settleUntil("the failure", func() bool { return h.shows(failed) })
	h.redraw()
	h.settleChain()
	if got := subagentReads(fake); got != 1 {
		t.Fatalf("a failed read was tried %d times without a click", got)
	}
	fake.Mu.Lock()
	fake.SubagentsError = nil
	fake.Mu.Unlock()
	h.click(center(h.shownText(failed)))
	h.settleUntil("the subagents", func() bool { return h.shows("Find the callers") })

	history := &h.app.agentsView.history
	h.window.post(func() {
		history.sessions = slices.Clone(history.sessions)
		history.sessions[0].UpdatedAtMs++
		history.rebuildRows()
	})
	h.redraw()
	h.settleUntil("another read", func() bool { return subagentReads(fake) == 3 })
}

// Search results list matches, so nothing unfolds between them.
func TestAgentHistorySearchHidesSubagents(t *testing.T) {
	session := agents.RecordedSession{Agent: "p/a", SessionID: "s", SubagentCount: 1}
	h := agentHistory{total: 1, sessions: []agents.RecordedSession{session}}
	h.toggleSubagents(session)
	if len(h.rows) != 3 || h.rows[2].kind != agentRowSubagentNote || len(h.wantsSubagents) != 1 {
		t.Fatalf("unfolded rows = %+v, to read %d", h.rows, len(h.wantsSubagents))
	}
	h.searched = "x"
	h.rebuildRows()
	if len(h.rows) != 2 || len(h.wantsSubagents) != 0 {
		t.Fatalf("rows while searching = %+v", h.rows)
	}
}

// Revoking an agent's permission drops what was read of its subagents.
func TestAgentHistoryForgetsSubagentsOfUnreadableAgents(t *testing.T) {
	kept := agents.RecordedSession{Agent: "p/a", SessionID: "s", SubagentCount: 1}
	revoked := agents.RecordedSession{Agent: "p/b", SessionID: "s", SubagentCount: 1}
	h := agentHistory{total: 2, sessions: []agents.RecordedSession{kept, revoked}, subagents: map[string]*agentHistorySubagents{}}
	for _, session := range h.sessions {
		h.subagents[agentSessionKey(session.Agent, session.SessionID)] = &agentHistorySubagents{}
		h.toggleSubagents(session)
	}
	h.forgetUnreadable([]string{"p/a"})
	if len(h.subagents) != 1 || len(h.unfolded) != 1 || !h.showsSubagents(kept) || h.showsSubagents(revoked) {
		t.Fatalf("subagents = %v, unfolded = %v", h.subagents, h.unfolded)
	}
}

// A fork is a session beside the others, tagged before its title; the title itself keeps the
// session's words.
func TestAgentHistoryTagsForks(t *testing.T) {
	fake := &agentstest.RecordCore{Lines: []uint64{10}}
	original := recordedSession(fake, "Fix the cart total")
	fork := recordedSession(fake, "Try cents instead")
	fork.SessionID, fork.Path, fork.ParentSessionID = "s2", "/s2.jsonl", original.SessionID
	fake.Sessions = []agents.RecordedSession{original, fork}
	h := showAgentHistory(t, fake)
	tag, title := h.shownText(h.shared("desktop.agents.history.forkTag")), h.shownText("Try cents instead")
	if tag.Right() > title.X || tag.Y > title.Bottom() || tag.Bottom() < title.Y {
		t.Fatalf("the tag %v is not before the fork's title %v", tag, title)
	}
	if first := h.shownText("Fix the cart total"); first.X != tag.X {
		t.Fatalf("the fork starts at %v, the original at %v; they are not at one level", tag.X, first.X)
	}
	tags := 0
	for _, text := range h.driver.Snapshot().Texts {
		if text.Value == h.shared("desktop.agents.history.forkTag") {
			tags++
		}
	}
	if tags != 1 {
		t.Fatalf("%d sessions are tagged, want only the fork", tags)
	}
}
