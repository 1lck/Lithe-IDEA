//go:build vivahead && lithevisual

package agentchat

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

type visualLauncherCLI struct {
	states map[string]AgentCLIStatus
}

func (c visualLauncherCLI) AgentCLIStatus(agent agents.CatalogAgent) AgentCLIStatus {
	return c.states[agent.Key()]
}

func (visualLauncherCLI) AutoCheckAgentCLIs()                {}
func (visualLauncherCLI) CheckAllAgentCLIs()                 {}
func (visualLauncherCLI) CheckAgentCLI(agents.CatalogAgent)  {}
func (visualLauncherCLI) UpdateAgentCLI(agents.CatalogAgent) {}

// TestVisualAgentsLauncher captures the new-conversation launcher in the Agents tool window
// across light/dark themes and zh-Hans/en languages with ready, outdated, and unavailable agents.
func TestVisualAgentsLauncher(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	catalog := []agents.CatalogAgent{
		{
			PluginID: "io.github.lithe-idea.claude-code", AgentID: "claude-code",
			DisplayName: "Claude Code", Tool: "claude", MayRun: true,
			Forms: []string{"conversation"}, Modes: []string{"native"},
		},
		{
			PluginID: "io.github.lithe-idea.antigravity", AgentID: "antigravity",
			DisplayName: "Antigravity", Tool: "antigravity", MayRun: true,
			Forms: []string{"conversation"}, Modes: []string{"native"},
		},
		{
			PluginID: "io.github.lithe-idea.codex", AgentID: "codex",
			DisplayName: "Codex", Tool: "codex", MayRun: true,
			Forms: []string{"conversation"}, Modes: []string{"native"},
		},
		{
			PluginID: "io.github.lithe-idea.pi", AgentID: "pi",
			DisplayName: "Pi", Tool: "pi", MayRun: true,
			Forms: []string{"conversation"}, Modes: []string{"native"},
		},
		{
			PluginID: "io.github.lithe-idea.magpie", AgentID: "magpie",
			DisplayName: "Magpie", Tool: "magpie", MayRun: true,
			Forms: []string{"terminal"},
		},
	}
	cli := visualLauncherCLI{states: map[string]AgentCLIStatus{
		catalog[0].Key(): {Managed: true, CanUpdate: true, State: "outdated", Current: "2.1.3", Latest: "2.1.8"},
		catalog[1].Key(): {Managed: true, CanUpdate: true, State: "ready", Current: "0.9.4"},
		catalog[2].Key(): {Managed: true, CanUpdate: true, State: "outdated", Current: "0.42.0", Latest: "0.44.1"},
		catalog[3].Key(): {Managed: true, CanUpdate: true, State: "ready", Current: "0.5.1"},
	}}
	for _, look := range []struct{ theme, language string }{
		{"light", "zh-Hans"}, {"dark", "zh-Hans"}, {"light", "en"}, {"dark", "en"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session := newVisualHarness(t, windowOptions{
				core: &agentstest.Core{}, cli: cli,
				language: look.language, light: look.theme == "light",
				width: 1100, height: 760,
			})
			h.open(t.TempDir())
			h.window.post(func() {
				h.app.SetCatalog(catalog, true)
				h.window.setToolOpen(true)
			})
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "agents-launcher-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
