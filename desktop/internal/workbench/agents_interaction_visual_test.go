//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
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
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}, AgentKernel: agents.NewClient(&agentCore{})}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 900
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			root := t.TempDir()
			attachment := filepath.Join(root, "tests.txt")
			if err := os.WriteFile(attachment, []byte("Test scope\n"), 0600); err != nil {
				t.Fatal(err)
			}
			h.openTree(t, root)
			h.settleChain()
			conversation := sampleAgentConversation()
			fixturePrompt(conversation.transcript, "Check order totals and rounding")
			fixtureAccepted(conversation.transcript, 1)
			state := agents.InteractionState{ActiveTurn: 1, CanSteer: true, CanQueue: true, CanStop: true, Queue: []agents.QueuedInput{{ID: "input-1", Text: "Then check refund calculations"}}}
			fixtureEvent(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: state})
			conversation.prompt = "Also preserve existing comments"
			v := &h.app.agentsView
			v.catalog, v.configured = []agents.CatalogAgent{conversation.agent}, true
			v.conversations = []*agentConversation{conversation}
			h.click(center(h.button(itemAgents)))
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
			fixtureEvent(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: state})
			shot("question")
			state.Questions, state.CanSteer, state.CanStop, state.Stopping, state.Paused = nil, false, false, true, true
			fixtureEvent(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: state})
			shot("stopping")
			state.ActiveTurn, state.Stopping = 0, false
			fixtureEvent(conversation.transcript, agents.Event{Kind: "interactionState", InteractionState: state})
			shot("paused")
			fixtureBatch(v, agents.EventBatch{Next: 2, Events: []agents.SessionEvent{
				{Sequence: 1, Session: "agent-1", Event: agents.Event{Kind: "inputResolved", Content: &agents.QueuedInput{Text: "Only update test files", Attachments: []agents.InputAttachment{{Path: attachment}}}}},
				{Sequence: 2, Session: "agent-1", Event: agents.Event{Kind: "exited", Reason: "exited"}},
			}}, time.Time{})
			shot("exited-draft")
		})
	}
}
