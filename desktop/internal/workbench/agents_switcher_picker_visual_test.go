//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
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
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language},
				AgentKernel: agents.NewClient(&agentCore{}),
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 900
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.openTree(t, t.TempDir())
			h.settleChain()

			conv := sampleAgentConversation()
			conv.agent.DisplayName = "Sample Agent"
			conv.agent.Tool = "sample-cli"
			conv.firstLine = "Fix the cart total"
			v := &h.app.agentsView
			v.catalog, v.configured = []agents.CatalogAgent{conv.agent}, true
			v.conversations = []*agentConversation{conv}
			h.click(center(h.button(itemAgents)))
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
			newFooter, ok := findPopoverHitBelow(h, i18n.Shared(h.app.language(), "desktop.agents.new"), switcherHit.Bounds.Bottom())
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
