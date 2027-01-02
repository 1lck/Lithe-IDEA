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

// BenchmarkProjectStructure paints the standalone window with a populated
// module tree and an actual provider form. Snapshot loading is outside the loop.
func BenchmarkProjectStructure(b *testing.B) {
	b.Run("Paint/1000modules", func(b *testing.B) {
		_, d := openLargeModuleTree(b)
		b.ReportAllocs()
		for b.Loop() {
			if err := d.driver.Paint(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Scroll/1000modules", func(b *testing.B) {
		_, d := openLargeModuleTree(b)
		r := d.hit("module0010").Bounds
		wheel := func(delta float32) {
			if err := d.driver.Scroll(gfx.ScrollEvent{X: r.X + r.Width/2, Y: r.Y + r.Height/2, DeltaY: delta, Precise: true}); err != nil {
				b.Fatal(err)
			}
		}
		wheel(240)
		if next := d.hit("module0010").Bounds; next.Y >= r.Y {
			b.Fatalf("module did not move up after scrolling, before %v, after %v", r, next)
		}
		delta := float32(-240)
		b.ReportAllocs()
		for b.Loop() {
			wheel(delta)
			delta = -delta
		}
	})
}

// BenchmarkLanguageServers exercises the virtual language list with the server form open.
func BenchmarkLanguageServers(b *testing.B) {
	open := func(b *testing.B) *windowDriver {
		source := newServerSource(b)
		source.files.Languages = nil
		for i := range 1000 {
			id := fmt.Sprintf("sample%04d", i)
			source.files.Languages = append(source.files.Languages, LanguageServerLanguage{ID: id, Name: id, FileName: "sample.txt"})
		}
		source.candidates["sample0000"] = "Sample Support"
		w, d := languageServersWindow(b, source)
		d.pump()
		if len(w.languageServers.order) != 1000 || !d.has("sample0010") || !d.has("Sample Support") {
			b.Fatal("the populated list and server form must both be visible")
		}
		return d
	}
	b.Run("Paint/1000languages", func(b *testing.B) {
		d := open(b)
		b.ReportAllocs()
		for b.Loop() {
			if err := d.driver.Paint(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Scroll/1000languages", func(b *testing.B) {
		d := open(b)
		r := d.hit("sample0010").Bounds
		wheel := func(delta float32) {
			if err := d.driver.Scroll(gfx.ScrollEvent{X: r.X + r.Width/2, Y: r.Y + r.Height/2, DeltaY: delta, Precise: true}); err != nil {
				b.Fatal(err)
			}
		}
		wheel(216)
		if next := d.hit("sample0010").Bounds; next.Y >= r.Y {
			b.Fatalf("language did not move up after scrolling, before %v, after %v", r, next)
		}
		delta := float32(-216)
		b.ReportAllocs()
		for b.Loop() {
			wheel(delta)
			delta = -delta
		}
	})
}
