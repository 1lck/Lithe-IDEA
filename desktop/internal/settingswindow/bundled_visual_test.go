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

func TestVisualBundledMarketplace(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture official marketplace")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		t.Run(look.theme, func(t *testing.T) {
			empty := func(context.Context) (marketplace.Snapshot, error) { return marketplace.Snapshot{}, nil }
			showRemote := false
			w := newWindow(NewController(Options{
				Text: func() *i18n.Messages { return i18n.For(look.language) }, Language: func() i18n.Language { return look.language },
				SystemLanguage: look.language, SystemDark: func() bool { return look.theme == "dark" },
				Marketplace: empty, MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) {
					if !showRemote {
						return marketplace.Snapshot{}, nil
					}
					remote := core.MarketplacePlugin{ID: "dev.lithe.test.alpha", Name: "Alpha Support", Author: "Fixture", LatestVersion: "2.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "2.0.0"}}
					return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{remote}}}, nil
				},
				MarketplaceBundled: []core.MarketplacePlugin{
					{ID: "dev.lithe.test.alpha", Name: "Alpha Support", Author: "Fixture", Bundled: true, LatestVersion: "1.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "1.0.0"}},
					{ID: "dev.lithe.test.beta", Name: "Beta Tools", Author: "Fixture", Bundled: true, LatestVersion: "1.0.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "1.0.0"}},
				},
				PluginState: func(id string) PluginState {
					return PluginState{Installed: id == "dev.lithe.test.beta", Version: "1.0.0", Enabled: true}
				},
				InstallPlugin: func(_ core.MarketplacePlugin, feedback PluginInstallFeedback) { feedback.Finish(true) },
			}), Values{Theme: look.theme, Language: look.language.Code()})
			w.sess.page, w.pluginTab = pagePlugins, pluginTabMarketplace
			w.market.chooseSource(1)
			session, err := headless.Open(w.config(), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.until("official catalog", func() bool { return w.market.status == marketReady && !w.market.active })
			d.pump()
			if !d.text(i18n.Shared(look.language, "desktop.marketplace.bundled")) {
				t.Fatal("missing bundled provenance")
			}
			if err := session.Screenshot(filepath.Join(out, "official-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			showRemote = true
			w.market.start()
			alternative := i18n.Shared(look.language, "desktop.marketplace.installBundled")
			d.until("both versions", func() bool { return d.has(alternative) })
			if err := session.Screenshot(filepath.Join(out, "versions-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			d.click(alternative)
			d.until("local package failure", func() bool { return d.text(i18n.Shared(look.language, "desktop.marketplace.localInstallFailure")) })
			if err := session.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(filepath.Join(out, "failure-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
