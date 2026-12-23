package settingswindow

import (
	"context"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/app"
)

// interfaceFacts are plugins that draw their interface in each of the ways, in several at once
// and in none.
func interfaceFacts() []PluginFacts {
	return []PluginFacts{
		{ID: "dev.lithe.test.library", Name: "Library Panel", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceNative},
			Capabilities: []PluginCapability{{Kind: CapabilityToolWindow, ID: "library", Title: "Library"}}},
		{ID: "dev.lithe.test.mixed", Name: "Mixed Panels", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceNative, PluginInterfaceWeb, PluginInterfaceView},
			Capabilities: []PluginCapability{{Kind: CapabilityToolWindow, ID: "mixed", Title: "Mixed"}}},
		{ID: "dev.lithe.test.page", Name: "Page Panel", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceWeb},
			Capabilities: []PluginCapability{{Kind: CapabilityToolWindow, ID: "page", Title: "Page"}}},
		{ID: "dev.lithe.test.server", Name: "Plain Server", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Capabilities: []PluginCapability{{Kind: CapabilityLanguageServer, ID: "plain", Title: "plain-ls"}}},
		{ID: "dev.lithe.test.settings", Name: "Settings Page", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces: []string{PluginInterfaceView}, Settings: 1},
		{ID: "dev.lithe.test.terminal", Name: "Terminal Provider", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceNative},
			Capabilities: []PluginCapability{{Kind: CapabilityTerminal, ID: "terminal", Title: "Test Terminal"}}},
		{ID: "dev.lithe.test.text", Name: "Text Notes", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Capabilities: []PluginCapability{{Kind: CapabilityToolWindow, ID: "text", Title: "Notes"}}},
	}
}

func interfaceFilterWindow(language i18n.Language, theme string) *window {
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(language) }, Language: func() i18n.Language { return language },
		SystemLanguage: language, SystemDark: func() bool { return theme == "dark" },
		Marketplace:      func(context.Context) (marketplace.Snapshot, error) { return marketplace.Snapshot{}, nil },
		InstalledPlugins: interfaceFacts,
		PluginState:      func(string) PluginState { return PluginState{Installed: true, Version: "1.0.0", Enabled: true} },
	}), Values{Theme: theme, Language: language.Code()})
	w.sess.page = pagePlugins
	return w
}

// interfaceFilters are the interface filters with the slash word and the plugins each one keeps.
var interfaceFilters = []struct {
	filter     int
	token, key string
	want       []string
}{
	{installedInterface, "ui", "native.interface", []string{"Library Panel", "Mixed Panels", "Page Panel", "Settings Page", "Terminal Provider", "Text Notes"}},
	{installedNativeUI, "native", "desktop.plugins.interfaceNative", []string{"Library Panel", "Mixed Panels", "Terminal Provider"}},
	{installedWebView, "webview", "desktop.plugins.interfaceWeb", []string{"Mixed Panels", "Page Panel"}},
	{installedDeclarativeUI, "declarative", "desktop.plugins.interfaceDeclarative", []string{"Mixed Panels", "Settings Page"}},
}

// listed are the names of the plugins the list shows.
func (s *installedState) listed() []string {
	var names []string
	for _, row := range s.rows {
		if row.heading == "" {
			names = append(names, row.name)
		}
	}
	return names
}

func TestInstalledFiltersByHowPluginsDrawTheirInterface(t *testing.T) {
	w := interfaceFilterWindow(i18n.English, "light")
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the marketplace index", func() bool { return w.market.status == marketReady })
	d.pump()
	for _, item := range interfaceFilters {
		title := i18n.Shared(i18n.English, item.key)
		d.click(i18n.Shared(i18n.English, "native.filterResults"))
		d.pump()
		d.click(title)
		d.pump()
		if w.installed.filter != item.filter || !slices.Equal(w.installed.listed(), item.want) {
			t.Fatalf("%s: filter %d lists %q, want %q", title, w.installed.filter, w.installed.listed(), item.want)
		}
	}
	d.hintHit(i18n.Shared(i18n.English, "desktop.plugins.interfaceHelp"))
}

func TestInstalledSlashOffersTheInterfaceFilters(t *testing.T) {
	for _, item := range interfaceFilters {
		t.Run(item.token, func(t *testing.T) {
			w := interfaceFilterWindow(i18n.English, "light")
			d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
			d.until("the marketplace index", func() bool { return w.market.status == marketReady })
			d.click(i18n.Shared(i18n.English, "native.typeToSeeOptions"))
			d.typeText("/" + item.token)
			d.pump()
			d.click(i18n.Shared(i18n.English, item.key))
			d.pump()
			if w.installed.filter != item.filter || w.installed.query != "" || !slices.Equal(w.installed.listed(), item.want) {
				t.Fatalf("filter %d with query %q lists %q, want %q", w.installed.filter, w.installed.query, w.installed.listed(), item.want)
			}
		})
	}
}

// A terminal provider's card on the Features tab names its kind.
func TestTerminalProviderCapabilityHasATitle(t *testing.T) {
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		if capabilityKindTitle(language, CapabilityTerminal) == "" {
			t.Fatalf("%s: the terminal provider kind has no title", language.Code())
		}
	}
}
