//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/vivaui/viva/headless"
)

func TestVisualPluginUpdateAll(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture Plugin Update All screenshots")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}

	looks := []struct {
		theme    string
		language i18n.Language
	}{
		{"dark", i18n.Chinese},
		{"light", i18n.English},
	}

	for _, look := range looks {
		t.Run(look.language.Code()+"-"+look.theme, func(t *testing.T) {
			facts := []PluginFacts{
				{ID: "dev.lithe.test.alpha", Name: "Alpha Support", Vendor: "Lithe Community", Version: "1.3.1", Source: PluginSourceMarketplace},
				{ID: "dev.lithe.test.beta", Name: "Beta Language", Vendor: "Lithe Community", Version: "4.2.0", Source: PluginSourceMarketplace},
				{ID: "dev.lithe.test.gamma", Name: "Gamma Builder", Vendor: "Lithe Community", Version: "0.1.0", Source: PluginSourceDisk},
			}
			index := core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{
				{ID: "dev.lithe.test.alpha", Name: "Alpha Support", LatestVersion: "1.5.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "1.5.0"}, Versions: []core.MarketplaceVersion{{Version: "1.5.0"}, {Version: "1.3.1"}}},
				{ID: "dev.lithe.test.beta", Name: "Beta Language", LatestVersion: "4.3.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "4.3.0"}, Versions: []core.MarketplaceVersion{{Version: "4.3.0"}, {Version: "4.2.0"}}},
				{ID: "dev.lithe.test.gamma", Name: "Gamma Builder", LatestVersion: "0.2.0", Availability: core.MarketplaceAvailability{Status: "available", Version: "0.2.0"}, Versions: []core.MarketplaceVersion{{Version: "0.2.0"}, {Version: "0.1.0"}}},
			}}
			enabled := map[string]bool{"dev.lithe.test.alpha": true, "dev.lithe.test.beta": true, "dev.lithe.test.gamma": false}
			feedbacks := make(chan PluginInstallFeedback, 4)

			w := newWindow(NewController(Options{
				Text:     func() *i18n.Messages { return i18n.For(look.language) },
				Language: func() i18n.Language { return look.language },
				Dark:     func() bool { return look.theme == "dark" },
				Marketplace: func(context.Context) (marketplace.Snapshot, error) {
					return marketplace.Snapshot{Index: index}, nil
				},
				InstalledPlugins: func() []PluginFacts { return facts },
				PluginState: func(id string) PluginState {
					for _, fact := range facts {
						if fact.ID == id {
							return PluginState{Installed: true, Version: fact.Version, Enabled: enabled[id]}
						}
					}
					return PluginState{}
				},
				SetPluginEnabled: func(string, bool) {},
				InstallPlugin: func(_ core.MarketplacePlugin, feedback PluginInstallFeedback) {
					feedbacks <- feedback
				},
			}), Values{Theme: look.theme, Language: look.language.Code()})
			w.sess.page = pagePlugins
			w.pluginTab = pluginTabInstalled

			config := w.config()
			config.Width, config.Height = 1100, 740
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.until("the marketplace index", func() bool { return w.market.status == marketReady })
			d.pump()

			// 1a. Installed tab summary row with Update All button (default 320px sidebar).
			if err := session.Screenshot(filepath.Join(out, "01-installed-summary-"+look.language.Code()+"-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			// 1b. Narrow 200px sidebar to verify no overlap or clipping.
			w.marketPreferred = marketMinWidth
			w.inv.Invalidate()
			d.pump()
			if err := session.Screenshot(filepath.Join(out, "01b-installed-narrow-"+look.language.Code()+"-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			w.marketPreferred = marketListWidth
			w.inv.Invalidate()
			d.pump()

			// 2. Confirmation modal.
			d.click(i18n.SharedFormat(look.language, "desktop.marketplace.updateAll", map[string]string{"count": "3"}))
			d.until("confirmation modal", func() bool { return d.text(i18n.Shared(look.language, "desktop.marketplace.updateAllTitle")) })
			if err := session.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(filepath.Join(out, "02-confirm-modal-"+look.language.Code()+"-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			// 3. Paused review modal.
			d.click(i18n.Shared(look.language, "desktop.marketplace.updateAllStart"))
			d.pump()
			var fb PluginInstallFeedback
			d.until("first update feedback", func() bool {
				select {
				case fb = <-feedbacks:
					return true
				default:
					return false
				}
			})
			reviewDone := make(chan struct{})
			go func() {
				defer close(reviewDone)
				fb.Review("1.5.0", plugintrust.Review{
					Permissions: []string{"languageServer.launch", "process.build"},
					Programs:    []json.RawMessage{json.RawMessage(`{"kind":"packagedBackend","path":"bin/alpha"}`)},
				}, false)
			}()
			t.Cleanup(func() {
				w.dismissUpdateAll()
				select {
				case <-reviewDone:
				case <-time.After(5 * time.Second):
				}
			})
			d.until("paused permission review", func() bool { return d.text("languageServer.launch") })
			if err := session.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(filepath.Join(out, "03-paused-review-"+look.language.Code()+"-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			// 4. Completion summary modal (updated + skipped + failed).
			w.updateAll = &pluginUpdateAllDialog{
				items: w.installedUpdates(facts),
				results: []updateAllResult{
					{item: updateAllItem{plugin: index.Plugins[0], currentVersion: "1.3.1"}, kind: updateAllResultUpdated},
					{item: updateAllItem{plugin: index.Plugins[1], currentVersion: "4.2.0"}, kind: updateAllResultSkipped},
					{item: updateAllItem{plugin: index.Plugins[2], currentVersion: "0.1.0"}, kind: updateAllResultFailed, failure: &pluginInstallFailure{err: errors.New("network")}},
				},
				phase: updateAllDone,
				open:  true,
			}
			w.inv.Invalidate()
			d.until("summary modal", func() bool { return d.text(i18n.Shared(look.language, "desktop.marketplace.updateAllFinished")) })
			if err := session.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(filepath.Join(out, "04-done-summary-"+look.language.Code()+"-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
