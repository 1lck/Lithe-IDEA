package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// The command the AI management window's Agents page asks of the workbench for an agent's CLI:
// open it in a terminal. It runs the workbench's own command, the one the Agent tool window's menu
// runs, in the tab the user is on, so that what a terminal does does not differ between the two
// entry points. Updating and installing a CLI are not here: they need no project, and the window
// runs them itself (ai_window_cli.go).

// agentFromAIWindow is the agent of key in the catalog of the tab the user is on, with that tab.
// It refuses, saying why, when the tab has no project to run the agent in, since a terminal runs
// in the project's folder, and when the tab's catalog has no such agent.
func (a *App) agentFromAIWindow(key, operation string) (*App, agents.CatalogAgent, bool) {
	tab := a.shownTab()
	if tab.project == nil {
		tab.operationRejected(operation, "no_project")
		tab.notify(i18n.Shared(tab.language(), "desktop.agents.noProject"))
		return tab, agents.CatalogAgent{}, false
	}
	for _, agent := range tab.chat.Catalog() {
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
	tab.chat.OpenTerminal(tab.project.chatProject(), agent)
}
