//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/headless"
)

func TestVisualBuildNativeConfiguration(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR for visual evidence")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	target := WorkspaceBuildNativeConfig{
		InstanceID:    "inst-visual",
		PluginID:      "dev.lithe.test.native",
		BuildSystemID: "fixture",
		Name:          "Fixture Build",
		ProjectKey:    "proj-visual",
		Trusted:       true,
	}
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []i18n.Language{i18n.English, i18n.Chinese} {
			t.Run(theme+"-"+lang.Code(), func(t *testing.T) {
				host := newFakeBuildNativeConfigHost(target)
				fetch := func(context.Context) (marketplace.Snapshot, error) {
					return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: target.PluginID, Name: "Fixture Native", LatestVersion: "1.0.0"}}}}, nil
				}
				ctrl := NewController(Options{
					Text:              func() *i18n.Messages { return i18n.For(lang) },
					Language:          func() i18n.Language { return lang },
					SystemLanguage:    lang,
					SystemDark:        func() bool { return theme == "dark" },
					BuildNativeConfig: host,
					Marketplace:       fetch, MarketplaceInstalled: fetch,
					PluginState: func(string) PluginState { return PluginState{Installed: true, Enabled: true, Version: "1.0.0"} },
					InstalledPlugins: func() []PluginFacts {
						return []PluginFacts{{ID: target.PluginID, Name: "Fixture Native", Version: "1.0.0", Settings: 0}}
					},
				})
				ctrl.SetWorkspaceBuildNativeConfigs([]WorkspaceBuildNativeConfig{target})
				w := newWindow(ctrl, Values{Theme: theme, Language: lang.Code()})
				w.sess.page = pagePlugins
				w.installed.tab = installedSettings
				w.installed.selected = target.PluginID
				config := w.config()
				config.Height = 1000
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.until("native config loaded", func() bool {
					return w.buildNativeConfig != nil && w.buildNativeConfig.loaded && !w.buildNativeConfig.busy()
				})
				if err := session.Advance(time.Second); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(out, "build-native-config-"+theme+"-"+lang.Code()+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
