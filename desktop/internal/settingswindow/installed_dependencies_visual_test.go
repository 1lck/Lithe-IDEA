//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/headless"
)

// TestVisualInstalledDependencies renders the Installed tab of plugins with and without their
// dependency, and the listing of a plugin that has one of its two. Opt in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualInstalledDependencies(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture a plugin without its dependency")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	facts := []PluginFacts{
		{ID: "dev.lithe.test.themes", Name: "Chart Themes", Vendor: "Test", Version: "1.0.0", Source: PluginSourceBundled,
			Dependencies: []core.PluginDependency{{ID: "dev.lithe.test.charts", Name: "Charts"}},
			Unmet:        []core.UnmetDependency{{Code: core.PluginDependencyMissing, ProviderID: "dev.lithe.test.charts", ProviderName: "Charts"}}},
		{ID: "dev.lithe.test.tables", Name: "Tables", Vendor: "Test", Version: "2.1.0", Source: PluginSourceBundled},
		{ID: "dev.lithe.test.tablethemes", Name: "Table Themes", Vendor: "Test", Version: "1.0.0", Source: PluginSourceMarketplace,
			Dependencies: []core.PluginDependency{{ID: "dev.lithe.test.tables", Name: "Tables"}}},
	}
	listings := marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{
		ID: "dev.lithe.test.dashboards", Name: "Dashboards", Author: "Test", Repository: "https://github.com/example/dashboards",
		Description: "Dashboards of charts and tables.", LocalizedDescriptions: map[string]string{"zh-Hans": "由图表和表格组成的看板。"},
		License: "MIT", Platforms: []string{"darwin-arm64", "linux-x64", "windows-x64"}, LatestVersion: "1.2.0", LatestReleaseDate: "2026-12-27",
		Availability: core.MarketplaceAvailability{Status: "available", Version: "1.2.0", ReleaseDate: "2026-12-27"},
		Dependencies: []core.PluginDependency{{ID: "dev.lithe.test.tables", Name: "Tables"}, {ID: "dev.lithe.test.charts", Name: "Charts"}},
	}}}}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.English}, {"light", i18n.Chinese}} {
		t.Run(look.theme, func(t *testing.T) {
			w := newWindow(NewController(Options{
				Text: func() *i18n.Messages { return i18n.For(look.language) }, Language: func() i18n.Language { return look.language },
				SystemLanguage: look.language, SystemDark: func() bool { return look.theme == "dark" },
				Marketplace:      func(context.Context) (marketplace.Snapshot, error) { return listings, nil },
				UninstallPlugin:  func(string) {},
				SetPluginEnabled: func(string, bool) {},
				InstalledPlugins: func() []PluginFacts { return facts },
				InstallPlugin:    func(core.MarketplacePlugin, PluginInstallFeedback) {},
				PluginState: func(id string) PluginState {
					return PluginState{Installed: id != listings.Index.Plugins[0].ID, Version: "1.0.0", Enabled: true}
				},
			}), Values{Theme: look.theme, Language: look.language.Code()})
			w.sess.page = pagePlugins
			w.pluginTab = pluginTabInstalled
			config := w.config()
			config.Width, config.Height = 1100, 720
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.until("the marketplace index", func() bool { return w.market.status == marketReady })
			shoot := func(name string) {
				w.inv.Invalidate()
				d.pump()
				if err := session.Screenshot(filepath.Join(out, name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			}
			for name, fact := range map[string]PluginFacts{"missing": facts[0], "met": facts[2]} {
				w.installed.selected = fact.ID
				shoot("installed-dependency-" + name)
			}
			w.showMarketplacePlugin(listings.Index.Plugins[0].ID)
			w.inv.Invalidate()
			d.until("the listing", func() bool { return w.market.status == marketReady && w.market.source == linkedSource })
			shoot("listing-dependency")
		})
	}
}
