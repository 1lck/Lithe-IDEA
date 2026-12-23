package settingswindow

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/vivaui/viva/gfx"
)

const (
	installedIconBrand  = "dev.lithe.test.installed-brand"
	installedIconPlain  = "dev.lithe.test.installed-plain"
	installedIconLocal  = "dev.lithe.test.installed-local"
	installedIconBrandA = "https://raw.githubusercontent.com/example/icons/0123456789abcdef0123456789abcdef01234567/brand.svg"
)

// installedIconWindow lists three installed plugins on the Installed tab: one the index gives an
// icon, one the index lists without an icon, and one the index does not list at all (a local
// package). load is what the page's icon reads call.
func installedIconWindow(load func(context.Context, string) (gfx.Icon, error)) *window {
	facts := []PluginFacts{
		{ID: installedIconBrand, Name: "Brand Icon", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk},
		{ID: installedIconPlain, Name: "Plain Plugin", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk},
		{ID: installedIconLocal, Name: "Local Package", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk},
	}
	address := installedIconBrandA
	w := newWindow(NewController(Options{
		Language:         func() i18n.Language { return i18n.English },
		Marketplace:      func(context.Context) (marketplace.Snapshot, error) { return marketplace.Snapshot{}, nil },
		InstalledPlugins: func() []PluginFacts { return facts },
		PluginState: func(string) PluginState {
			return PluginState{Installed: true, Version: "1.0.0", Enabled: true}
		},
		MarketplaceIcon: load,
	}), Values{})
	w.sess.page, w.pluginTab = pagePlugins, pluginTabInstalled
	w.market.apply(marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{
		{ID: installedIconBrand, Name: "Brand Icon", Icon: &address},
		{ID: installedIconPlain, Name: "Plain Plugin"},
	}}}, nil)
	return w
}

func compileTestIcon(string) (gfx.Icon, error) {
	return pluginicons.CompileSVG("marketplace.svg", []byte(marketTestSVG))
}

// The Installed tab drew letter avatars for every plugin, although the index (which the page
// already reads for updates and descriptions) names an SVG for most of them: it never asked the
// icon store, and it emptied the store on every frame.
func TestInstalledPluginsShowTheirMarketplaceSVGAndShareTheRead(t *testing.T) {
	var calls atomic.Int32
	w := installedIconWindow(func(_ context.Context, address string) (gfx.Icon, error) {
		calls.Add(1)
		if address != installedIconBrandA {
			t.Errorf("unexpected icon URL %q", address)
		}
		return compileTestIcon(address)
	})
	d := openWindow(t, w)
	if !d.text("BI") && calls.Load() == 0 {
		t.Fatal("the plugin with an index icon neither shows initials while loading nor starts its read")
	}
	waitForMarketIconFrame(d, "the SVG replacing the installed plugin's initials", func() bool { return !d.text("BI") })
	for range 3 {
		if err := d.driver.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	if !d.text("PP") || !d.text("LP") {
		t.Fatalf("a plugin without an index icon or without an index entry lost its initials: PP=%v LP=%v", d.text("PP"), d.text("LP"))
	}
	if d.text("BI") || calls.Load() != 1 {
		t.Fatalf("initials=%v reads=%d: the row and the header share one read, and later frames neither lose nor repeat it", d.text("BI"), calls.Load())
	}
}

// A PNG icon compiles to a bitmap without vector commands. The store must count it as drawable,
// or the plugin keeps its initials although the icon loaded.
func TestInstalledPluginsShowAPNGIcon(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	w := installedIconWindow(func(context.Context, string) (gfx.Icon, error) {
		return pluginicons.Compile("icon.png", data.Bytes())
	})
	d := openWindow(t, w)
	waitForMarketIconFrame(d, "the PNG replacing the installed plugin's initials", func() bool { return !d.text("BI") })
}

// The market tab and the Installed tab read the same URL once: switching between them keeps the
// compiled icon instead of emptying the store on one of the two.
func TestInstalledAndMarketTabsShareTheIconStore(t *testing.T) {
	var calls atomic.Int32
	w := installedIconWindow(func(_ context.Context, address string) (gfx.Icon, error) {
		calls.Add(1)
		return compileTestIcon(address)
	})
	d := openWindow(t, w)
	waitForMarketIconFrame(d, "the installed SVG", func() bool { return !d.text("BI") })
	w.pluginTab = pluginTabMarketplace
	waitForMarketIconFrame(d, "the market tab to paint the shared SVG", func() bool { return !d.text("BI") && d.text("PP") })
	w.pluginTab = pluginTabInstalled
	for range 2 {
		if err := d.driver.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	if d.text("BI") || calls.Load() != 1 {
		t.Fatalf("initials=%v reads=%d: the tabs must reuse one compiled icon", d.text("BI"), calls.Load())
	}
}

// Leaving the plugin page still releases the store, as before: the disk cache, not memory, is
// what survives it.
func TestInstalledIconsAreReleasedWhenTheWindowLeavesThePluginPage(t *testing.T) {
	w := installedIconWindow(func(_ context.Context, address string) (gfx.Icon, error) { return compileTestIcon(address) })
	d := openWindow(t, w)
	waitForMarketIconFrame(d, "the installed SVG", func() bool { return !d.text("BI") })
	if len(w.marketIcons.entries) == 0 {
		t.Fatal("the installed tab kept no icon in the store")
	}
	w.sess.page = pageGeneral
	if err := d.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if len(w.marketIcons.entries) != 0 {
		t.Fatalf("%d icons stayed in memory after leaving the plugin page", len(w.marketIcons.entries))
	}
}

// A plugin this client ships keeps its packaged icon on the Installed tab when the index the page
// read does not list it, or lists it without an icon.
func TestInstalledBundledPluginsFallBackToTheirPackagedIcon(t *testing.T) {
	w := installedIconWindow(func(_ context.Context, address string) (gfx.Icon, error) { return compileTestIcon(address) })
	plain, local := "test-bundled:plain", "test-bundled:local"
	w.market.bundled = []core.MarketplacePlugin{
		{ID: installedIconPlain, Name: "Plain Plugin", Bundled: true, Icon: &plain},
		{ID: installedIconLocal, Name: "Local Package", Bundled: true, Icon: &local},
	}
	d := openWindow(t, w)
	waitForMarketIconFrame(d, "the packaged icons", func() bool { return !d.text("PP") && !d.text("LP") })
}
