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

// TestVisualAgentPicker captures the T3-style unified multi-agent model, effort, speed and
// permissions picker in both an editor tab (wide 3-column) and the sidebar (narrow stacked).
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
				h.window.startPermissions = agents.StartAuto
				c := sampleAgentConversation()
				settings := accessSettings("auto")
				settings[0].Options = append(settings[0].Options,
					agents.ConfigValue{Value: "model-c", Name: "Model C", Description: "Answers fastest"},
					agents.ConfigValue{Value: "model-d", Name: "Model D", Description: "Balanced reasoning"},
				)
				settings = append(settings, agents.ConfigOption{
					ID: "speed", Name: "Speed", Category: "speed", CurrentValue: "standard",
					Options: []agents.ConfigValue{
						{Value: "standard", Name: "Standard"},
						{Value: "fast", Name: "Fast"},
					},
				})
				agentstest.Event(c.transcript, agents.Event{Kind: "configOptions", ConfigOptions: settings})
				v := &h.app.agentsView
				third := otherAgent()
				third.PluginID, third.AgentID, third.DisplayName = "dev.lithe.test.third", "third", "Third Agent"
				v.catalog, v.configured = []agents.CatalogAgent{startableAgent(), otherAgent(), third}, true
				v.conversations = []*Conversation{c}
				seedOtherAgentModels(h)
				h.app.toggleFavoriteModel(otherAgent().Key(), "other-pro")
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
				h.clickNamed("Model A · Medium")
				// Switch to Sample Agent tab (favorites opened by default when a favorite exists).
				h.clickNamed("Sample")
				shot("open")
				// Switch to Other Agent tab in-place inside the same open picker!
				h.clickNamed("Other Agent")
				shot("other-agent")
				// Open the nested T3 Permissions popover from the picker footer.
				h.clickNamed(i18n.SharedFormat(h.window.lang, "desktop.agents.picker.permissionsLabel", map[string]string{"mode": "Auto"}))
				shot("permissions")
			})
		}
	}
}
