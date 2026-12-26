package settingswindow

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/vivaui/viva/app"
)

const (
	installedOpenFirst  = "dev.lithe.test.first"
	installedOpenServer = "dev.lithe.test.server-cli"
)

// serverCommands is a server plugin whose CLI, server-cli, an installer provides.
type serverCommands struct{}

func (serverCommands) Missing(_ context.Context, pluginID string) ([]MissingCommand, error) {
	if pluginID != installedOpenServer {
		return nil, nil
	}
	return []MissingCommand{{Kind: CapabilityLanguageServer, ID: "example", Commands: []string{"server-cli"}, Installer: "server-cli", Tool: "npm"}}, nil
}

func (serverCommands) Offer(context.Context, string, string) (CommandInstallOffer, error) {
	return CommandInstallOffer{}, nil
}

func (serverCommands) Install(context.Context, string, string, string, func(string), func(pluginruntime.Progress)) (string, error) {
	return "", nil
}

// installedOpenWindow lists two plugins, the server's second, on the Overview of the first.
func installedOpenWindow(current Values) *window {
	facts := []PluginFacts{
		{
			ID: installedOpenFirst, Name: "A First Plugin", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Capabilities: []PluginCapability{{Kind: CapabilityCommand, ID: "hello", Title: "First Command"}},
		},
		{
			ID: installedOpenServer, Name: "B Server Plugin", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Permissions:  []string{"languageServer.launch", "commands.install"},
			Capabilities: []PluginCapability{{Kind: CapabilityLanguageServer, ID: "example", Title: "Example Server"}},
		},
	}
	w := newWindow(NewController(Options{
		Language:         func() i18n.Language { return i18n.English },
		Marketplace:      func(context.Context) (marketplace.Snapshot, error) { return marketplace.Snapshot{}, nil },
		InstalledPlugins: func() []PluginFacts { return facts },
		PluginState: func(string) PluginState {
			return PluginState{Installed: true, Version: "1.0.0", Enabled: true}
		},
		CommandInstalls: serverCommands{},
	}), current)
	w.sess.page = pagePlugins
	return w
}

func TestInstalledPluginOpensOnItsFeaturesWithTheServerCLIToInstall(t *testing.T) {
	server := installedOpenServer
	w := installedOpenWindow(Values{InstalledPlugin: &server})
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	missing := i18n.SharedFormat(i18n.English, "desktop.plugins.commandMissing", map[string]string{"commands": "server-cli"})
	d.until("the server card to report its missing CLI", func() bool {
		return d.text("Example Server") && d.text(missing)
	})
	if !d.text(i18n.Shared(i18n.English, "native.languageServer")) {
		t.Fatal("the server card has no kind label")
	}
	if _, ok := d.find(i18n.Shared(i18n.English, "desktop.marketplace.install")); !ok {
		t.Fatal("the server card offers no install")
	}
}

func TestOpenWindowSwitchesToTheRequestedInstalledPlugin(t *testing.T) {
	w := installedOpenWindow(Values{})
	w.pluginTab = pluginTabInstalled
	w.installed.selected, w.installed.query = installedOpenFirst, "First"
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the first plugin", func() bool { return d.text("A First Plugin") })

	w.requestInstalled(installedOpenServer)
	missing := i18n.SharedFormat(i18n.English, "desktop.plugins.commandMissing", map[string]string{"commands": "server-cli"})
	d.until("the requested plugin's Features", func() bool { return d.text("Example Server") && d.text(missing) })
	if w.installed.query != "" || w.installed.selected != installedOpenServer || w.installed.tab != installedFeatures {
		t.Fatalf("installed = query %q, selected %q, tab %d", w.installed.query, w.installed.selected, w.installed.tab)
	}
}
