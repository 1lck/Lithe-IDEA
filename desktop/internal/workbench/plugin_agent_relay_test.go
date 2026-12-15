package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
)

func TestPluginViewTrustRefreshesOpenHandoffs(t *testing.T) {
	k := newWorkbenchPluginViewKernel()
	client := &agentCore{}
	k.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		result := `{"view":[{"type":"label","text":"Handoffs off"}]}`
		if call.params["agentDrafts"] == true && call.params["agentRelays"] == true {
			result = `{"view":[{"type":"label","text":"Handoffs on"}]}`
		}
		k.complete(events, call.operation, json.RawMessage(result))
	}
	h, _ := installDeclarativeViewWithAgent(t, k, agents.NewClient(client), newHarnessWithOptions, "documents.read")
	a, p := h.app, h.app.project
	a.applyProjectTrust(p, false)
	h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
	h.await("safe view", func() bool { return h.shows("Handoffs off") })
	opens := k.eventsOf("open")
	if len(opens) != 1 || opens[0].params["agentDrafts"] != nil || opens[0].params["agentRelays"] != nil || opens[0].params["agentPicker"] != nil {
		t.Fatal("safe mode advertised an agent capability")
	}
	v := p.pluginViews[declarativeUIPluginID+"\x00"+declarativeUIWindowID]
	if v == nil || v.host.OfferDraft != nil || v.host.OfferRelay != nil {
		t.Fatal("safe view allowed a local handoff action")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	support, err := k.CheckPluginView(ctx, v.window.Manifest, core.PluginViewSurface{ToolWindowID: v.window.ID})
	if err != nil {
		t.Fatal(err)
	}
	for i, trusted := range []bool{true, false, true} {
		a.applyProjectTrust(p, trusted)
		a.applyProjectTrust(p, trusted) // Re-reading the same decision needs no second refresh.
		h.settleChain()
		calls := k.eventsOf("refresh")
		if len(calls) != i+1 || calls[i].params["instance"] != opens[0].params["instance"] {
			t.Fatalf("trusted=%t: got %d refreshes, want %d on the original view", trusted, len(calls), i+1)
		}
		params := calls[i].params
		if (params["agentDrafts"] == true) != (trusted && support.AgentDrafts) ||
			(params["agentPicker"] == true) != (trusted && support.AgentPicker) ||
			(params["agentRelays"] == true) != (trusted && support.AgentRelays) ||
			(params["agentWorkspaceRelays"] == true) != (trusted && support.AgentWorkspaceRelays && support.AgentRelays) ||
			h.shows("Handoffs on") != (trusted && support.AgentDrafts && support.AgentRelays) {
			t.Fatalf("stale capabilities after trust changed to %t: %v", trusted, params)
		}
		if (v.host.OfferDraft != nil) != trusted || (v.host.OfferRelay != nil) != trusted {
			t.Fatal("local actions did not follow trust")
		}
	}
	if len(k.eventsOf("open")) != 1 || len(k.eventsOf("close")) != 0 || client.count("agents.start") != 0 {
		t.Fatal("a trust change reopened the view or launched an agent")
	}
}

func TestRelayStopsRequestsAlreadyInFlight(t *testing.T) {
	parent, end := context.WithCancel(context.Background())
	defer end()
	grant, revoke := context.WithCancel(context.Background())
	defer revoke()
	call, finish := scopedAgentCall(parent, grant)
	defer finish()
	if call.Err() != nil {
		t.Fatal("active grant was rejected")
	}
	revoke()
	bound := time.NewTimer(3 * time.Second)
	defer bound.Stop()
	select {
	case <-call.Done():
	case <-bound.C:
		t.Fatal("request lived past revocation")
	}
	if parent.Err() != nil {
		t.Fatal("stopping one grant cancelled unrelated work")
	}
	queued, release := scopedAgentCall(parent, grant)
	defer release()
	if !errors.Is(queued.Err(), context.Canceled) {
		t.Fatal("operation began after stop")
	}
}

func TestRelayFinalRequiresExactUserAndFinalAssistantRows(t *testing.T) {
	current := agents.NewTranscript("fresh", "sample", "test")
	current.Entries = []agents.Entry{
		{Kind: agents.EntryUser, Turn: 7, Text: "request"},
		{Kind: agents.EntryAssistant, Turn: 7, Text: "work in progress"},
		{Kind: agents.EntryTool, Turn: 7, Output: "tool output"},
		{Kind: agents.EntryThought, Turn: 7, Text: "private"},
		{Kind: agents.EntryAssistant, Turn: 7, Text: "final"},
		{Kind: agents.EntryAssistant, Turn: 8, Text: "unrelated"},
	}
	if answer, ok := relayFinal(current, 7, "request"); !ok || answer != "final" {
		t.Fatalf("wrong answer %q", answer)
	}
	for name, mutate := range map[string]func(*agents.Transcript){
		"no answer":        func(x *agents.Transcript) { x.Entries = x.Entries[0:1] },
		"still working":    func(x *agents.Transcript) { x.ActiveTurn = 7 },
		"lost event":       func(x *agents.Transcript) { x.Missed = true },
		"different prompt": func(x *agents.Transcript) { x.Entries[0].Text = "other" },
		"attachment":       func(x *agents.Transcript) { x.Entries[0].Attachments = []string{"note"} },
		"supplement":       func(x *agents.Transcript) { x.Entries[0].Supplement = true },
		"history":          func(x *agents.Transcript) { x.Entries[4].Recorded = true },
		"failure": func(x *agents.Transcript) {
			x.Entries[2] = agents.Entry{Kind: agents.EntryNotice, Turn: 7, Level: "error"}
		},
		"extra input": func(x *agents.Transcript) { x.Entries[3] = x.Entries[0] },
	} {
		copy := *current
		copy.Entries = slices.Clone(current.Entries)
		mutate(&copy)
		if _, ok := relayFinal(&copy, 7, "request"); ok {
			t.Errorf("authorized %s", name)
		}
	}
}

func TestRelayWorkspaceScopeIsExplicitAndImmutable(t *testing.T) {
	v := &pluginViewState{}
	v.relayCapable.Store(true)
	free := pluginview.AgentRelay{Scope: "workspace", Run: "r1", Text: "Do this", Step: 1}
	if v.allowsRelay(free) {
		t.Fatal("legacy host granted an unadvertised scope")
	}
	v.workspaceRelayCapable.Store(true)
	if !v.allowsRelay(free) || v.allowsRelay(pluginview.AgentRelay{}) {
		t.Fatal("missing document was treated as explicit consent")
	}
	next := free
	next.Step++
	run := &agentRelayRun{step: free, node: "one"}
	if !run.acceptsNext("two", next) {
		t.Fatal("rejected workspace review")
	}
	next.DocumentID = "d1"
	if v.allowsRelay(next) || run.acceptsNext("two", next) {
		t.Fatal("added a document during workspace run")
	}
	next.Scope = ""
	if run.acceptsNext("two", next) {
		t.Fatal("changed scope")
	}
	run.step.DocumentID = "d1"
	run.step.Scope = ""
	next.DocumentID = ""
	next.Scope = "workspace"
	if run.acceptsNext("two", next) {
		t.Fatal("widened a file grant")
	}
}

func TestRelayBindsRunStepDocumentAndTurn(t *testing.T) {
	s := pluginview.AgentRelay{Run: "grant", Step: 5, DocumentID: "d7", Version: 4, Text: "ask"}
	r := &agentRelayRun{view: &pluginViewState{}, node: "n5", step: s, phase: relayAnswer}
	r.view.relay = r
	next := s
	next.Step = 6
	next.Version++
	if !r.acceptsNext("n6", next) {
		t.Fatal("rejected valid progression")
	}
	for _, bad := range []pluginview.AgentRelay{
		s, {Run: "other", Step: 6, DocumentID: "d7", Version: 5, Text: "x"},
		{Run: "grant", Step: 6, DocumentID: "d6", Version: 5, Text: "x"},
		{Run: "grant", Step: 6, DocumentID: "d7", Version: 3, Text: "x"},
	} {
		if r.acceptsNext("n6", bad) {
			t.Fatal("accepted stale or redirected proposal")
		}
	}
	r.usedNodes[0] = "n1"
	if r.acceptsNext("n1", next) {
		t.Fatal("accepted a node reused after intervening steps")
	}
	if r.acceptsNext("n5", next) {
		t.Fatal("accepted reused node")
	}
	r.step = next
	next.Step = 7
	if r.acceptsNext("n7", next) {
		t.Fatal("exceeded six sends")
	}
	c := liveConversation("pair")
	r.sessions[1] = c
	r.observe(c, agents.SessionEvent{Event: agents.Event{Kind: "turnEnded", Turn: 9, Reason: "completed"}})
	if r.turn != 0 || r.ended != 9 {
		t.Fatal("an event cannot acknowledge input")
	}
	r.sent(c, 9, nil)
	if r.turn != 9 || !r.completed {
		t.Fatal("lost an early completion")
	}
	r.observe(c, agents.SessionEvent{Event: agents.Event{Kind: "turnEnded", Turn: 9, Reason: "completed"}})
	if r.phase != relayRejected {
		t.Fatal("replayed completion")
	}
	r.phase = relayAnswer
	r.sent(c, 0, errors.New("dropped"))
	if r.phase != relayRejected {
		t.Fatal("a failed send would reach the peer")
	}
}

// The fixture responds only to native relay events. No artificial UI interaction
// is allowed between approval and the first actual prompt request.
func TestPluginRelayGrantAndRevocation(t *testing.T) {
	for _, scenario := range []string{"stop", "close", "failed", "expiry", "finish", "wrongRun", "dirty", "untrust", "workspace"} {
		t.Run(scenario, func(t *testing.T) {
			k := newWorkbenchPluginViewKernel()
			f := &agentCore{answers: map[string]string{"agents.start": "{\"session\":\"fresh1\"}", "agents.prompt": "{\"turn\":4}"}}
			var first pluginview.AgentRelay
			k.handler = func(call recordedViewCall, events chan core.BackendEvent) {
				event := call.params["event"]
				var result any
				switch event {
				case "open", relayStart:
					if call.params["agentRelays"] != true || (scenario == "workspace" && call.params["agentWorkspaceRelays"] != true) {
						result = map[string]any{"view": []any{map[string]any{"type": "label", "text": "No paired sessions"}}}
					} else {
						result = relayTestButton("n1", first, event == "open")
					}
				case relayReply:
					if scenario == "wrongRun" {
						next := first
						next.Step = 2
						next.Run = "wrong"
						result = relayTestButton("n2", next, false)
					} else {
						result = map[string]any{"view": []any{map[string]any{"type": "label", "text": "Result recorded"}}}
					}
				case relayStop:
					result = map[string]any{"view": []any{map[string]any{"type": "label", "text": "Exchange revoked"}}}
				default:
					result = map[string]any{}
				}
				raw, _ := json.Marshal(result)
				k.complete(events, call.operation, raw)
			}
			h, _ := installDeclarativeViewWithAgent(t, k, agents.NewClient(f), newHarnessWithOptions, "documents.read")
			a := h.app
			var d *document
			first = pluginview.AgentRelay{Run: "grant", Step: 1, Text: "Check this diagnostic."}
			if scenario == "workspace" {
				first.Scope = "workspace"
			} else {
				d = openAgentContextFile(t, h, "module.txt", "sample")
				first.DocumentID, first.Version = documentPublicID(d), d.view.Revision()
			}
			agent := sampleAgentConversation().agent
			agent.PluginID, agent.Tool, agent.Modes = declarativeUIPluginID, "fixture", []string{"native"}
			a.agentsView.catalog = []agents.CatalogAgent{agent}
			a.agentsView.pumping = true
			a.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
				return core.ToolchainSelection{Executable: "fixture"}, nil
			}
			h.chromeAction(core.SetChromeOpen(declarativeUIItemID, true))
			h.await("capability-gated relay", func() bool { return h.shows("Pair agents") || h.shows("No paired sessions") })
			if h.shows("No paired sessions") {
				if f.count("agents.start") != 0 {
					t.Fatal("legacy host launched session")
				}
				t.Log("older Core: relay disabled")
				return
			}
			label := i18n.Shared(a.language(), "desktop.agents.relay.start")
			open := func() {
				t.Helper()
				h.sendNamed("Pair agents")
				h.await("native grant", func() bool { return h.shows(label) })
			}
			open()
			h.sendNamed(i18n.Shared(a.language(), "desktop.files.cancel"))
			h.settle()
			if len(k.eventsOf(relayStart)) != 0 || f.count("agents.start") != 0 || f.count("agents.prompt") != 0 {
				t.Fatal("a cancelled grant launched a session")
			}
			open()
			h.sendNamed(label)
			h.await("authorized session starts without another click", func() bool { return a.selectedAgentTab(a.project.docs.group) != nil })
			c := a.selectedAgentTab(a.project.docs.group)
			run := c.relay
			if run == nil || len(k.eventsOf(relayStart)) != 1 {
				t.Fatal("missing grant")
			}
			a.post(func(*App) { c.transcript.CanPrompt = true })
			h.await("automatic prompt", func() bool { return run.turn == 4 })
			if f.count("agents.prompt") != 1 || c.canInput("send") {
				t.Fatal("first request was not exclusive")
			}
			switch scenario {
			case "untrust":
				a.applyProjectTrust(a.project, false)
				if run.ctx.Err() == nil {
					t.Fatal("revoking trust left the active grant alive")
				}
			case "close":
				h.chromeAction(core.SetChromeOpen(declarativeUIItemID, false))
			case "stop":
				h.sendNamed(i18n.Shared(a.language(), "desktop.agents.relay.stop"))
			case "expiry":
				run.cancel()
				a.invalidator.Invalidate()
			case "dirty":
				if !d.view.ApplyTextChange(editorview.PrepareTextChange(d.view.TextSnapshot(), "my unsaved text", 0)) {
					t.Fatal("edit")
				}
				a.invalidator.Invalidate()
			default:
				reason := "completed"
				if scenario == "failed" {
					reason = "cancelled"
				}
				a.post(func(a *App) {
					tr := c.transcript
					rows := []agents.Entry{{Serial: 1, Turn: 4, Kind: agents.EntryUser, Text: first.Text}, {Serial: 2, Turn: 4, Kind: agents.EntryTool, Output: "not shared"}, {Serial: 3, Turn: 4, Kind: agents.EntryAssistant, Text: "only the final answer"}}
					raw, _ := json.Marshal(map[string]any{"pages": []any{map[string]any{"reset": true, "revision": 3, "rows": rows, "header": map[string]any{"canPrompt": true}}}})
					var projection agents.ProjectionBatch
					if err := json.Unmarshal(raw, &projection); err != nil {
						t.Fatal(err)
					}
					applyAgentBatch(&a.agentsView, agents.EventBatch{Next: 4, Events: []agents.SessionEvent{{Sequence: 4, Session: tr.Session, Event: agents.Event{Kind: "turnEnded", Turn: 4, Reason: reason}}}, Projections: map[string]agents.ProjectionBatch{tr.Session: projection}}, a.now())
				})
			}
			h.await("paired run ended", func() bool { return a.agentsView.activeRelay == nil })
			h.settle()
			if scenario != "finish" && scenario != "close" && scenario != "workspace" {
				h.await("revocation delivered", func() bool { return len(k.eventsOf(relayStop)) == 1 })
				stop := k.eventsOf(relayStop)[0].params
				if stop["agentRelays"] != true || stop["node"] != first.Run || stop["value"] != nil {
					t.Fatalf("the SDK cannot process this cancellation: %v", stop)
				}
				if scenario == "untrust" {
					h.await("refresh after revocation", func() bool { return len(k.eventsOf("refresh")) > 0 })
					if refresh := k.eventsOf("refresh")[0].params; refresh["agentRelays"] != nil || refresh["agentDrafts"] != nil {
						t.Fatal("revocation enabled new requests")
					}
				}
			}
			if scenario == "dirty" && documentText(d) != "my unsaved text" {
				t.Error("discarded user edit")
			}
			if run.ctx.Err() == nil || f.count("agents.close") != 1 || f.count("agents.start") != 1 || f.count("agents.prompt") != 1 {
				t.Fatalf("leaked or repeated session starts=%d prompts=%d closes=%d", f.count("agents.start"), f.count("agents.prompt"), f.count("agents.close"))
			}
			run.advance()
			run.sent(c, 4, nil)
			replies := k.eventsOf(relayReply)
			if scenario == "finish" || scenario == "wrongRun" || scenario == "workspace" {
				if len(replies) != 1 || replies[0].params["value"] != "only the final answer" || replies[0].params["node"] != "n1" {
					t.Fatal("wrong reply envelope")
				}
			} else if len(replies) != 0 {
				t.Fatal("revoked run delivered an answer")
			}
		})
	}
}

func relayTestButton(id string, p pluginview.AgentRelay, enabled bool) any {
	var proposal any = p
	if p.Scope == "workspace" {
		proposal = map[string]any{"scope": p.Scope, "run": p.Run, "step": p.Step, "text": p.Text}
	}
	return map[string]any{"view": []any{map[string]any{"type": "button", "id": id, "text": "Pair agents", "enabled": enabled, "agentRelay": proposal}}}
}
