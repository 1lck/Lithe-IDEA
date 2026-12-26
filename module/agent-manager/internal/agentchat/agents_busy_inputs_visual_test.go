//go:build vivahead && lithevisual

package agentchat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/gfx"
)

// TestVisualAgentQuestionBusy captures an agent's question with its text field focused and while
// the answer is on its way, across dark/zh-Hans and light/en.
func TestVisualAgentQuestionBusy(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme, func(t *testing.T) {
			kernel := &gatedCore{
				Core:    &agentstest.Core{Answers: map[string]string{"agents.prompt": `{"turn":1}`}},
				command: "agents.respondQuestion", failure: errors.New("question blocked"),
			}
			h, session := newVisualHarness(t, windowOptions{core: kernel, language: look.language, light: look.theme == "light", width: 1280, height: 900})
			h.open(t.TempDir())
			gate := newGate(t)
			kernel.gate.Store(gate)

			conversation := sampleAgentConversation()
			request := agents.QuestionRequest{
				Turn:    1,
				Request: "q1",
				Questions: []agents.Question{{
					ID:        "one",
					Title:     "Scope",
					Text:      "Which scope?",
					AllowText: true,
					Options:   []agents.QuestionOption{{ID: "a", Label: "Current file"}},
				}},
			}
			agentstest.Event(conversation.transcript, agents.Event{
				Kind: "interactionState",
				InteractionState: agents.InteractionState{
					ActiveTurn: 1,
					CanStop:    true,
					Questions:  []agents.QuestionRequest{request},
				},
			})
			v := &h.app.agentsView
			v.catalog = []agents.CatalogAgent{conversation.agent}
			v.configured = true
			v.conversations = []*Conversation{conversation}
			h.window.setToolOpen(true)
			h.settle()

			h.sendClick(center(h.pageHit("Scope").Bounds))
			if err := h.driver.Type("include headless tests"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit("Scope").ID {
				t.Fatalf("agent question idle focused ID = %v, want %v", got, h.pageHit("Scope").ID)
			}
			if err := session.Screenshot(filepath.Join(out, "agent-question-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.app.answerAgentQuestion(h.app.project(), conversation, request, false)
			gate.AwaitStarted(t, "agents.respondQuestion")
			h.paint()
			if conversation.questionAnswering != "q1" {
				t.Fatalf("questionAnswering = %q, want q1", conversation.questionAnswering)
			}
			if err := session.Screenshot(filepath.Join(out, "agent-question-busy-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.gate.Store(nil)
		})
	}
}

// TestVisualAgentResumeReadOnlyComposers captures the prompt field focused and read only while its
// text resumes a session, across dark/zh-Hans and light/en: in the viewer of a recorded session and
// in a conversation whose session ended.
func TestVisualAgentResumeReadOnlyComposers(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run("agent-record-composer-"+look.theme, func(t *testing.T) {
			options, session := onScreen(windowOptions{language: look.language, light: look.theme == "light", width: 1200, height: 760})
			h, kernel, agent := resumeHarness(t, options, errors.New("record resume blocked"))
			record := openRecordViewer(h, agent)
			now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC).UnixMilli()
			recorded := agents.RecordPage{
				Start: 0,
				End:   1024,
				Messages: []agents.RecordedMessage{
					{ID: "u1", Role: "user", Text: "Explain why the retry check returned early.", AtMs: now - 120_000},
					{ID: "a1", Role: "assistant", Text: "The handler exited on the first transient timeout before retrying.", AtMs: now - 60_000},
				},
			}
			projected := agents.NewClient(core.NewClient())
			viewID, err := projected.OpenRecordView(context.Background(), "", h.app.project().Root)
			if err != nil {
				t.Fatal(err)
			}
			defer projected.ReleaseView(context.Background(), viewID)
			recorded, err = projected.InstallRecordPage(context.Background(), viewID, 1, recorded, true, false, 0)
			if err != nil {
				t.Fatal(err)
			}
			h.app.applyRecordPage(record, recorded, true, nil)
			h.window.setToolOpen(true)
			h.settle()

			lang := h.app.language()
			promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
			sendLabel := i18n.Shared(lang, "desktop.agents.send")

			warmGate := newGate(t)
			kernel.gate.Store(warmGate)
			h.sendClick(center(h.pageHit(promptLabel).Bounds))
			warmGate.AwaitStarted(t, "agents.start warm")
			h.paint()
			if err := h.driver.Type("Also check backoff limits"); err != nil {
				t.Fatal(err)
			}
			h.paint()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(promptLabel).ID {
				t.Fatalf("record composer idle focused ID = %v, want %v", got, h.pageHit(promptLabel).ID)
			}
			if err := session().Screenshot(filepath.Join(out, "agent-record-composer-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
				t.Fatal(err)
			}
			h.paint()
			promptHit := h.pageHit(promptLabel)
			if !record.continuing || !promptHit.ReadOnly || promptHit.Disabled || !h.pageHit(sendLabel).Disabled {
				t.Fatalf("record composer continuing state = continuing:%v readOnly:%v disabled:%v sendDisabled:%v",
					record.continuing, promptHit.ReadOnly, promptHit.Disabled, h.pageHit(sendLabel).Disabled)
			}
			if err := session().Screenshot(filepath.Join(out, "agent-record-composer-continuing-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.gate.Store(nil)
			warmGate.Release()
			h.settle()
		})

		t.Run("agent-dormant-composer-"+look.theme, func(t *testing.T) {
			options, session := onScreen(windowOptions{language: look.language, light: look.theme == "light", width: 1200, height: 760})
			h, kernel, agent := resumeHarness(t, options, errors.New("dormant resume blocked"))
			conversation := openDormantConversation(h, agent)
			agentstest.Prompt(conversation.transcript, "Check the existing retry guard.")
			agentstest.Event(conversation.transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1", Text: "The guard skips retries when the session is already closing."})
			h.window.setToolOpen(true)
			h.settle()

			lang := h.app.language()
			promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
			sendLabel := i18n.Shared(lang, "desktop.agents.send")

			h.sendClick(center(h.pageHit(promptLabel).Bounds))
			if err := h.driver.Type("Add a test for the closing guard"); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if got := h.driver.Snapshot().Focused; got != h.pageHit(promptLabel).ID {
				t.Fatalf("dormant composer idle focused ID = %v, want %v", got, h.pageHit(promptLabel).ID)
			}
			if err := session().Screenshot(filepath.Join(out, "agent-dormant-composer-idle-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			startGate := newGate(t)
			kernel.gate.Store(startGate)
			if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
				t.Fatal(err)
			}
			startGate.AwaitStarted(t, "agents.start dormant")
			h.paint()
			promptHit := h.pageHit(promptLabel)
			if !conversation.continuing || !promptHit.ReadOnly || promptHit.Disabled || !h.pageHit(sendLabel).Disabled {
				t.Fatalf("dormant composer continuing state = continuing:%v readOnly:%v disabled:%v sendDisabled:%v",
					conversation.continuing, promptHit.ReadOnly, promptHit.Disabled, h.pageHit(sendLabel).Disabled)
			}
			if err := session().Screenshot(filepath.Join(out, "agent-dormant-composer-continuing-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			kernel.gate.Store(nil)
			startGate.Release()
			h.settle()
		})
	}
}
