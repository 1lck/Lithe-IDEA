package workbench

import (
	"context"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// settlePluginDependencies stops the plugins that lost a plugin they depend on and starts those
// that got it back. It follows every change of the installed plugins.
func (a *App) settlePluginDependencies() {
	if a.plugins == nil || a.plugins.Manager == nil {
		return
	}
	a.background(nil, pluginStateTimeout, func(ctx context.Context) func(*App) {
		changes, err := a.plugins.DependencyChanges(ctx)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("plugin_list", err)
			}
			for _, blocked := range changes.Blocked {
				a.stopBlockedPlugin(blocked)
			}
			for _, id := range changes.Restored {
				a.publishPluginLifecycleChange(id, a.plugins.RestoreLifecycle(id))
			}
		}
	})
}

// stopBlockedPlugin stops what the plugin runs and tells the user which plugin it depends on. It
// stays enabled, so it works again once that plugin does.
func (a *App) stopBlockedPlugin(blocked pluginservice.BlockedPlugin) {
	ticket := a.plugins.ReserveLifecycle(blocked.ID)
	ticket.Suppress()
	server, stop := a.detachPluginPrograms(blocked.ID)
	a.background(nil, pluginServerStopTimeout, func(ctx context.Context) func(*App) {
		err := a.plugins.StopDisplacedWithTicket(ctx, ticket, blocked.ID, server, stop)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("plugin_dependency", err)
			}
			a.publishPluginLifecycleChange(blocked.ID, ticket)
		}
	})
	language := a.language()
	reasons := make([]string, len(blocked.Unmet))
	for i, unmet := range blocked.Unmet {
		reasons[i] = settingswindow.PluginDependencyText(language, unmet)
	}
	a.notifyError(i18n.SharedFormat(language, "desktop.plugins.dependency.cannotRun", map[string]string{
		"plugin": blocked.Name,
		"reason": strings.Join(reasons, "\n"),
	}))
}
