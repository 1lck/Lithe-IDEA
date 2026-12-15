package workbench

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/gfx"
)

func TestPluginPickerSeparatesProjectsAndRecipients(t *testing.T) {
	first := sampleAgentConversation().agent
	first.Modes = []string{"native"}
	second := first
	second.AgentID = "second"
	blocked := first
	blocked.MayRun, blocked.AgentID = false, "disabled"
	pair := pluginAgentPair{scope: "one"}
	var lang i18n.Language
	pair.update(lang, []agents.CatalogAgent{blocked, first, second}, 1)
	if len(pair.keys) != 2 || pair.selected != [2]string{first.Key(), second.Key()} || pair.labels[first.Key()] == pair.labels[second.Key()] {
		t.Fatal("unavailable provider or ambiguous choice")
	}
	if providerLabel(lang, first) == providerLabel(lang, second) {
		t.Fatal("the consent dialog cannot distinguish two agents with the same name in one plugin")
	}
	handles := pair.handles
	pair.assign([2]string{second.Key(), first.Key()})
	if pair.handles != [2]string{handles[1], handles[0]} {
		t.Fatal("the private recipient moved to a different provider")
	}
	pair.update(lang, []agents.CatalogAgent{first}, 2)
	if pair.selected[0] != second.Key() || pair.labels[second.Key()] != "" {
		t.Fatal("missing provider was silently replaced")
	}
	pair.assign([2]string{first.Key(), first.Key()})
	if pair.handles[0] == pair.handles[1] || pair.handles[0] != handles[0] {
		t.Fatal("two seats must not alias one private thread")
	}
	other := pluginAgentPair{scope: "two"}
	other.assign(pair.selected)
	for i, key := range pair.handles {
		if key == other.handles[i] || len(key) != 24 || strings.Contains(key, first.AgentID) {
			t.Fatal("recipient is not an opaque scoped handle")
		}
	}
}

func TestPluginPickerPreviewIsBoundToTheSelectedProvider(t *testing.T) {
	exercisePluginPicker(t, newHarnessWithOptions, func(*harness, string) {})
}

func exercisePluginPicker(t *testing.T, open func(testing.TB, Options) *harness, shot func(*harness, string)) {
	t.Helper()
	kernel := newWorkbenchPluginViewKernel()
	client := &agentCore{}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		if call.params["agentPicker"] != true {
			kernel.complete(events, call.operation, json.RawMessage(`{"view":[{"type":"label","text":"Picker unavailable"}]}`))
			return
		}
		recipient := map[string]any{"type": "agentTarget", "id": "recipient", "text": "Shared", "value": "room"}
		nodes := []any{
			map[string]any{"type": "agentPair", "id": "participants", "label": "Author", "peerLabel": "Reader"},
			recipient,
		}
		switch call.params["event"] {
		case "change":
			if call.params["node"] == "recipient" {
				recipient["value"] = call.params["value"]
				nodes = append(nodes, map[string]any{"type": "button", "id": "show", "text": "Preview question", "agentPreview": "draft", "width": "fill", "tone": "primary"})
			}
		case "click":
			for _, ev := range kernel.eventsOf("change") {
				if ev.params["node"] != "recipient" {
					continue
				}
				target, ok := ev.params["value"].(string)
				if !ok {
					t.Error("recipient must be a string")
					break
				}
				recipient["value"] = target
				nodes = append(nodes, map[string]any{"type": "section", "style": "footer", "children": []any{
					map[string]any{"type": "button", "id": "review", "text": "Check again", "agentDraft": pluginview.AgentDraft{Thread: "question", Recipient: target, Text: "Explain this diagnostic."}},
				}})
			}
		}
		raw, err := json.Marshal(map[string]any{"view": nodes})
		if err != nil {
			t.Error(err)
			return
		}
		kernel.complete(events, call.operation, raw)
	}
	h, _ := installDeclarativeViewWithAgent(t, kernel, agents.NewClient(client), open)
	a, p := h.app, h.app.project
	first := sampleAgentConversation().agent
	first.Modes, first.DisplayName = []string{"native"}, "Maple"
	second := first
	second.AgentID, second.DisplayName = "other", "Cedar Studio"
	a.agentsView.catalog = []agents.CatalogAgent{first, second}
	a.agentsView.catalogRevision++
	h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
	h.await("participant picker or older Core", func() bool {
		for _, view := range p.pluginViews {
			if err := view.session.Err(); err != nil {
				t.Fatal(err)
			}
		}
		return h.shows("Maple") || h.shows("Picker unavailable")
	})
	if h.shows("Picker unavailable") {
		if len(kernel.eventsOf("change")) != 0 || client.count("agents.start") != 0 {
			t.Fatal("unsupported picker started a session")
		}
		t.Log("linked Core predates the participant picker")
		return
	}
	v := p.pluginViews[declarativeUIPluginID+"\x00"+declarativeUIWindowID]
	if !v.hasPair() || v.pair == nil || len(kernel.eventsOf("change")) != 0 {
		t.Fatal("initial paint leaked a selection")
	}
	a.layout.right = 280
	h.redraw()
	h.redraw()
	shot(h, "picker")
	original := v.pair.handles
	h.sendNamed(i18n.Shared(a.language(), "desktop.agents.picker.swap"))
	h.await("swap without disclosing names", func() bool { return len(kernel.eventsOf("change")) == 1 && !v.session.Busy() })
	changes := kernel.eventsOf("change")
	if changes[0].params["node"] != "participants" || changes[0].params["value"] != original[1]+"."+original[0] {
		t.Fatalf("swap: %v", changes[0].params)
	}
	h.sendNamed(i18n.SharedFormat(a.language(), "desktop.agents.picker.private", map[string]string{"agent": "Maple"}))
	h.await("chosen recipient", func() bool { return h.shows("Preview question") })
	changes = kernel.eventsOf("change")
	if len(changes) != 2 || changes[1].params["value"] != "second."+original[0] {
		t.Fatal("misrouted recipient after swap")
	}
	shot(h, "recipient")
	h.sendNamed("Preview question")
	h.await("a single click opens a native draft review", func() bool { return h.shows(i18n.Shared(a.language(), "desktop.agents.handoff.prepare")) })
	if len(a.prompts.queue) != 1 || !a.prompts.queue[0].fixed || !strings.HasPrefix(a.prompts.queue[0].destinations[0], "Maple") || client.count("agents.start") != 0 {
		t.Fatal("missing recipient lock or session started before consent")
	}
	shot(h, "preview")
	// A provider removed after the preview must not redirect to the other seat.
	a.agentsView.catalog = []agents.CatalogAgent{second}
	a.agentsView.catalogRevision++
	yes := 1
	a.answerPrompt(&yes)
	h.settleChain()
	if client.count("agents.start") != 0 || client.count("agents.prompt") != 0 || len(kernel.eventsOf("agentReply")) != 0 {
		t.Fatal("continued with an unavailable recipient")
	}
}

// Selecting a destination should be the only click required before typing.
// No backend response can claim the keyboard by merely drawing a footer.
func TestPluginPickerFocusesOnlyTheSelectedComposer(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	client := &agentCore{}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		if call.params["agentPicker"] != true {
			kernel.complete(events, call.operation, json.RawMessage(`{"view":[{"type":"label","text":"Picker unavailable"}]}`))
			return
		}
		channel, text := "room", ""
		for _, change := range kernel.eventsOf("change") {
			switch change.params["node"] {
			case "recipient":
				channel = change.params["value"].(string)
			case "body":
				text = change.params["value"].(string)
			}
		}
		footer := []any{map[string]any{"type": "textField", "id": "body", "label": "Question", "value": text, "width": "fill"}}
		if channel != "room" {
			footer = append(footer, map[string]any{"type": "row", "children": []any{map[string]any{
				"type": "button", "id": "preview", "text": "Preview question", "agentPreview": "draft", "tone": "primary",
			}}})
		}
		if call.params["event"] == "click" && call.params["node"] == "preview" {
			footer = []any{map[string]any{"type": "button", "id": "review", "text": "Check again", "agentDraft": pluginview.AgentDraft{
				Thread: "question", Recipient: channel, Text: text,
			}}}
		}
		raw, err := json.Marshal(map[string]any{"view": []any{
			map[string]any{"type": "agentPair", "id": "participants", "label": "Author", "peerLabel": "Reader"},
			map[string]any{"type": "agentTarget", "id": "recipient", "text": "Shared", "value": channel},
			map[string]any{"type": "section", "style": "footer", "children": footer},
		}})
		if err != nil {
			t.Error(err)
			return
		}
		kernel.complete(events, call.operation, raw)
	}
	h, _ := installDeclarativeViewWithAgent(t, kernel, agents.NewClient(client), newHarnessWithOptions)
	a := h.app
	first := sampleAgentConversation().agent
	first.Modes, first.DisplayName = []string{"native"}, "Maple"
	second := first
	second.AgentID, second.DisplayName = "other", "Cedar"
	a.agentsView.catalog = []agents.CatalogAgent{first, second}
	a.agentsView.catalogRevision++
	h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
	h.await("recipient or older Core", func() bool { return h.shows("Shared") || h.shows("Picker unavailable") })
	if h.shows("Picker unavailable") {
		t.Skip("linked Core predates the participant picker")
	}
	v := a.project.pluginViews[declarativeUIPluginID+"\x00"+declarativeUIWindowID]
	input := func() bool { return h.driver.Snapshot().Focused == h.pageHit("Question").ID }
	if input() {
		t.Fatal("opening a tool window took keyboard focus")
	}
	name := i18n.SharedFormat(a.language(), "desktop.agents.picker.private", map[string]string{"agent": "Maple"})
	h.sendNamed(name)
	h.await("selected recipient", func() bool { return h.shows("Preview question") && !v.session.Busy() })
	h.settleChain()
	if !input() {
		t.Fatal("the recipient tab kept focus instead of the message field")
	}
	if err := h.driver.Compose("ce"); err != nil {
		t.Fatal(err)
	}
	if len(kernel.eventsOf("click")) != 0 || len(a.prompts.queue) != 0 {
		t.Fatal("composition opened a preview")
	}
	if err := h.driver.Type("测试 A"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.await("keyboard draft preview", func() bool { return len(a.prompts.queue) == 1 })
	events := kernel.eventsOf("click")
	if len(events) != 1 || events[0].params["node"] != "preview" || a.prompts.queue[0].text != "测试 A" || !strings.HasPrefix(a.prompts.queue[0].destinations[0], "Maple") {
		t.Fatal("the preview did not use the committed text and selected recipient")
	}
	if client.count("agents.start") != 0 || client.count("agents.prompt") != 0 {
		t.Fatal("Enter sent the private draft")
	}
	h.clickShared("desktop.files.cancel")
}

func TestPluginPickerOpensIndependentAgentTabs(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	client := &agentCore{answers: map[string]string{}}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		if call.params["agentPicker"] != true {
			kernel.complete(events, call.operation, json.RawMessage(`{"view":[{"type":"label","text":"Picker unavailable"}]}`))
			return
		}
		kernel.complete(events, call.operation, json.RawMessage(`{"view":[
			{"type":"agentPair","id":"pair","label":"Author","peerLabel":"Reviewer"},
			{"type":"section","style":"footer","children":[{"type":"textField","id":"body","label":"Discussion","value":"","width":"fill"}]}
		]}`))
	}
	h, _ := installDeclarativeViewWithAgent(t, kernel, agents.NewClient(client), newHarnessWithOptions)
	a, p := h.app, h.app.project
	first := sampleAgentConversation().agent
	first.PluginID, first.Tool, first.Modes, first.DisplayName = declarativeUIPluginID, "fixture", []string{"native"}, "Maple"
	second := first
	second.AgentID, second.DisplayName = "other", "Cedar"
	a.agentsView.catalog = []agents.CatalogAgent{first, second}
	a.agentsView.catalogRevision++
	a.agentsView.pumping = true
	a.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "fixture"}, nil
	}
	h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
	h.await("native participant controls", func() bool { return h.shows("Maple") || h.shows("Picker unavailable") })
	if h.shows("Picker unavailable") {
		t.Skip("linked Core predates the participant picker")
	}
	a.layout.right = 280
	h.redraw()
	h.redraw()
	if client.count("agents.start") != 0 {
		t.Fatal("drawing the participants started an agent")
	}
	sidebar := sampleAgentConversation()
	a.agentsView.conversations = append(a.agentsView.conversations, sidebar)
	a.selectConversation(sidebar)
	a.agentsView.tab = agentsTabHistory
	open := func(agent agents.CatalogAgent, session string) *agentConversation {
		t.Helper()
		client.mu.Lock()
		client.answers["agents.start"] = `{"session":"` + session + `"}`
		client.mu.Unlock()
		before := len(a.agentsView.conversations)
		h.sendNamed("New " + agent.DisplayName + " chat")
		h.await("fresh conversation tab", func() bool {
			return len(a.agentsView.conversations) == before+1 && a.selectedAgentTab(p.docs.group) != nil
		})
		c := a.selectedAgentTab(p.docs.group)
		if a.currentConversation() != sidebar || a.agentsView.tab != agentsTabHistory {
			t.Fatal("opening an editor tab changed the sidebar conversation or closed its history")
		}
		if c.agent.Key() != agent.Key() || c.transcript.Session != session || c.handoff != nil || c.prompt != "" || c.resumed || len(c.references) != 0 || len(c.attachments) != 0 || len(a.prompts.queue) != 0 {
			t.Fatal("expected an empty editor tab owned by the chosen agent")
		}
		return c
	}
	h.sendNamed("Discussion")
	if err := h.driver.Type("unpublished note"); err != nil {
		t.Fatal(err)
	}
	original := open(first, "original")
	original.prompt = "keep my edits"
	other := open(second, "other")
	h.sendNamed(i18n.Shared(a.language(), "desktop.agents.picker.swap"))
	h.await("swap", func() bool {
		v := p.pluginViews[declarativeUIPluginID+"\x00"+declarativeUIWindowID]
		return v != nil && !v.session.Busy() && v.pair.selected[0] == second.Key()
	})
	again := open(first, "again")
	if original.tab == 0 || other.tab == 0 || again.tab == original.tab || original.prompt != "keep my edits" || !h.shows("unpublished note") {
		t.Fatal("opening a fresh conversation replaced a tab or discarded the shared input")
	}
	a.agentsView.catalog = []agents.CatalogAgent{first}
	a.agentsView.catalogRevision++
	h.redraw()
	if _, ok := h.findPageHit("New Cedar chat"); ok {
		t.Fatal("a removed participant was still offered")
	}
	if client.count("agents.start") != 3 || client.count("agents.prompt") != 0 || len(kernel.eventsOf("click")) != 0 || len(kernel.eventsOf("agentReply")) != 0 {
		t.Fatal("starting a native tab sent a message, called a plugin action or shared a reply")
	}
	h.chromeAction(core.SetChromeOpen(declarativeUIItemID, false))
	h.settleChain()
	if len(a.agentsView.conversations) != 4 || a.selectedAgentTab(p.docs.group) != again {
		t.Fatal("closing the originating view also closed its independent tabs")
	}
}
