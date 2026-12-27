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

// TestVisualInstalledDependencies renders the Installed tab of an enabled plugin whose dependency
// is not installed. Opt in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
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
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.English}, {"light", i18n.Chinese}} {
		t.Run(look.theme, func(t *testing.T) {
			w := newWindow(NewController(Options{
				Text: func() *i18n.Messages { return i18n.For(look.language) }, Language: func() i18n.Language { return look.language },
				SystemLanguage: look.language, SystemDark: func() bool { return look.theme == "dark" },
				Marketplace:      func(context.Context) (marketplace.Snapshot, error) { return marketplace.Snapshot{}, nil },
				UninstallPlugin:  func(string) {},
				SetPluginEnabled: func(string, bool) {},
				InstalledPlugins: func() []PluginFacts { return facts },
				PluginState:      func(string) PluginState { return PluginState{Installed: true, Version: "1.0.0", Enabled: true} },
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
			for name, fact := range map[string]PluginFacts{"missing": facts[0], "met": facts[2]} {
				w.installed.selected = fact.ID
				w.inv.Invalidate()
				d.pump()
				if err := session.Screenshot(filepath.Join(out, "installed-dependency-"+name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
