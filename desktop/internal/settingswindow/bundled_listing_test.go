package settingswindow

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

const (
	describedPlugin = "dev.lithe.test.described"
	plainPlugin     = "dev.lithe.test.plain"
)

// describedListings are two plugins shipped with the client: one that introduces itself in two
// languages, and one whose module gives no listing.
func describedListings() []core.MarketplacePlugin {
	home := "https://example.com/described"
	offered := core.MarketplaceAvailability{Status: "available", Version: "1.0.0"}
	return []core.MarketplacePlugin{
		{
			ID: describedPlugin, Name: "Described Tools", Author: "Fixture", Bundled: true, LatestVersion: "1.0.0", Availability: offered,
			Description: "Compares fixtures.", LocalizedDescriptions: map[string]string{"zh-Hans": "对比测试数据。"},
			Overview:           "## What it does\n\n- Lists **every** fixture\n- Opens [the guide](https://example.com/guide)\n\n## Getting started\n\n1. Open a project\n2. Choose `Described Tools`",
			LocalizedOverviews: map[string]string{"zh-Hans": "## 能做什么\n\n- 列出**全部**测试数据\n- 打开[使用说明](https://example.com/guide)\n\n## 开始使用\n\n1. 打开项目\n2. 选择 `Described Tools`"},
			Tags:               []string{"fixture", "compare"}, License: "Apache-2.0", Homepage: &home, Experimental: true,
		},
		{ID: plainPlugin, Name: "Plain Tools", Author: "Fixture", Bundled: true, LatestVersion: "1.0.0", Availability: offered},
	}
}

// describedWindow is the plugin page of a client that ships describedListings, both installed,
// while no index lists them. official are the rows the official source answers with instead.
func describedWindow(language i18n.Language, open func(string), official ...core.MarketplacePlugin) *window {
	empty := func(context.Context) (marketplace.Snapshot, error) { return marketplace.Snapshot{}, nil }
	remote := func(context.Context) (marketplace.Snapshot, error) {
		return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: official}}, nil
	}
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(language) }, Language: func() i18n.Language { return language },
		SystemLanguage: language, Marketplace: empty, MarketplaceOfficial: remote,
		MarketplaceBundled: describedListings(),
		InstalledPlugins: func() []PluginFacts {
			return []PluginFacts{
				{ID: describedPlugin, Name: "Described Tools", Vendor: "Fixture", Version: "1.0.0", Source: PluginSourceBundled},
				{ID: plainPlugin, Name: "Plain Tools", Vendor: "Fixture", Version: "1.0.0", Source: PluginSourceBundled},
			}
		},
		PluginState: func(string) PluginState { return PluginState{Installed: true, Version: "1.0.0", Enabled: true} },
		OpenURL:     open,
	}), Values{Language: language.Code()})
	w.sess.page = pagePlugins
	return w
}

// The detail of a plugin shipped with the client was a name and a version over an empty pane.
func TestMarketplaceDetailIntroducesABundledPlugin(t *testing.T) {
	for _, look := range []struct {
		language                     i18n.Language
		description, heading, absent string
	}{
		{i18n.English, "Compares fixtures.", "What it does", "能做什么"},
		{i18n.Chinese, "对比测试数据。", "能做什么", "What it does"},
	} {
		var opened []string
		w := describedWindow(look.language, func(address string) { opened = append(opened, address) })
		w.pluginTab = pluginTabMarketplace
		w.market.chooseSource(1)
		d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1400, 900 })
		d.until("the official catalog", func() bool { return w.market.status == marketReady && !w.market.active })
		d.pump()
		for _, want := range []string{look.description, look.heading, "Apache-2.0", "compare"} {
			if !d.textContaining(want) {
				t.Fatalf("the detail lacks %q", want)
			}
		}
		if d.textContaining(look.absent) {
			t.Fatalf("the detail shows %q in the wrong language", look.absent)
		}
		d.click(i18n.Shared(look.language, "native.homepage"))
		if len(opened) != 1 || opened[0] != "https://example.com/described" {
			t.Fatalf("the homepage opened %q", opened)
		}
		d.click("Plain Tools")
		d.pump()
		if w.market.selected != plainPlugin {
			t.Fatalf("the row chose %q", w.market.selected)
		}
		if d.textContaining(look.heading) || d.textContaining(look.description) {
			t.Fatal("a plugin without a listing shows another one's introduction")
		}
	}
}

// The Installed tab repeated the name as the description of a shipped plugin, because it looked
// only in the index the page had read.
func TestInstalledOverviewIntroducesABundledPlugin(t *testing.T) {
	w := describedWindow(i18n.English, func(string) {})
	w.installed.selected = describedPlugin
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1400, 900 })
	d.until("the marketplace index", func() bool { return w.market.status == marketReady })
	d.pump()
	for _, want := range []string{"Compares fixtures.", "What it does"} {
		if !d.textContaining(want) {
			t.Fatalf("the overview lacks %q", want)
		}
	}
	d.hit(i18n.Shared(i18n.English, "native.homepage"))
	d.click("Plain Tools")
	d.pump()
	if w.installed.selected != plainPlugin {
		t.Fatalf("the row chose %q", w.installed.selected)
	}
	if d.textContaining("Compares fixtures.") || d.textContaining("What it does") {
		t.Fatal("a plugin without a listing shows another one's introduction")
	}
}

// The label stands in the row and in the header of the plugin that asks for it, on both tabs, and
// a newer official row from the index, which cannot carry the flag, does not drop it.
func TestExperimentalLabelFollowsTheShippedListing(t *testing.T) {
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		for _, tab := range []struct {
			name   string
			market bool
			remote bool
		}{{"installed", false, false}, {"marketplace", true, false}, {"newer official row", true, true}} {
			t.Run(language.Code()+"/"+tab.name, func(t *testing.T) {
				var official []core.MarketplacePlugin
				if tab.remote {
					newer := describedListings()[0]
					newer.Bundled, newer.Experimental, newer.LatestVersion, newer.Availability.Version = false, false, "2.0.0", "2.0.0"
					official = append(official, newer)
				}
				w := describedWindow(language, func(string) {}, official...)
				w.installed.selected = plainPlugin
				if tab.market {
					w.pluginTab = pluginTabMarketplace
					w.market.chooseSource(1)
				}
				d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1400, 900 })
				d.until("the plugins", func() bool { return w.market.status == marketReady && !w.market.active })
				if tab.remote {
					d.until("the newer row", func() bool { return d.textContaining("2.0.0") })
				}
				d.click("Plain Tools")
				d.pump()
				label, help := i18n.Shared(language, "desktop.experimental.label"), i18n.Shared(language, "desktop.experimental.help")
				row, ok := d.painted(label)
				if !ok {
					t.Fatal("the experimental plugin's row has no label")
				}
				if d.has(label) {
					t.Fatal("the plain plugin's header is labeled")
				}
				// The row's label is part of the row: pressing it chooses the plugin.
				d.clickHit(gfx.Hit{Bounds: row})
				d.pump()
				selected := w.installed.selected
				if tab.market {
					selected = w.market.selected
				}
				if selected != describedPlugin {
					t.Fatalf("pressing the label chose %q", selected)
				}
				if tip := d.hit(label).Hint; tip != help {
					t.Fatalf("the header's label explains %q", tip)
				}
			})
		}
	}
}
