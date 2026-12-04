package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

// agentMenu is the menu a right click on an agent's row opens: move it up or down among the shown
// agents, open its CLI in a terminal, show its configuration file in the file manager, and hide it.
// An item the host gave no command for, or that has nothing to act on, is left out; one the user has
// not allowed the agent yet is dimmed.
func (w *window) agentMenu(c ui.C, row ui.Box, agent Agent, actions agentActions) {
	m := w.model
	key := agent.Key
	ui.ContextMenu(c, row, func(menu *ui.MenuItems) {
		if menu.Item(i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.moveUp")).Icon(icons.ArrowUp).Disabled(!actions.up).Clicked() {
			c.After(func() { m.moveAgent(key, -1) })
		}
		if menu.Item(i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.moveDown")).Icon(icons.ArrowDown).Disabled(!actions.down).Clicked() {
			c.After(func() { m.moveAgent(key, +1) })
		}
		if actions.terminal != actionAbsent || actions.reveal != actionAbsent {
			menu.Separator()
		}
		if actions.terminal != actionAbsent {
			if menu.Item(i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.terminal")).Icon(icons.SquareTerminal).
				Disabled(actions.terminal == actionDisabled).Clicked() {
				c.After(func() { m.openAgentTerminal(key) })
			}
		}
		if actions.reveal != actionAbsent {
			if menu.Item(i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.reveal")).Icon(icons.FolderOpen).Clicked() {
				path := actions.configFile
				c.After(func() { m.revealAgentFile(path) })
			}
		}
		menu.Separator()
		if menu.Item(i18n.Shared(w.lang, "desktop.aiWindow.agents.menu.hide")).Icon(icons.EyeOff).Clicked() {
			c.After(func() { m.hideAgents([]string{key}, true) })
		}
	})
}
