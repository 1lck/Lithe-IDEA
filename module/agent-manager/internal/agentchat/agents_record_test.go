package agentchat

import (
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// showAgentHistory opens the History tab of an English window listing sessions, with Core
// answering reads from fake.
func showAgentHistory(t *testing.T, fake *agentstest.RecordCore) *harness {
	t.Helper()
	h := newHarness(t, windowOptions{core: fake})
	h.open(t.TempDir())
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{{PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample",
		Forms: []string{"conversation"}, MayRun: true, ReadsSessions: true, MayReadSessions: true}}
	v.configured = true
	v.tab = agentsTabHistory
	v.history.loaded = true
	v.history.sessions = fake.Sessions
	v.history.total = uint64(len(fake.Sessions))
	v.history.rebuildRows()
	h.window.setToolOpen(!h.window.toolOpen)
	h.settleChain()
	h.settle()
	return h
}

func recordedSession(fake *agentstest.RecordCore, title string) agents.RecordedSession {
	return agents.RecordedSession{
		Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s1",
		Path: "/s1.jsonl", ReadBytes: fake.Size(), Generation: 7, Title: title,
	}
}

// A recorded session shows as its conversation did: prompts as the user's, a turn's tool calls
// folded under its worked line with the tool's title rather than a raw record line, and the
// final reply as the agent's answer.
func TestAgentHistoryViewShowsTheSessionAsAConversation(t *testing.T) {
	fake := &agentstest.RecordCore{Lines: []uint64{10, 10, 10, 10}}
	fake.Message = func(i int) agents.RecordedMessage {
		return []agents.RecordedMessage{
			{ID: "u1", Role: "user", Text: "Why is the cart total off?"},
			{ID: "t1", Role: "tool", ToolCallID: "call-1", ToolName: "Read", Title: "Read cart.go", ToolKind: "read", Status: "pending"},
			{ID: "t1r", Role: "tool", ToolCallID: "call-1", Status: "completed", Text: "func Total() float64"},
			{ID: "a1", Role: "assistant", Text: "It sums floats; summing cents fixes it."},
		}[i]
	}
	fake.Sessions = []agents.RecordedSession{recordedSession(fake, "Fix the cart total")}
	h := showAgentHistory(t, fake)
	h.click(center(h.shownText("Fix the cart total")))
	h.settleUntil("the recorded conversation", func() bool { return h.shows("It sums floats; summing cents fixes it.") })
	record := h.app.agentsView.history.record
	entries := record.conversation.transcript.Entries
	if len(entries) != 3 || entries[1].Kind != agents.EntryTool || entries[1].Title != "Read cart.go" ||
		entries[1].Status != "completed" || entries[1].Output != "func Total() float64" {
		t.Fatalf("the tool call and its result did not fold into one call: %+v", entries)
	}
	if !h.shows("Why is the cart total off?") || h.shows("Tool · Read") {
		t.Fatal("the session did not show its prompt, or showed a raw record line")
	}
	fake.Mu.Lock()
	page := fake.Pages[0]
	fake.Mu.Unlock()
	if page["generation"] != int64(7) || page["direction"] != "before" || page["cursor"] != fake.Size() {
		t.Fatalf("the viewer did not read the last page of the listed file version: %v", page)
	}
	h.click(center(h.hitLabeled(i18n.Shared(i18n.English, "desktop.agents.record.bannerBack"))))
	h.settle()
	if h.app.agentsView.history.record != nil || !h.shows("Fix the cart total") {
		t.Fatal("the way back did not return to the session list")
	}
}

// Scrolling up to the top of a session reads the page before, and the row that was first stays
// at the top of the list, as a chat does; there is nothing to click.
func TestAgentHistoryLoadsEarlierPagesOnScrollingUp(t *testing.T) {
	// Three pages of 40 prompts each, every page taller than the window.
	fake := &agentstest.RecordCore{}
	for range 120 {
		fake.Lines = append(fake.Lines, 6400)
	}
	fake.Sessions = []agents.RecordedSession{recordedSession(fake, "Long conversation")}
	h := showAgentHistory(t, fake)
	h.click(center(h.shownText("Long conversation")))
	h.settleUntil("the last page", func() bool { return h.shows("line 119") })
	h.redraw()
	h.settle()
	record := h.app.agentsView.history.record
	if record.low != 80*6400 || h.shows("line 80") {
		t.Fatalf("the viewer did not open at the end of its last page alone: low %d", record.low)
	}
	list := &record.conversation.list
	list.ScrollTo(0, ui.ListStart)
	h.redraw()
	h.settleUntil("the earlier page", func() bool { return record.low == 40*6400 && !record.loading })
	h.redraw()
	h.settle()
	// The row of line 80, first before the page came in, still starts at the top of the list.
	top := record.conversation.transcriptBox.Rect().Y
	kept := false
	for _, shown := range record.conversation.shownRows {
		row := record.conversation.rows[shown.index]
		if row.kind == agentRowRecordBefore || row.kind == agentRowRecordAfter {
			continue
		}
		if record.conversation.transcript.Entries[row.entry].Text == "line 80" {
			y := shown.box.Rect().Y
			kept = y >= top-1 && y <= top+8
		}
	}
	if !kept {
		t.Fatal("the row that was first did not stay at the top of the list")
	}
	if record.low != 40*6400 {
		t.Fatal("the viewer read on upward without being scrolled up")
	}
	list.ScrollTo(0, ui.ListStart)
	h.redraw()
	h.settleUntil("the first page", func() bool { return record.low == 0 && !record.loading })
	if h.hasControl("Load Earlier Messages") || h.hasControl("Load More") {
		t.Fatal("the viewer offered a button for reading on")
	}
}

// A search result opens its session at the hit, with the file version the hit was found in,
// and View from the Start reads it from the top.
func TestAgentHistoryHitOpensAtTheHit(t *testing.T) {
	fake := &agentstest.RecordCore{Lines: []uint64{10, 10, 10}}
	fake.Sessions = []agents.RecordedSession{recordedSession(fake, "Fix the cart total")}
	h := showAgentHistory(t, fake)
	history := &h.app.agentsView.history
	history.query, history.searched = "line", "line"
	history.hits = map[string]agents.SearchHit{agentSessionKey("dev.lithe.test.agent/sample", "s1"): {
		Agent: "dev.lithe.test.agent/sample", Path: "/s1.jsonl", SessionID: "s1", Range: agents.ByteRange{Start: 20, End: 30},
		PluginID: "dev.lithe.test.agent", AgentID: "sample", ReadBytes: 30, Generation: 7,
	}}
	history.rebuildRows()
	h.redraw()
	h.settleUntil("the hit's preview", func() bool { return h.shows("line 2") })

	h.click(center(h.shownText("Fix the cart total")))
	h.settleUntil("the hit's page", func() bool { return history.record != nil && history.record.whole != nil && h.shows("line 2") })
	if history.record.title != "Fix the cart total" || !h.shows(i18n.Shared(i18n.English, "desktop.agents.record.bannerBack")) {
		t.Fatalf("the search hit did not open its titled record in the viewer: title=%q", history.record.title)
	}
	fake.Mu.Lock()
	page := fake.Pages[0]
	fake.Mu.Unlock()
	if page["generation"] != int64(7) || page["cursor"] != uint64(20) || page["size"] != uint64(30) || page["direction"] != "after" {
		t.Fatalf("the hit was not read from the hit in the file version it was found in: %v", page)
	}
	h.click(center(h.hitLabeled("View from the Start")))
	h.settleUntil("the session from its start", func() bool { return h.shows("line 0") })
}

// A relative link in a recorded reply is relative to the session's folder: one in a session of
// another project names nothing in this one.
func TestAgentHistoryLinksResolveAgainstTheSessionFolder(t *testing.T) {
	root := t.TempDir()
	elsewhere := filepath.Join(filepath.Dir(root), "elsewhere")
	if _, _, ok := agentLinkTarget(root, &Conversation{history: &agentRecord{cwd: elsewhere}}, "main.go"); ok {
		t.Fatal("a relative link of another project's session resolved into this one")
	}
	path, line, ok := agentLinkTarget(root, &Conversation{history: &agentRecord{cwd: filepath.Join(root, "cmd")}}, "main.go:3")
	if !ok || path != filepath.Join(root, "cmd", "main.go") || line != 3 {
		t.Fatalf("a link of a session in a folder of the project = %q:%d, %v", path, line, ok)
	}
	if path, _, ok := agentLinkTarget(root, &Conversation{}, "main.go"); !ok || path != filepath.Join(root, "main.go") {
		t.Fatalf("a live conversation's link = %q, %v; want it relative to the project", path, ok)
	}
}

func TestAgentHistoryChangedFileOffersAnIndependentRefresh(t *testing.T) {
	fake := &agentstest.RecordCore{Lines: []uint64{10}, Changed: true}
	fake.Sessions = []agents.RecordedSession{recordedSession(fake, "Changed conversation")}
	h := showAgentHistory(t, fake)
	h.click(center(h.shownText("Changed conversation")))
	h.settleUntil("the changed-file message", func() bool { return h.shows("Refresh History") })
	if h.app.agentsView.history.record == nil || !h.app.agentsView.history.record.changed {
		t.Fatal("the changed record did not stop paging")
	}
	h.click(center(h.hitLabeled("Refresh History")))
	h.settleUntil("the refreshed session list", func() bool {
		return h.app.agentsView.history.record == nil && !h.app.agentsView.history.refreshing && h.shows("Changed conversation")
	})
	fake.Mu.Lock()
	fake.Changed = false
	fake.Mu.Unlock()
	h.click(center(h.shownText("Changed conversation")))
	h.settleUntil("the reopened record", func() bool { return h.shows("line 0") })
	// The action is also available in an editor conversation with its tool window closed.
	h.window.setToolOpen(!h.window.toolOpen)
	h.app.refreshRecordHistory(h.app.project())
	h.settleUntil("history opened from outside the tool window", func() bool {
		return h.window.toolOpen && h.shows("Changed conversation")
	})
	if fake.PageCount() < 2 {
		t.Fatal("the reopened record was not read again")
	}
}

// A wide history record viewer keeps agentRecordComposer inside ui.Container so agentTierOf
// measures the panel width and caps the composer popover at 460px just like the main composer.
func TestAgentRecordComposerPopoverCapsWidthWhenWide(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.transcript.Session = "agent-existing"
	h := showAgentConversation(t, conversation)
	if err := h.driver.Resize(1440, 900); err != nil {
		t.Fatal(err)
	}
	agent := conversation.agent
	agent.Modes, agent.ReadsSessions, agent.MayReadSessions = []string{"native"}, true, true
	h.app.agentsView.catalog = []agents.CatalogAgent{agent}
	fake := &composerCore{Core: agentstest.Core{Answers: agentstest.ResumeAnswers()}}
	h.app.agentKernel = agents.NewClient(fake)
	h.window.tool = foundTool
	h.app.agentsView.pumping = true
	record := h.app.recordViewer(&agentRecord{
		agent: agent.Key(), pluginID: agent.PluginID, agentID: agent.AgentID,
		sessionID: "recorded-1", title: "Earlier work", cwd: h.app.project().Root,
		warmed: true,
	})
	h.app.agentsView.history.record = record
	h.app.agentsView.tab = agentsTabHistory

	setRightWidth := func(width float32) {
		t.Helper()
		h.window.toolWidth = width
		// Container width queries settle on the second paint after a size change.
		h.redraw()
		h.redraw()
		h.settleChain()
	}
	clearComposer := func() {
		t.Helper()
		composerKey(t, h, gfx.KeyEscape, 0)
		h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.promptLabel"))
		if err := h.driver.SelectText(0, len([]rune(record.conversation.prompt))); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
		h.settleChain()
	}

	promptLabel := i18n.Shared(h.window.lang, "desktop.agents.promptLabel")

	// Wide panel (>= agentBreakpointMedium): composer is wide and trigger popover stays capped at the 326pt prototype width.
	setRightWidth(640)
	typeComposer(t, h, record.conversation, "/re")
	promptHit := h.pageHit(promptLabel)
	if promptHit.Bounds.Width <= agentBreakpointMedium || promptHit.Bounds.Y <= 0 {
		t.Fatalf("unexpected prompt bounds in wide record viewer: %+v", promptHit.Bounds)
	}
	reviewHit := h.pageHit("review")
	if reviewHit.Bounds.Width > 326 || reviewHit.Bounds.Width < 300 {
		t.Fatalf("wide record composer popover candidate width = %v, want in [300, 326] (prompt width = %v)",
			reviewHit.Bounds.Width, promptHit.Bounds.Width)
	}
	if reviewHit.Bounds.Width >= promptHit.Bounds.Width-80 {
		t.Fatalf("wide record composer popover should stay narrower than prompt: candidate=%v prompt=%v",
			reviewHit.Bounds.Width, promptHit.Bounds.Width)
	}

	// Narrow panel (< 326pt): popover follows the composer shell width instead of overflowing.
	clearComposer()
	setRightWidth(280)
	typeComposer(t, h, record.conversation, "/re")
	narrowReviewHit := h.pageHit("review")
	if narrowReviewHit.Bounds.Width >= 280 || narrowReviewHit.Bounds.Width <= 180 {
		t.Fatalf("narrow record composer popover candidate width = %v, want in (180, 280)", narrowReviewHit.Bounds.Width)
	}

	// Restoring wide width caps the popover at 326pt again and keyboard acceptance inserts the command.
	clearComposer()
	setRightWidth(640)
	typeComposer(t, h, record.conversation, "/re")
	restoredReviewHit := h.pageHit("review")
	if restoredReviewHit.Bounds.Width > 326 || restoredReviewHit.Bounds.Width < 300 {
		t.Fatalf("restored wide record composer popover candidate width = %v, want in [300, 326]",
			restoredReviewHit.Bounds.Width)
	}
	composerKey(t, h, gfx.KeyTab, 0)
	if record.conversation.prompt != "/review " || len(record.conversation.references) != 1 || record.conversation.references[0].ID != "review-id" {
		t.Fatalf("record composer command acceptance = %q %+v", record.conversation.prompt, record.conversation.references)
	}
}
