//go:build vivahead && lithevisual

package agentchat

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// TestVisualAgentInteractions captures synthetic collaboration states in both languages and themes.
func TestVisualAgentInteractions(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"dark", "en"}, {"light", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session := newVisualHarness(t, windowOptions{core: &agentstest.Core{}, language: look.language, light: look.theme == "light", width: 1200, height: 900})
			root := t.TempDir()
			attachment := filepath.Join(root, "tests.txt")
			if err := os.WriteFile(attachment, []byte("Test scope\n"), 0600); err != nil {
				t.Fatal(err)
			}
			h.open(root)
			h.settleChain()
			conversation := sampleAgentConversation()
			agentstest.Prompt(conversation.transcript, "Check order totals and rounding")
			agentstest.Accept(conversation.transcript, 1)
			state := agents.InteractionState{ActiveTurn: 1, CanSteer: true, CanQueue: true, CanStop: true, Queue: []agents.QueuedInput{{ID: "input-1", Text: "Then check refund calculations"}}}
			agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: state})
			conversation.prompt = "Also preserve existing comments"
			v := &h.app.agentsView
			v.catalog, v.configured = []agents.CatalogAgent{conversation.agent}, true
			v.conversations = []*Conversation{conversation}
			h.window.setToolOpen(!h.window.toolOpen)
			h.settleChain()
			if err := h.driver.Move(500, 300); err != nil {
				t.Fatal(err)
			}
			shot := func(name string) {
				t.Helper()
				h.redraw()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "agent-interaction-"+name+"-"+look.theme+"-"+look.language+".png")); err != nil {
					t.Fatal(err)
				}
			}
			shot("running")
			state.Questions = []agents.QuestionRequest{{Turn: 1, Request: "q1", Questions: []agents.Question{{ID: "scope", Title: "Scope", Text: "Which files should be checked?", AllowText: true, Options: []agents.QuestionOption{{ID: "one", Label: "Current file"}, {ID: "all", Label: "Workspace"}}}}}}
			agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: state})
			shot("question")
			state.Questions, state.CanSteer, state.CanStop, state.Stopping, state.Paused = nil, false, false, true, true
			agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: state})
			shot("stopping")
			state.ActiveTurn, state.Stopping = 0, false
			agentstest.Event(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: state})
			shot("paused")
			fixtureBatch(v, agents.EventBatch{Next: 2, Events: []agents.SessionEvent{
				{Sequence: 1, Session: "agent-1", Event: agents.Event{Kind: "inputResolved", Content: &agents.QueuedInput{Text: "Only update test files", Attachments: []agents.InputAttachment{{Path: attachment}}}}},
				{Sequence: 2, Session: "agent-1", Event: agents.Event{Kind: "exited", Reason: "exited"}},
			}}, time.Time{})
			shot("exited-draft")
		})
	}
}
