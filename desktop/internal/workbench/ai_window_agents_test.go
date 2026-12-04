package workbench

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// aiWindowToolAgent is an agent that runs in a terminal and declares how its CLI updates.
var aiWindowToolAgent = agents.CatalogAgent{
	PluginID: "dev.lithe.test.agent", AgentID: "tool", DisplayName: "Tool", Tool: "tool", MayRun: true,
	Forms: []string{"terminal"}, TerminalArguments: []string{"--tui"}, Update: &agents.Update{Arguments: []string{"update"}},
}

// configureToolAgent gives tab a catalog of the tool agent only, as the plugin reload does.
func configureToolAgent(tab *App) {
	tab.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	tab.applyAgentCatalog(agentCatalogResult{configured: agents.Configured{Agents: []agents.CatalogAgent{aiWindowToolAgent}}})
}

// The Agents page's terminal runs the workbench's own command for the agent, the one the Agent tool
// window's menu runs: it is logged under the same action id. The update is not one of the
// workbench's commands any more, which needs a project tab: the window runs it itself.
func TestAIWindowAgentTerminalRunsTheWorkbenchsOwn(t *testing.T) {
	h, _, logs, alpha, _ := aiWindowHarness(t)
	h.open(alpha)
	configureToolAgent(h.app)
	key := aiWindowToolAgent.Key()

	h.app.openAgentTerminalFromAIWindow(key)
	h.settleTabs()
	if n := logs.actionCount("agents.terminal"); n != 1 {
		t.Fatalf("agents.terminal logged %d times, want once", n)
	}
	if n := logs.actionCount("agents.update"); n != 0 {
		t.Fatalf("agents.update logged %d times, the Agents page must not use the tab's update", n)
	}
}

// The terminal runs in a project's folder: with no project open the window says so and nothing
// runs, and an agent the shown tab's catalog does not list is refused.
func TestAIWindowAgentTerminalNeedsAProjectAndAnAgent(t *testing.T) {
	h, _, logs, alpha, _ := aiWindowHarness(t)
	configureToolAgent(h.app)
	key := aiWindowToolAgent.Key()

	h.app.openAgentTerminalFromAIWindow(key)
	h.settleTabs()
	if h.app.notice != i18n.Shared(h.app.language(), "desktop.agents.noProject") {
		t.Fatalf("notice %q, want the one that says a project is needed", h.app.notice)
	}

	h.open(alpha)
	configureToolAgent(h.app)
	h.app.openAgentTerminalFromAIWindow("dev.lithe.test.agent/unknown")
	h.settleTabs()
	if logs.actionCount("agents.terminal") != 0 {
		t.Fatal("the terminal ran for an agent the catalog does not list, or without a project")
	}
}

// The terminal runs in the tab the user is on, not in the tab that made the window's controller.
func TestAIWindowAgentCommandsRunInTheShownTab(t *testing.T) {
	h, _, logs, alpha, beta := aiWindowHarness(t)
	h.open(alpha)
	h.app.sessions.openTab(beta)
	h.settleTabs()
	shown := h.app.sessions.active
	if shown == h.app {
		t.Fatal("the new tab is not shown")
	}
	// Only the shown tab has the agent: a command that went to the first tab would find none.
	configureToolAgent(shown)
	h.app.openAgentTerminalFromAIWindow(aiWindowToolAgent.Key())
	h.settleTabs()
	if n := logs.actionCount("agents.terminal"); n != 1 {
		t.Fatalf("agents.terminal logged %d times, want the shown tab to run it once", n)
	}
}
