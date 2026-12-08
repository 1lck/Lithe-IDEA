package workbench

import (
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/vivaui/viva/gfx"
)

func TestAgentBackgroundAttentionModesAndToastJump(t *testing.T) {
	first := sampleAgentConversation()
	first.title = "First session"
	second := sampleAgentConversation()
	second.transcript.Session = "agent-2"
	second.title = "Background approval"
	h, _ := showAgentConversationWith(t, first)
	h.app.agentsView.conversations = []*agentConversation{first, second}
	h.app.openAgentTab(h.app.project, second)
	// Switch focus back to a file/first tab by docking or opening a second editor tab so second is hidden.
	h.app.openAgentTab(h.app.project, first)
	h.redraw()

	if h.app.agentConversationVisible(second) {
		t.Fatal("second conversation should be hidden behind first editor tab")
	}

	// Default mode is indicators: dot colors show, no toast.
	second.transcript.ActiveTurn = 1
	if dot, ok := h.app.agentTabDotColor(second); !ok || dot != h.app.colors.Accent {
		t.Fatalf("working tab dot = (%v, %v), want Accent", dot, ok)
	}
	if dot, ok := h.app.agentStripeDotColor(false); !ok || dot != h.app.colors.Accent {
		t.Fatalf("closed stripe working dot = (%v, %v), want Accent", dot, ok)
	}

	// Panel-only mode hides workbench dots and emits no toast, while in-panel awareness stays active.
	h.app.setAgentAlertsMode(settingswindow.AgentAlertsPanelOnly)
	if _, ok := h.app.agentTabDotColor(second); ok {
		t.Fatal("panel-only mode must hide editor tab dots")
	}
	if _, ok := h.app.agentStripeDotColor(false); ok {
		t.Fatal("panel-only mode must hide stripe dots")
	}

	// Switch to toast mode and deliver a permission request on the hidden conversation.
	h.app.setAgentAlertsMode(settingswindow.AgentAlertsToast)
	initialNotices := len(h.app.notifications.list)
	permBatch := agents.EventBatch{
		Next: 1,
		Events: []agents.SessionEvent{{
			Sequence: 1,
			Session:  "agent-2",
			Event: agents.Event{
				Kind:       "permissionRequested",
				Permission: "perm-bg-1",
				ToolCallID: "tool-1",
				Title:      "Run tests",
				Options:    []agents.PermissionOption{{ID: "allow", Label: "Allow", OptionKind: "allowOnce"}},
			},
		}},
	}
	deliver := func(batch agents.EventBatch) {
		h.app.applyAgentEvents(h.app.project, fixtureProjections(&h.app.agentsView, batch), nil)
	}
	deliver(permBatch)
	h.redraw()

	if !h.app.agentsHasBackgroundAttention(first) {
		t.Fatal("background attention must be detected for waiting conversation")
	}
	if dot, ok := h.app.agentTabDotColor(second); !ok || dot != h.app.colors.Warning {
		t.Fatalf("waiting tab dot = (%v, %v), want Warning", dot, ok)
	}
	if dot, ok := h.app.agentStripeDotColor(true); !ok || dot != h.app.colors.Warning {
		t.Fatalf("hidden waiting stripe dot = (%v, %v), want Warning", dot, ok)
	}
	if len(h.app.notifications.list) != initialNotices+1 {
		t.Fatalf("notifications = %d, want %d", len(h.app.notifications.list), initialNotices+1)
	}

	// Delivering another batch while the same permission is still pending must not duplicate the toast.
	deliver(agents.EventBatch{
		Next: 2,
		Events: []agents.SessionEvent{{
			Sequence: 2,
			Session:  "agent-2",
			Event:    agents.Event{Kind: "thoughtChunk", Text: "still waiting"},
		}},
	})
	if len(h.app.notifications.list) != initialNotices+1 {
		t.Fatalf("duplicate notification emitted: %d", len(h.app.notifications.list))
	}

	// Invoking the toast's primary action jumps directly to the waiting editor tab.
	alert := h.app.notifications.list[0]
	if alert.act == nil {
		t.Fatal("alert notification missing jump action")
	}
	alert.act(h.app)
	h.redraw()
	if !h.app.agentConversationVisible(second) {
		t.Fatal("clicking the alert jump action must focus the waiting editor tab")
	}
	if _, ok := h.app.agentStripeDotColor(true); ok {
		t.Fatal("stripe warning dot must clear once the waiting conversation is visible")
	}

	// A question arriving on the currently visible conversation must not emit a toast.
	beforeVisible := len(h.app.notifications.list)
	deliver(agents.EventBatch{
		Next: 3,
		Events: []agents.SessionEvent{{
			Sequence: 3,
			Session:  "agent-2",
			Event: agents.Event{
				Kind: "interactionState",
				InteractionState: agents.InteractionState{
					ActiveTurn: 1,
					CanStop:    true,
					Questions:  []agents.QuestionRequest{{Turn: 1, Request: "q-visible", Questions: []agents.Question{{ID: "q1", Title: "Choice", AllowText: true}}}},
				},
			},
		}},
	})
	if len(h.app.notifications.list) != beforeVisible {
		t.Fatal("visible conversation must not emit a background toast")
	}
	// Close the right sidebar so we also verify a hidden sidebar conversation alerts when waiting.
	h.app.dockAgentTab(h.app.project, first)
	h.app.reduceChrome(core.ToggleChrome(itemAgents))
	h.redraw()
	beforeSidebar := len(h.app.notifications.list)
	deliver(agents.EventBatch{
		Next: 4,
		Events: []agents.SessionEvent{{
			Sequence: 4,
			Session:  "agent-1",
			Event: agents.Event{
				Kind: "interactionState",
				InteractionState: agents.InteractionState{
					ActiveTurn: 2,
					CanStop:    true,
					Questions:  []agents.QuestionRequest{{Turn: 2, Request: "q-sidebar", Questions: []agents.Question{{ID: "q1", Title: "Confirm", AllowText: true}}}},
				},
			},
		}},
	})
	if len(h.app.notifications.list) != beforeSidebar+1 {
		t.Fatalf("hidden sidebar question notifications = %d, want %d", len(h.app.notifications.list), beforeSidebar+1)
	}
	h.app.notifications.list[0].act(h.app)
	h.redraw()
	if !h.app.agentConversationVisible(first) {
		t.Fatal("alert jump action must open the Agent sidebar and select the waiting conversation")
	}
}

// During a turn primary+enter puts the draft in the queue, where Send now adds it to the turn;
// an agent with no queue but steering gets the draft in the turn at once.
func TestAgentInteractionPrimaryEnterQueuesBeforeItSteers(t *testing.T) {
	conversation := sampleAgentConversation()
	fixtureEvent(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 3,
			CanSteer:   true,
			CanQueue:   true,
			CanStop:    true,
		},
	})
	conversation.prompt = "then run smoke tests"
	h, kernel := showAgentConversationWith(t, conversation)
	h.click(center(h.pageHit("Prompt").Bounds))
	if err := h.driver.Key(gfx.KeyEnter, agentSendChord.Modifiers); err != nil {
		t.Fatal(err)
	}
	h.settleChain()

	sent := kernel.sent("agents.prompt")
	var payload map[string]any
	if len(sent) != 1 || json.Unmarshal(sent[0], &payload) != nil || payload["mode"] != "queue" {
		t.Fatalf("primary+enter with a queue sent %s, want mode=queue", sent)
	}

	fixtureEvent(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 3,
			CanSteer:   true,
			CanQueue:   false,
			CanStop:    true,
		},
	})
	conversation.prompt = "focus on error handling"
	h.redraw()
	if err := h.driver.Key(gfx.KeyEnter, agentSendChord.Modifiers); err != nil {
		t.Fatal(err)
	}
	h.settleChain()

	sent = kernel.sent("agents.prompt")
	if len(sent) != 2 || json.Unmarshal(sent[1], &payload) != nil || payload["mode"] != "steer" || payload["expectedTurn"] != float64(3) {
		t.Fatalf("primary+enter without a queue sent %s, want mode=steer", sent)
	}
}
