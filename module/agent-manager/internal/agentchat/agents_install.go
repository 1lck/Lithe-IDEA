package agentchat

import (
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

// This file finds an agent's CLI and leads the user to install it when it is missing.
//
// An agent's tool resolves like any tool its plugin requires (plugin_tools.go), so a CLI
// installed with the plugin's installer is found without being on PATH. When the CLI is still
// missing, the notification opens the plugin in Plugins, which lists the missing command and the
// installer the plugin offers; the host installs only after the user confirms it there.

// ToolMissing reports whether err says the agent's CLI is not installed: discovery found no
// installation, or Core found no executable at the resolved path. A refused pinned or fixed
// installation is a choice of the user, not a missing CLI.
func ToolMissing(err error) bool {
	var unavailable *toolchain.UnavailableError
	if errors.As(err, &unavailable) {
		return !unavailable.Terminal
	}
	var coreErr *core.Error
	return errors.As(err, &coreErr) && coreErr.Details == "agents.toolNotFound"
}

// notifyAgentToolMissing says the agent's CLI is missing; its button opens the agent's plugin in
// Plugins, where its command installer is offered. The toast has room for one short line, so the
// explanation goes in the detail that the notification history wraps.
func (a *Chat) notifyAgentToolMissing(agent agents.CatalogAgent) {
	lang := a.language()
	pluginID := agent.PluginID
	a.host.NotifyActions(Notice{
		Title:  i18n.SharedFormat(lang, "desktop.agents.cliMissing", map[string]string{"agent": agent.DisplayName}),
		Detail: i18n.Shared(lang, "desktop.agents.cliMissingDetail"), Kind: ui.ToastError,
		Action: i18n.Shared(lang, "desktop.agents.cliOpenPlugins"),
		Act:    func() { a.host.OpenPluginSettings(pluginID) },
	})
}
