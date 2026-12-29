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

// TestVisualAgentSwitcherAndPickerSingularCounts captures headless screenshots of the
// conversation switcher and new-agent picker when exactly 1 conversation and 1 AI plugin exist,
// across dark/light themes and en/zh-Hans languages (#2957).
func TestVisualAgentSwitcherAndPickerSingularCounts(t *testing.T) {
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
			h, session := newVisualHarness(t, windowOptions{core: &agentstest.Core{}, language: look.language, light: look.theme == "light", width: 1200, height: 900})
			h.open(t.TempDir())
			h.settleChain()

			conv := sampleAgentConversation()
			conv.agent.DisplayName = "Sample Agent"
			conv.agent.Tool = "sample-cli"
			conv.firstLine = "Fix the cart total"
			v := &h.app.agentsView
			v.catalog, v.configured = []agents.CatalogAgent{conv.agent}, true
			v.conversations = []*Conversation{conv}
			h.window.setToolOpen(!h.window.toolOpen)
			h.settleChain()
			h.settleChain()

			// Capture the switcher popover with 1 open conversation.
			switcherHit := h.pageHit("Fix the cart total")
			h.click(center(switcherHit.Bounds))
			h.settleChain()
			if v.menu != agentsMenuSwitch {
				t.Fatalf("menu = %v, want agentsMenuSwitch", v.menu)
			}
			if err := h.driver.Move(20, 20); err != nil {
				t.Fatal(err)
			}
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "switcher-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}

			// Click the switcher footer's New button to open the picker with 1 installed AI plugin.
			newFooter, ok := findPopoverHitBelow(h, i18n.Shared(h.window.lang, "desktop.agents.new"), switcherHit.Bounds.Bottom())
			if !ok {
				t.Fatal("switcher footer New button missing")
			}
			h.click(center(newFooter.Bounds))
			h.settleChain()
			if v.menu != agentsMenuNew {
				t.Fatalf("menu = %v, want agentsMenuNew", v.menu)
			}
			if err := h.driver.Move(20, 20); err != nil {
				t.Fatal(err)
			}
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "picker-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
