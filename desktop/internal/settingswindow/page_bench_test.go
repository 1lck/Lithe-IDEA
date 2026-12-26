package settingswindow

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/gfx"
)

// BenchmarkSettingsInstalledIconReopen measures returning to Installed after the first icon load.
func BenchmarkSettingsInstalledIconReopen(b *testing.B) {
	var reads atomic.Int64
	w := installedIconWindow(func(_ context.Context, address string) (gfx.Icon, error) {
		reads.Add(1)
		return compileTestIcon(address)
	})
	d := openWindow(b, w)
	ready := func() bool { return d.text("PP") && !d.text("BI") }
	waitForMarketIconFrame(d, "the initial installed icon", ready)
	if reads.Load() == 0 {
		b.Fatal("the installed icon was never read")
	}
	reads.Store(0)
	b.ReportAllocs()
	for b.Loop() {
		w.sess.page = pageGeneral
		if err := d.driver.Paint(); err != nil {
			b.Fatal(err)
		}
		w.sess.page = pagePlugins
		if err := d.driver.Paint(); err != nil {
			b.Fatal(err)
		}
		if !ready() {
			waitForMarketIconFrame(d, "the installed icon after reopening", ready)
		}
	}
	b.ReportMetric(float64(reads.Load())/float64(b.N), "icon-reads/op")
}

// BenchmarkSettingsPagePaint measures a full frame of the settings window's larger pages. The
// Plugins page lists 200 plugins, in the marketplace and installed.
func BenchmarkSettingsPagePaint(b *testing.B) {
	const plugins = 200
	var facts []PluginFacts
	var index core.MarketplaceIndex
	for i := range plugins {
		id, name := fmt.Sprintf("dev.lithe.test.plugin%03d", i), fmt.Sprintf("Plugin %03d", i)
		facts = append(facts, PluginFacts{ID: id, Name: name, Vendor: "Test", Version: "1.0.0", Source: PluginSourceMarketplace})
		index.Plugins = append(index.Plugins, core.MarketplacePlugin{ID: id, Name: name, LatestVersion: "1.0.0",
			Availability: core.MarketplaceAvailability{Status: "available", Version: "1.0.0"}, Versions: []core.MarketplaceVersion{{Version: "1.0.0"}}})
	}
	for _, page := range []struct {
		name  string
		page  pageID
		shows string
	}{
		{"general", pageGeneral, ""}, {"editor", pageEditor, ""}, {"fonts", pageFonts, ""},
		{"keymap", pageKeymap, ""}, {"plugins", pagePlugins, "Plugin 000"},
	} {
		b.Run(page.name, func(b *testing.B) {
			w := newWindow(NewController(Options{
				Language: func() i18n.Language { return i18n.English },
				Marketplace: func(context.Context) (marketplace.Snapshot, error) {
					return marketplace.Snapshot{Index: index}, nil
				},
				InstalledPlugins: func() []PluginFacts { return facts },
				PluginState: func(string) PluginState {
					return PluginState{Installed: true, Version: "1.0.0", Enabled: true}
				},
			}), Values{})
			w.sess.page = page.page
			d := openWindow(b, w)
			d.pump()
			texts := d.driver.Snapshot().Texts
			shown := page.shows == "" && len(texts) > 10
			for _, text := range texts {
				shown = shown || page.shows != "" && text.Value == page.shows
			}
			if !shown {
				b.Fatalf("the page did not show its content: %d texts", len(texts))
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := d.driver.Paint(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
