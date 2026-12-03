package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// The commands the AI management window's Agents page asks of the workbench: open an agent's CLI in
// a terminal, update it, and open the plugin marketplace. Each runs the workbench's own command, the
// one the Agent tool window's menu runs, in the tab the user is on, so that what a terminal or an
// update does, and what it asks first, does not differ between the two entry points.

// agentFromAIWindow is the agent of key in the catalog of the tab the user is on, with that tab.
// It refuses, saying why, when the tab has no project to run the agent in, since a terminal and an
// update both run in the project's folder, and when the tab's catalog has no such agent.
func (a *App) agentFromAIWindow(key, operation string) (*App, agents.CatalogAgent, bool) {
	tab := a.shownTab()
	if tab.project == nil {
		tab.operationRejected(operation, "no_project")
		tab.notify(i18n.Shared(tab.language(), "desktop.agents.noProject"))
		return tab, agents.CatalogAgent{}, false
	}
	for _, agent := range tab.agentsView.catalog {
		if agent.Key() == key {
			return tab, agent, true
		}
	}
	tab.operationRejected(operation, "agent_unavailable")
	return tab, agents.CatalogAgent{}, false
}

// openAgentTerminalFromAIWindow runs the CLI of the agent of key in a terminal of the project the
// shown tab has open, and shows the main window, where the terminal is.
func (a *App) openAgentTerminalFromAIWindow(key string) {
	tab, agent, ok := a.agentFromAIWindow(key, "agents_terminal")
	if !ok {
		return
	}
	tab.showMainWindow()
	tab.openAgentTerminal(tab.project, agent)
}

// updateAgentFromAIWindow updates the CLI of the agent of key as the Agent tool window's menu does:
// the main window, where the confirmation is asked, comes to the front, and the update command the
// agent's plugin declares runs in a terminal once the user confirms.
func (a *App) updateAgentFromAIWindow(key string) {
	tab, agent, ok := a.agentFromAIWindow(key, "agents_update")
	if !ok {
		return
	}
	tab.showMainWindow()
	tab.updateAgent(tab.project, agent)
}
