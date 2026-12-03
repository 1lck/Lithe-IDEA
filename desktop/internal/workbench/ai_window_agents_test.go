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

// The Agents page's terminal and update run the workbench's own commands for the agent, the ones the
// Agent tool window's menu runs: they are logged under the same action ids, and the update asks
// before it runs.
func TestAIWindowAgentCommandsRunTheWorkbenchsOwn(t *testing.T) {
	h, _, logs, alpha, _ := aiWindowHarness(t)
	h.open(alpha)
	configureToolAgent(h.app)
	key := aiWindowToolAgent.Key()

	h.app.openAgentTerminalFromAIWindow(key)
	h.settleTabs()
	if n := logs.actionCount("agents.terminal"); n != 1 {
		t.Fatalf("agents.terminal logged %d times, want once", n)
	}
	h.app.updateAgentFromAIWindow(key)
	h.settleTabs()
	if n := logs.actionCount("agents.update"); n != 1 {
		t.Fatalf("agents.update logged %d times, want once", n)
	}
	// The update waits for the user's confirmation: nothing ran yet.
	if n := logs.actionCount("agents.update.confirm"); n != 0 {
		t.Fatalf("agents.update.confirm logged %d times before the user confirmed", n)
	}
}

// Both commands run in a project's folder: with no project open the window says so and nothing
// runs, and an agent the shown tab's catalog does not list is refused.
func TestAIWindowAgentCommandsNeedAProjectAndAnAgent(t *testing.T) {
	h, _, logs, alpha, _ := aiWindowHarness(t)
	configureToolAgent(h.app)
	key := aiWindowToolAgent.Key()

	h.app.openAgentTerminalFromAIWindow(key)
	h.settleTabs()
	if h.app.notice != i18n.Shared(h.app.language(), "desktop.agents.noProject") {
		t.Fatalf("notice %q, want the one that says a project is needed", h.app.notice)
	}
	h.app.notice = ""
	h.app.updateAgentFromAIWindow(key)
	h.settleTabs()
	if h.app.notice != i18n.Shared(h.app.language(), "desktop.agents.noProject") {
		t.Fatalf("notice %q after the update, want the one that says a project is needed", h.app.notice)
	}

	h.open(alpha)
	configureToolAgent(h.app)
	h.app.openAgentTerminalFromAIWindow("dev.lithe.test.agent/unknown")
	h.app.updateAgentFromAIWindow("dev.lithe.test.agent/unknown")
	h.settleTabs()
	if logs.actionCount("agents.terminal")+logs.actionCount("agents.update") != 0 {
		t.Fatal("a command ran for an agent the catalog does not list, or without a project")
	}
}

// The commands run in the tab the user is on, not in the tab that made the window's controller.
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
