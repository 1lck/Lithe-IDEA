package workbench

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
)

func TestPluginViewAgentDraftAndSingleConfirmedReply(t *testing.T) {
	exercisePluginDraft(t, newHarnessWithOptions, func(*harness, string) {})
}

func exercisePluginDraft(t *testing.T, open func(testing.TB, Options) *harness, shot func(*harness, string)) {
	t.Helper()
	kernel := newWorkbenchPluginViewKernel()
	client := &agentCore{answers: map[string]string{"agents.start": `{"session":"s1"}`, "agents.prompt": `{"turn":8}`}}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		switch call.params["event"] {
		case "open":
			if call.params["agentDrafts"] != true {
				kernel.complete(events, call.operation, json.RawMessage(`{"view":[{"type":"label","text":"No draft support"}]}`))
				return
			}
			kernel.complete(events, call.operation, json.RawMessage(`{"view":[{"type":"button","id":"ask.1","text":"Explain diagnostic","agentDraft":{"thread":"reader","text":"Look at the error."}}]}`))
		case "agentReply":
			kernel.complete(events, call.operation, json.RawMessage(`{"view":[{"type":"label","text":"Reply received"}]}`))
		default:
			kernel.complete(events, call.operation, json.RawMessage(`{}`))
		}
	}
	h, _ := installDeclarativeViewWithAgent(t, kernel, agents.NewClient(client), open)
	a, p := h.app, h.app.project
	lang := a.language()
	cancel := i18n.Shared(lang, "desktop.files.cancel")
	prepare := i18n.Shared(lang, "desktop.agents.handoff.prepare")
	share := i18n.Shared(lang, "desktop.agents.handoff.share")
	allow := i18n.Shared(lang, "desktop.agents.handoff.allow")
	agent := sampleAgentConversation().agent
	agent.PluginID, agent.Tool, agent.Modes = declarativeUIPluginID, "fixture", []string{"native"}
	a.agentsView.catalog = []agents.CatalogAgent{agent}
	// The fake executor has no CLI; inject the transcript below instead of polling it.
	a.agentsView.pumping = true
	a.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "fixture"}, nil
	}
	h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
	h.awaitWithin(5*time.Second, "view or old Core fallback", func() bool { return h.shows("Explain diagnostic") || h.shows("No draft support") })
	opens := kernel.eventsOf("open")
	if len(opens) != 1 || client.count("agents.start") != 0 {
		t.Fatal("view started a session without a click")
	}
	if h.shows("No draft support") {
		if _, present := opens[0].params["agentDrafts"]; present {
			t.Fatal("unsupported Core must omit flag")
		}
		t.Log("linked Core predates draft support: verified detection only")
		return
	}
	shot(h, "source")
	h.sendNamed("Explain diagnostic")
	h.await("draft review", func() bool { return h.shows(prepare) })
	shot(h, "choose")
	h.sendNamed(cancel)
	h.settle()
	if client.count("agents.start") != 0 || len(kernel.eventsOf("click")) != 0 {
		t.Fatal("cancel or local button generated a request")
	}
	h.sendNamed("Explain diagnostic")
	h.await("draft review again", func() bool { return h.shows(prepare) })
	h.sendNamed(prepare)
	h.await("draft in editor", func() bool { return a.selectedAgentTab(p.docs.group) != nil })
	c := a.selectedAgentTab(p.docs.group)
	if c.prompt != "Look at the error." || c.tab == 0 || client.count("agents.prompt") != 0 || client.count("agents.start") != 1 {
		t.Fatalf("draft %q, tab %d, CLI calls %d", c.prompt, c.tab, client.count("agents.prompt"))
	}
	shot(h, "editable")
	c.transcript.CanPrompt = true
	c.prompt = "User edited question"
	a.sendPrompt(p, c, surfaceButton)
	h.await("user sent the edited input", func() bool { return !c.busy })
	if c.handoff == nil || c.handoff.turn != 8 || client.count("agents.prompt") != 1 {
		t.Fatal("send was not bound to the accepted turn")
	}
	c.transcript.Entries = []agents.Entry{
		{Serial: 1, Turn: 8, Kind: agents.EntryUser, Text: "User edited question"},
		{Serial: 2, Turn: 8, Kind: agents.EntryAssistant, Text: "Initial guess"},
		{Serial: 3, Turn: 8, Kind: agents.EntryUser, Supplement: true, Text: "Check the log"},
		{Serial: 4, Turn: 8, Kind: agents.EntryTool, Output: "private tool output"},
		{Serial: 5, Turn: 8, Kind: agents.EntryAssistant, Text: "Public answer"},
	}
	c.transcript.Opening = 1
	fixtureEvent(c.transcript, agents.Event{Kind: "turnEnded", Turn: 8, Reason: "completed"})
	// The projected list first measures variable-height rows. Request the
	// frame using those measurements before finding the footer's hit target.
	h.redraw()
	h.redraw()
	var count int
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == share && !hit.IsLabel && !hit.ID.IsZero() {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("share actions = %d, want precisely one on the final answer", count)
	}
	shot(h, "answer")
	h.sendNamed(share)
	h.await("share confirmation", func() bool { return h.shows(allow) })
	if len(a.prompts.queue) != 1 || a.prompts.queue[0].text != "Public answer" || a.prompts.queue[0].subject != "Look at the error." {
		t.Fatal("consent must show the original draft heading and only the selected answer")
	}
	shot(h, "consent")
	h.sendNamed(cancel)
	h.settle()
	if len(kernel.eventsOf("agentReply")) != 0 {
		t.Fatal("sent before confirmation")
	}
	h.sendNamed(share)
	h.await("share confirmation again", func() bool { return h.shows(allow) })
	h.sendNamed(allow)
	h.await("only the approved reply arrives", func() bool { return h.shows("Reply received") })
	replies := kernel.eventsOf("agentReply")
	if len(replies) != 1 || replies[0].params["value"] != "Public answer" || replies[0].params["node"] != "ask.1" || replies[0].params["instance"] != opens[0].params["instance"] {
		t.Fatalf("reply = %+v", replies)
	}
	if h.shows(share) {
		t.Fatal("offered to share the same reply twice")
	}
}

func TestPluginDraftRevocationDropsQueuedAnswer(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, c)
	a, p := h.app, h.app.project
	var sent []string
	s := pluginview.NewSession(pluginview.Options{
		Go: func(work func()) { work() },
		Call: func(_ context.Context, event, _ json.RawMessage, _ bool) (json.RawMessage, bool, error) {
			var envelope struct{ Event string }
			if err := json.Unmarshal(event, &envelope); err != nil {
				t.Fatal(err)
			}
			sent = append(sent, envelope.Event)
			return nil, false, nil
		},
	})
	v := &pluginViewState{session: s, agentSurface: true}
	v.window.ID, v.window.PluginID = declarativeUIWindowID, declarativeUIPluginID
	s.Open()
	t.Cleanup(s.Close)
	s.Measured(300) // Leave the first result waiting for the next paint.
	key := pluginViewKey(&v.window)
	p.pluginViews = map[string]*pluginViewState{key: v}
	c.handoff = &pluginHandoff{key: key, instance: s.Instance(), thread: "first", node: "draft", turn: 1}
	a.confirmPluginReply(p, c, c.handoff, 1, "queued text")
	yes := 1
	a.answerPrompt(&yes)
	if !c.handoff.shared || len(sent) != 1 || sent[0] != "open" {
		t.Fatal("expected the share to be queued behind open")
	}
	a.applyProjectTrust(p, false)
	a.applyProjectTrust(p, true)
	s.Take()
	s.Take()
	if len(sent) != 2 || sent[1] != "refresh" {
		t.Fatalf("an old reply escaped after revocation: %v", sent)
	}
}

func TestPluginDraftTrustChangeInvalidatesConfirmation(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, c)
	a, p := h.app, h.app.project
	v := &pluginViewState{session: pluginview.NewSession(pluginview.Options{})}
	v.window.ID, v.window.PluginID = declarativeUIWindowID, declarativeUIPluginID
	v.session.Open()
	t.Cleanup(v.session.Close)
	key := pluginViewKey(&v.window)
	p.pluginViews = map[string]*pluginViewState{key: v}
	c.handoff = &pluginHandoff{key: key, instance: v.session.Instance(), thread: "old", node: "first", turn: 1}
	a.confirmPluginReply(p, c, c.handoff, 1, "authorized only in the original project trust state")
	if len(a.prompts.queue) != 1 {
		t.Fatal("missing confirmation")
	}
	a.applyProjectTrust(p, false)
	a.applyProjectTrust(p, true)
	yes := 1
	a.answerPrompt(&yes)
	if c.handoff.shared || c.handoff.view(a, p) != nil {
		t.Fatal("a previous confirmation was revived by trusting the folder again")
	}
}

func TestPluginDraftThreadIsolationAndStaleView(t *testing.T) {
	existing := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, existing)
	a, p := h.app, h.app.project
	v := &pluginViewState{session: pluginview.NewSession(pluginview.Options{})}
	v.window.ID, v.window.PluginID = declarativeUIWindowID, declarativeUIPluginID
	v.session.Open()
	t.Cleanup(v.session.Close)
	key := pluginViewKey(&v.window)
	p.pluginViews = map[string]*pluginViewState{key: v}
	existing.handoff = &pluginHandoff{key: key, instance: v.session.Instance(), thread: "one", node: "first", turn: 1}
	original := existing.handoff
	if original.canShare(a, p, existing, 2, "wrong turn") {
		t.Fatal("accepted another turn")
	}
	other := *original
	other.thread = "two"
	if other.conversation(a) != nil {
		t.Fatal("cross-thread conversation reuse")
	}
	v.starting = map[string]bool{"one": true}
	a.offerPluginDraft(p, v, "concurrent", pluginview.AgentDraft{Thread: "one", Text: "second start"})
	if len(a.prompts.queue) != 0 {
		t.Fatal("offered another destination while launching")
	}
	delete(v.starting, "one")
	existing.prompt = "unsent"
	a.offerPluginDraft(p, v, "second", pluginview.AgentDraft{Thread: "one", Text: "replacement"})
	yes := 1
	a.answerPrompt(&yes)
	if existing.prompt != "unsent" || existing.handoff != original {
		t.Fatal("overwrote a draft")
	}
	existing.prompt = ""
	a.offerPluginDraft(p, v, "second", pluginview.AgentDraft{Thread: "one", Text: "replacement"})
	a.answerPrompt(&yes)
	if existing.prompt != "replacement" || existing.handoff.node != "second" {
		t.Fatal("did not reuse live thread")
	}
	existing.handoff.turn = 2
	a.confirmPluginReply(p, existing, existing.handoff, 2, "answer")
	if len(a.prompts.queue) != 1 {
		t.Fatal("missing confirmation")
	}
	v.session.Close()
	v.session.Open()
	a.answerPrompt(&yes)
	if existing.handoff.shared || existing.handoff.view(a, p) != nil {
		t.Fatal("shared with a reopened view")
	}
}
