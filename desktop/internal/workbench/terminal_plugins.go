package workbench

import (
	"context"
	"fmt"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// terminalPlugins are the enabled terminal providers as last read from disk, so that a paint
// can name them. Several workers read them; a list whose read began before the one shown is
// dropped.
type terminalPlugins struct {
	list   []pluginservice.TerminalProviderInfo
	labels []string
	// shipped are the icons Lithe itself holds for plugins that declare none, by plugin ID.
	shipped        map[string]gfx.Icon
	started, shown uint64
}

// ticket orders a read that is about to begin.
func (s *terminalPlugins) ticket() uint64 {
	s.started++
	return s.started
}

func (s *terminalPlugins) set(ticket uint64, list []pluginservice.TerminalProviderInfo, shipped map[string]gfx.Icon) {
	if ticket < s.shown {
		return
	}
	s.shown, s.list, s.labels, s.shipped = ticket, list, terminalProviderLabels(list), shipped
}

// tabLabel names the provider on a terminal's tab. It is empty while there is only one, which
// says nothing the user does not know.
func (s *terminalPlugins) tabLabel(using *core.TerminalProviderPreference) string {
	if using == nil || len(s.list) < 2 {
		return ""
	}
	for i, info := range s.list {
		if info.PluginID == using.PluginID && info.ProviderID == using.ProviderID {
			return s.labels[i]
		}
	}
	return ""
}

// terminalProviderLabels are the providers' titles. Two that share a title carry their IDs.
func terminalProviderLabels(list []pluginservice.TerminalProviderInfo) []string {
	count := make(map[string]int, len(list))
	for _, info := range list {
		count[info.Title]++
	}
	labels := make([]string, len(list))
	for i, info := range list {
		labels[i] = info.Title
		if count[info.Title] > 1 {
			labels[i] += " · " + info.PluginID + " · " + info.ProviderID
		}
	}
	return labels
}

// terminalChoiceLabels names the rows the user is asked to choose from. A row carries its
// variant when its provider has several, and its IDs when the provider's name is not known.
func terminalChoiceLabels(rows []core.TerminalProviderCandidate, list []pluginservice.TerminalProviderInfo) []string {
	type provider struct{ plugin, id string }
	names := make(map[provider]string, len(list))
	for i, label := range terminalProviderLabels(list) {
		names[provider{list[i].PluginID, list[i].ProviderID}] = label
	}
	variants := make(map[provider]int, len(rows))
	for _, row := range rows {
		variants[provider{row.PluginID, row.ProviderID}]++
	}
	labels := make([]string, len(rows))
	for i, row := range rows {
		key := provider{row.PluginID, row.ProviderID}
		label := names[key]
		if label == "" {
			label = row.PluginID + " · " + row.ProviderID
		}
		if variants[key] > 1 {
			label += " · " + row.VariantID
		}
		labels[i] = label
	}
	return labels
}

// refreshTerminalPlugins reads the enabled terminal providers again off the window thread.
func (a *App) refreshTerminalPlugins() {
	if a.plugins == nil {
		return
	}
	ticket := a.terminalPlugins.ticket()
	a.background(nil, pluginStateTimeout, func(ctx context.Context) func(*App) {
		list, err := a.plugins.EnabledTerminalProviders(ctx)
		shipped := a.readTerminalPluginIcons(ctx, list)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("plugin_list", err)
				return
			}
			a.terminalPlugins.set(ticket, list, shipped)
		}
	})
}

// readTerminalPluginIcons reads the icons the providers declare, off the window thread, and
// answers the shipped icons of plugins that declare none. A broken icon is reported and leaves
// its provider the terminal icon.
func (a *App) readTerminalPluginIcons(ctx context.Context, list []pluginservice.TerminalProviderInfo) map[string]gfx.Icon {
	shipped := make(map[string]gfx.Icon)
	for _, info := range list {
		var err error
		if info.Icon.Path != "" {
			err = a.pluginIcons.Read(info.PluginID, info.Package, info.Icon)
		} else if data, ok := a.plugins.ShippedIcon(info.PluginID); ok && info.IconHost == "" {
			var icon gfx.Icon
			if icon, err = pluginicons.Compile(info.PluginID, data); err == nil {
				shipped[info.PluginID] = icon
			}
		}
		if err != nil {
			a.backgroundFailedIn(ctx, "plugin_icon", fmt.Errorf("%s: %w", info.PluginID, err))
		}
	}
	return shipped
}

// terminalPluginIcon is the icon the provider declares, or else the one Lithe ships for its
// plugin, and the terminal icon without either.
func (a *App) terminalPluginIcon(info pluginservice.TerminalProviderInfo) gfx.Icon {
	if info.Icon.Path != "" {
		if found, ok := a.pluginIcons.Lookup(info.PluginID, info.Icon); ok {
			return found.For(a.colors.Dark)
		}
	}
	if icon, ok := pluginview.HostIcon(info.IconHost); ok {
		return icon
	}
	if icon, ok := a.terminalPlugins.shipped[info.PluginID]; ok {
		return icon
	}
	return icons.SquareTerminal
}

// terminalProviderRows declares the menu's row for each terminal plugin, when there is more
// than one. A row opens a terminal in that plugin; the check is on the default.
func (a *App) terminalProviderRows(menu *ui.MenuItems) {
	if len(a.terminalPlugins.list) < 2 {
		return
	}
	menu.Separator()
	menu.Label(i18n.Shared(a.language(), "desktop.terminalProvider.openWith"))
	preferred := a.settings.TerminalProvider
	for i, info := range a.terminalPlugins.list {
		checked := preferred != nil && preferred.PluginID == info.PluginID && preferred.ProviderID == info.ProviderID
		if menu.Item(a.terminalPlugins.labels[i]).Icon(a.terminalPluginIcon(info)).Checked(checked).Clicked() {
			ui.After(func() {
				a.openProviderTerminal(core.TerminalProviderPreference{PluginID: info.PluginID, ProviderID: info.ProviderID})
			})
		}
	}
}

// openProviderTerminal opens another terminal in the Terminal tool window that runs in
// provider and in no other. The provider becomes the default once the terminal has started, so
// one the user refuses to load does not.
func (a *App) openProviderTerminal(provider core.TerminalProviderPreference) {
	if a.project == nil {
		return
	}
	a.showToolTerminal(a.openTerminalWith(a.project, "", &provider))
}

// setDefaultTerminalProvider keeps the provider new terminals run in. Terminals already open
// keep theirs.
func (a *App) setDefaultTerminalProvider(provider core.TerminalProviderPreference) {
	if current := a.settings.TerminalProvider; current != nil && *current == provider {
		return
	}
	a.settings.TerminalProvider = &provider
	a.saveSettings()
}

// terminalPluginLabel is the plugin name a terminal's tab adds: empty while only one plugin is
// enabled, and on a tab named by the plugin that opened it, which keeps that name alone.
func (a *App) terminalPluginLabel(t *terminal) string {
	if t.title != "" {
		return ""
	}
	return a.terminalPlugins.tabLabel(t.using)
}

// terminalTabTitle is terminalTitle with the terminal plugin's name, when the tab shows it.
func (a *App) terminalTabTitle(t *terminal) string {
	if label := a.terminalPluginLabel(t); label != "" {
		return a.terminalTitle(t) + " · " + label
	}
	return a.terminalTitle(t)
}
