package agentchat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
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
	fake.AnswerAll(agentstest.ResumeAnswers())
	h.window.tool = foundTool
	h.app.agentsView.pumping = true

	session := agents.RecordedSession{
		Agent: agent.Key(), PluginID: agent.PluginID, AgentID: agent.AgentID,
		SessionID: "recorded-1", Path: "/s1.jsonl", ReadBytes: 100, Title: "Earlier work", Cwd: h.app.project().Root,
	}
	h.app.openHistorySession(h.app.project(), session, true)
	h.settleUntil("dormant history tab page loaded", func() bool {
		conv := h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1")
		return conv != nil && len(conv.transcript.Entries) == 2
	})
	dormant := h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1")
	if dormant == nil || dormant.tab == 0 || !dormant.isDormantHistory() {
		t.Fatalf("dormant conversation = %+v, want dormant history in editor tab", dormant)
	}
	if fake.Count("agents.start") != 0 {
		t.Fatalf("opening history in editor tab started CLI eagerly: %d", fake.Count("agents.start"))
	}
	if h.app.agentsView.tab == agentsTabHistory {
		t.Fatal("opening history from editor rail switched the sidebar to History")
	}

	// Closing a dormant history editor tab removes it instead of docking a dead viewer to sidebar.
	h.app.CloseTab(h.app.project(), dormant)
	h.settle()
	if h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1") != nil {
		t.Fatal("closing a dormant history editor tab left it in conversations")
	}

	// Re-open in an editor tab, attach a file, type a follow-up prompt, and continue in place.
	h.app.openHistorySession(h.app.project(), session, true)
	h.settleUntil("reopened history page", func() bool {
		conv := h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1")
		return conv != nil && len(conv.transcript.Entries) == 2
	})
	dormant = h.app.findSessionConversation(agent.PluginID, agent.AgentID, "recorded-1")
	tabID := dormant.tab
	notePath := filepath.Join(h.app.project().Root, "note.txt")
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
	h.app.continueConversation(h.app.project(), dormant, SurfaceShortcut)
	h.settleUntil("resumed prompt delivered", func() bool { return fake.Count("agents.prompt") == 1 && !dormant.busy })

	if !dormant.transcript.Live() || dormant.tab != tabID || dormant.isDormantHistory() {
		t.Fatalf("after continue: live=%v tab=%d (want %d) dormant=%v", dormant.transcript.Live(), dormant.tab, tabID, dormant.isDormantHistory())
	}
	var started agents.StartRequest
	if requests := fake.Sent("agents.start"); len(requests) != 1 || json.Unmarshal(requests[0], &started) != nil || started.PreviousView != "history-view" || started.Resume != session.SessionID {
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
	if sent := fake.Sent("agents.prompt"); json.Unmarshal(sent[0], &sentPrompt) != nil ||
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
	p := h.app.project()
	lang := h.window.lang

	h.app.openAgentTab(p, conversation)
	h.redraw()
	h.settle()
	if !h.app.SwitcherShown(p) {
		t.Fatal("sidebar hid conversation switcher while an editor conversation is open")
	}
	h.shownText(i18n.Shared(lang, "desktop.agents.editorList.heading"))
	h.shownText("Refactor parser")

	// Docking back via the sidebar's dock button restores it into the sidebar.
	h.clickNamed(i18n.Shared(lang, "desktop.agents.editorList.dockBack"))
	h.settle()
	if conversation.tab != 0 || h.app.SidebarConversation() != conversation {
		t.Fatalf("after docking back from sidebar list: tab=%d sidebar=%v", conversation.tab, h.app.SidebarConversation())
	}
}

// The hint over the editor conversations wraps within the tool window, whole, in every language.
func TestAgentEditorSessionsHintFitsTheToolWindow(t *testing.T) {
	for _, lang := range []i18n.Language{i18n.English, i18n.Chinese} {
		conversation := sampleAgentConversation()
		h, _ := showAgentConversationWith(t, conversation)
		h.window.lang = lang
		h.app.openAgentTab(h.app.project(), conversation)
		h.redraw()

		card := h.pageHit(conversation.Title()).Bounds
		hint := i18n.Shared(lang, "desktop.agents.editorList.hint")
		if !h.shows(hint) {
			t.Fatalf("%v: the hint is not shown whole", lang)
		}
		for _, text := range h.driver.Snapshot().Texts {
			if line := strings.TrimSpace(text.Value); line != "" && strings.Contains(hint, line) &&
				text.Bounds.X+text.Bounds.Width > card.X+card.Width+1 {
				t.Errorf("%v: %q ends at %v, past the card's edge at %v", lang, line, text.Bounds.X+text.Bounds.Width, card.X+card.Width)
			}
		}
	}
}

// A step of the plan beside a conversation shows its whole line, done or not.
func TestAgentInspectorPlanStepsShowWhole(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.transcript.Plan = []agents.PlanEntry{
		{Content: "Read the cart", Status: "completed"}, {Content: "Sum integer cents", Status: "pending"},
	}
	h, _ := showAgentConversationWith(t, conversation)
	h.app.agentInspectorOf(conversation).open = true
	h.redraw()

	for _, step := range conversation.transcript.Plan {
		if height := h.shownText(step.Content).Height; height < 12 {
			t.Errorf("%q is %v points high, less than its letters", step.Content, height)
		}
	}
}

// Editor tab inspector widths stay within their supported bounds.
func TestAgentTabInspectorWidthClamps(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Prompt(conversation.transcript, "Work on feature")
	agentstest.Accept(conversation.transcript, 1)
	h, _ := showAgentConversationWith(t, conversation)
	h.app.openAgentTab(h.app.project(), conversation)

	in := &conversation.inspector
	in.width = 900
	in.bodyWidth = 960
	in.split.Pos = 800
	in.adopt()
	if in.width < agentInspectorMinWidth || in.width > agentInspectorMaxWidth {
		t.Fatalf("inspector width = %v, out of [%v, %v]", in.width, agentInspectorMinWidth, agentInspectorMaxWidth)
	}
}

// Floating session overview renders singular reviewValueOne for 1 changed file and reviewValue
// for 2+ changed files (#2953).
func TestAgentOverviewReviewCountSingularAndPlural(t *testing.T) {
	for _, tc := range []struct {
		name     string
		langCode string
		files    int
		want     string
		forbid   string
	}{
		{name: "en-one", langCode: "en", files: 1, want: "1 file ›", forbid: "1 files ›"},
		{name: "en-two", langCode: "en", files: 2, want: "2 files ›"},
		{name: "zh-one", langCode: "zh-Hans", files: 1, want: "1 文件 ›"},
		{name: "zh-two", langCode: "zh-Hans", files: 2, want: "2 文件 ›"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, windowOptions{core: &agentstest.Core{}, language: tc.langCode})
			root := t.TempDir()
			h.open(root)
			if err := h.driver.Resize(1440, 900); err != nil {
				t.Fatal(err)
			}
			agent := agents.CatalogAgent{
				PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample",
				Forms: []string{"conversation"}, MayRun: true,
			}
			conversation := liveConversation("agent-1")
			conversation.agent = agent
			conversation.transcript = agents.NewTranscript("agent-1", agent.PluginID, agent.AgentID)
			agentstest.Prompt(conversation.transcript, "Fix issue")
			agentstest.Accept(conversation.transcript, 1)
			for i := range tc.files {
				path := filepath.Join(root, "file"+string(rune('a'+i))+".go")
				agentstest.Event(conversation.transcript, agents.Event{
					Kind: "toolCall", Turn: 1, ToolCallID: "edit-" + string(rune('a'+i)), ToolKind: "edit", Status: "completed",
					Locations: []agents.ToolLocation{{Path: path}},
				})
			}
			agentstest.Event(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})

			v := &h.app.agentsView
			v.catalog = []agents.CatalogAgent{agent}
			v.configured = true
			v.conversations = []*Conversation{conversation}
			h.app.openAgentTab(h.app.project(), conversation)
			h.window.treeOpen = false
			h.window.setToolOpen(false)
			conversation.inspector.open = false
			h.redraw()
			h.redraw()
			h.settleChain()

			var painted []string
			for _, text := range h.driver.Snapshot().Texts {
				painted = append(painted, text.Value)
			}
			if !slices.Contains(painted, tc.want) {
				t.Fatalf("missing expected overview value %q; painted=%q", tc.want, strings.Join(painted, " | "))
			}
			if tc.forbid != "" && slices.Contains(painted, tc.forbid) {
				t.Fatalf("unexpected plural overview value %q rendered for 1 file", tc.forbid)
			}
		})
	}
}

// The plan and changes belong to the surface they are toggled on: showing them for the
// conversation in an editor tab leaves the tool window's conversation as it was, and the other
// way round.
func TestAgentInspectorTogglesPerSurface(t *testing.T) {
	sidebar := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, sidebar)
	if err := h.driver.Resize(1440, 900); err != nil {
		t.Fatal(err)
	}
	tab := liveConversation("agent-2")
	tab.agent = sidebar.agent
	p := h.app.project()
	h.app.agentsView.conversations = append(h.app.agentsView.conversations, tab)
	h.app.openAgentTab(p, tab)
	h.redraw()
	h.settle()
	if h.app.SidebarConversation() != sidebar || tab.tab == 0 {
		t.Fatalf("setup: sidebar=%v tab=%d", h.app.SidebarConversation(), tab.tab)
	}

	// Each surface's header has its own toggle; the open panel's own hit is taller.
	title := i18n.Shared(h.window.lang, "desktop.agents.inspector.title")
	var toggles []gfx.Point
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == title && !hit.IsLabel && hit.Bounds.Height <= agentHeaderButtonSize {
			toggles = append(toggles, center(hit.Bounds))
		}
	}
	if len(toggles) != 2 {
		t.Fatalf("inspector toggles = %d, want one in the tool window and one in the tab", len(toggles))
	}
	open := func() (bool, bool) {
		return h.app.agentInspectorOf(sidebar).open, h.app.agentInspectorOf(tab).open
	}

	h.click(toggles[0])
	h.settle()
	first, second := open()
	if first == second {
		t.Fatalf("one toggle opened sidebar=%v tab=%v, want only its own surface", first, second)
	}
	h.click(toggles[1])
	h.settle()
	if first, second = open(); !first || !second {
		t.Fatalf("after both toggles: sidebar=%v tab=%v, want both open", first, second)
	}
	h.click(toggles[0])
	h.settle()
	if first, second = open(); first == second {
		t.Fatalf("closing one surface's inspector: sidebar=%v tab=%v, want the other still open", first, second)
	}
}

func TestAgentHistoryTogglesPerSurface(t *testing.T) {
	sidebar := sampleAgentConversation()
	sidebar.agent.ReadsSessions, sidebar.agent.MayReadSessions = true, true
	h, fake := showAgentConversationWith(t, sidebar)
	fake.AnswerAll(agentstest.ResumeAnswers())
	if err := h.driver.Resize(1440, 900); err != nil {
		t.Fatal(err)
	}
	tab := liveConversation("agent-2")
	tab.agent = sidebar.agent
	p := h.app.project()
	h.app.agentsView.conversations = append(h.app.agentsView.conversations, tab)
	h.app.openAgentTab(p, tab)
	h.redraw()
	h.settle()

	// Each surface's header has its own History button; the History list shares its label.
	label := i18n.Shared(h.window.lang, "desktop.agents.history")
	toggles := func() []gfx.Point {
		var at []gfx.Point
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == label && !hit.IsLabel && hit.Bounds.Height <= agentHeaderButtonSize {
				at = append(at, center(hit.Bounds))
			}
		}
		if len(at) != 2 {
			t.Fatalf("history toggles = %d, want one in the tool window and one in the tab", len(at))
		}
		return at
	}
	open := func() (bool, bool) { return h.app.agentsView.tab == agentsTabHistory, tab.historyOpen }

	h.click(toggles()[0])
	h.settle()
	first, second := open()
	if first == second {
		t.Fatalf("one toggle opened History sidebar=%v tab=%v, want only its own surface", first, second)
	}
	h.click(toggles()[1])
	h.settle()
	if first, second = open(); !first || !second {
		t.Fatalf("after both toggles: sidebar=%v tab=%v, want both on History", first, second)
	}
	h.settleUntil("both history lists", func() bool {
		return tab.historyPanel != nil && len(tab.historyPanel.sessions) == 1 && len(h.app.agentsView.history.sessions) == 1
	})
	var fields []gfx.Point
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == i18n.Shared(h.window.lang, "desktop.agents.history.search") && !hit.IsLabel {
			fields = append(fields, center(hit.Bounds))
		}
	}
	if len(fields) != 2 {
		t.Fatalf("history search fields = %d, want 2", len(fields))
	}
	for i, text := range []string{"first", "second"} {
		h.click(fields[i])
		if err := h.driver.Type(text); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	side := &h.app.agentsView.history
	if side.query == tab.historyPanel.query || side.query == "" || tab.historyPanel.query == "" {
		t.Fatalf("history queries sidebar=%q tab=%q", side.query, tab.historyPanel.query)
	}
	// A sidebar reader must survive opening and leaving a separate editor reader.
	h.app.openRecordedSession(p, side.sessions[0])
	reader := side.record
	h.settleUntil("sidebar reader", func() bool { return reader.read })
	h.click(center(h.shownText("Earlier work")))
	h.settleUntil("independent editor reader", func() bool {
		c := h.app.TabConversation(h.window.shown.agent)
		return c != nil && c.isDormantHistory() && c.history != reader && c.history.read
	})
	if side.record != reader || !tab.historyOpen {
		t.Fatal("opening the editor record replaced the sidebar reader or its source list")
	}
	h.app.openAgentTab(p, tab)
	h.redraw()
	h.settle()
	h.click(toggles()[0])
	h.settle()
	if first, second = open(); first == second {
		t.Fatalf("closing one surface's History: sidebar=%v tab=%v, want the other still on History", first, second)
	}

	// Moving the conversation back to the tool window leaves no History behind for it.
	tab.historyOpen = true
	h.app.dockAgentTab(p, tab)
	if tab.historyOpen {
		t.Fatal("docking a tab kept its History open")
	}
}
