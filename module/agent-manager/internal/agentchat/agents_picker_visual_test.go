//go:build vivahead && lithevisual

package agentchat

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// TestVisualAgentPicker captures the prompt card and its picker in an editor tab and in the tool
// window.
func TestVisualAgentPicker(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "zh-Hans"}, {"light", "en"}} {
		for _, place := range []string{"tab", "sidebar"} {
			t.Run(place+"-"+look.theme+"-"+look.language, func(t *testing.T) {
				h, session := newVisualHarness(t, windowOptions{core: &agentstest.Core{}, language: look.language, light: look.theme == "light", width: 1280, height: 800})
				h.open(t.TempDir())
				c := sampleAgentConversation()
				settings := accessSettings("auto")
				settings[0].Options = append(settings[0].Options, agents.ConfigValue{Value: "model-c", Name: "Model C", Description: "Answers fastest"})
				agentstest.Event(c.transcript, agents.Event{Kind: "configOptions", ConfigOptions: settings})
				v := &h.app.agentsView
				v.catalog, v.configured = []agents.CatalogAgent{startableAgent(), otherAgent()}, true
				v.conversations = []*Conversation{c}
				if place == "tab" {
					h.app.openAgentTab(h.app.project(), c)
				} else {
					h.window.setToolOpen(true)
				}
				h.redraw()
				h.settleChain()
				shot := func(scene string) {
					t.Helper()
					h.redraw()
					h.settleChain()
					if err := session.Screenshot(filepath.Join(out, "picker-"+scene+"-"+place+"-"+look.theme+"-"+look.language+".png")); err != nil {
						t.Fatal(err)
					}
				}
				shot("closed")
				h.clickNamed("Model A · Medium · Auto")
				shot("open")
			})
		}
	}
}
