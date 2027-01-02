//go:build vivahead && lithevisual

package agentchat

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// TestVisualAgentSidebarInlineTabs captures headless screenshots of the sidebar inline tab bar
// (multi-tab + active/inactive + attention dot + close button, and the all-sessions popover with
// per-row close buttons) across dark/light themes and en/zh-Hans languages.
func TestVisualAgentSidebarInlineTabs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"dark", "en"},
		{"light", "en"},
		{"dark", "zh-Hans"},
		{"light", "zh-Hans"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session := newVisualHarness(t, windowOptions{
				core: &agentstest.Core{}, language: look.language, light: look.theme == "light",
				width: 1120, height: 820,
			})
			h.open(t.TempDir())
			h.settleChain()

			catalog := syntheticPickerCatalog(2)
			catalog[0].DisplayName = "Claude Code"
			catalog[1].DisplayName = "Codex"

			first := sampleAgentConversation()
			first.agent = catalog[0]
			first.transcript = agents.NewTranscript("vis-1", catalog[0].PluginID, catalog[0].AgentID)
			first.title = "Refactor auth flow"
			if look.language == "zh-Hans" {
				first.title = "重构鉴权流程"
			}
			agentstest.Prompt(first.transcript, first.title)
			agentstest.Accept(first.transcript, 1)
			agentstest.Event(first.transcript, agents.Event{
				Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1",
				Text: "Auth token refresh now uses single-flight locking.",
			})
			agentstest.Event(first.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})

			second := sampleAgentConversation()
			second.agent = catalog[1]
			second.transcript = agents.NewTranscript("vis-2", catalog[1].PluginID, catalog[1].AgentID)
			second.title = "Fix build cache"
			if look.language == "zh-Hans" {
				second.title = "修复构建缓存"
			}
			second.transcript.Interaction = &agents.InteractionState{
				Questions: []agents.QuestionRequest{{
					Request:   "q-1",
					Questions: []agents.Question{{ID: "q", Title: "Apply cache cleanup?"}},
				}},
			}

			third := sampleAgentConversation()
			third.agent = catalog[0]
			third.transcript = agents.NewTranscript("vis-3", catalog[0].PluginID, catalog[0].AgentID)
			third.title = "Review SQL indexes"
			if look.language == "zh-Hans" {
				third.title = "审查数据库索引"
			}

			v := &h.app.agentsView
			v.catalog, v.configured = catalog, true
			v.conversations = []*Conversation{first, second, third}
			v.current = 0
			h.window.setToolOpen(true)
			h.redraw()
			h.redraw()
			h.settleChain()

			if err := h.driver.Move(20, 20); err != nil {
				t.Fatal(err)
			}
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "tabs-narrow-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}

			// Wider sidebar showing multiple inline tabs side by side.
			h.window.toolWidth = 480
			h.redraw()
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "tabs-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}

			// Open the all-sessions popover to verify inline per-row close buttons.
			trigger := h.pageHit(i18n.Shared(h.window.lang, "desktop.agents.sessions"))
			h.click(center(trigger.Bounds))
			h.settleChain()
			if err := h.driver.Move(20, 20); err != nil {
				t.Fatal(err)
			}
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "tabs-popover-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
