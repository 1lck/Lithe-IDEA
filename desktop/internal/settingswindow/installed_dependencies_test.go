package settingswindow

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/app"
)

// The overview names what a plugin depends on even when nothing is missing. The name leads to that
// plugin: to its details although the search left it out of the list, or to the store that installs it.
func TestInstalledOverviewLeadsToDependencies(t *testing.T) {
	const tables, charts, shipped = "dev.lithe.test.tables", "dev.lithe.test.charts", "dev.lithe.test.shipped"
	facts := []PluginFacts{
		{ID: tables, Name: "Tables", Version: "1.0.0"},
		{ID: "dev.lithe.test.themes", Name: "Themes", Version: "1.0.0", Dependencies: []core.PluginDependency{
			{ID: tables, Name: "Tables"}, {ID: charts, Name: "Charts"}, {ID: shipped, Name: "Shipped"}}},
	}
	listing := func(id string) marketplace.Snapshot {
		return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: id, Name: id}}}}
	}
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(i18n.English) }, Language: func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English, SystemDark: func() bool { return true },
		Marketplace:         func(context.Context) (marketplace.Snapshot, error) { return listing(charts), nil },
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) { return listing(shipped), nil },
		MarketplaceBundled:  listing(shipped).Index.Plugins,
		InstalledPlugins:    func() []PluginFacts { return facts },
		PluginState: func(id string) PluginState {
			installed := id != charts && id != shipped
			return PluginState{Installed: installed, Enabled: installed}
		},
	}), Values{Theme: "dark", Language: "en"})
	w.sess.page, w.pluginTab = pagePlugins, pluginTabInstalled
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the marketplace index", func() bool { return w.market.status == marketReady })
	show := func(id, query string) {
		w.pluginTab, w.installed.selected, w.installed.query = pluginTabInstalled, id, query
		w.inv.Invalidate()
		d.pump()
	}
	label := i18n.Shared(i18n.English, "desktop.plugins.dependency.label")
	show(tables, "")
	if d.text(label) {
		t.Fatal("a plugin without dependencies has a row for them")
	}
	show(facts[1].ID, "themes")
	if !d.text(label) {
		t.Fatal("the overview does not name the dependencies")
	}
	d.click("Tables")
	d.pump()
	if w.pluginTab != pluginTabInstalled || w.installed.selected != tables || w.installed.query != "" {
		t.Fatalf("an installed dependency leads to tab %d, plugin %q, search %q", w.pluginTab, w.installed.selected, w.installed.query)
	}
	for _, missing := range []struct {
		name, id string
		source   int
	}{{"Charts", charts, linkedSource}, {"Shipped", shipped, officialSource}} {
		show(facts[1].ID, "")
		d.click(missing.name)
		d.until("the listing of "+missing.name, func() bool { return w.market.status == marketReady && w.market.source == missing.source })
		if w.pluginTab != pluginTabMarketplace || w.market.selected != missing.id || w.market.linkedMissing() {
			t.Fatalf("%s leads to tab %d, plugin %q", missing.name, w.pluginTab, w.market.selected)
		}
	}
}

// A listing names what its plugin depends on before it is installed, and leads there: to the
// details of an installed plugin, or to the listing of one that is not, in whichever store has it.
func TestListingLeadsToDependencies(t *testing.T) {
	const themes, tables, charts, shipped = "dev.lithe.test.themes", "dev.lithe.test.tables", "dev.lithe.test.charts", "dev.lithe.test.shipped"
	community := marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{
		{ID: charts, Name: "Charts listing"},
		{ID: themes, Name: "Themes", Dependencies: []core.PluginDependency{
			{ID: tables, Name: "Tables"}, {ID: charts, Name: "Charts"}, {ID: shipped, Name: "Shipped"}}},
	}}}
	official := marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: shipped, Name: "Shipped listing"}}}}
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(i18n.English) }, Language: func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English, SystemDark: func() bool { return true },
		Marketplace:         func(context.Context) (marketplace.Snapshot, error) { return community, nil },
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) { return official, nil },
		MarketplaceBundled:  official.Index.Plugins,
		InstalledPlugins:    func() []PluginFacts { return []PluginFacts{{ID: tables, Name: "Tables", Version: "1.0.0"}} },
		PluginState:         func(id string) PluginState { return PluginState{Installed: id == tables, Enabled: id == tables} },
	}), Values{Theme: "dark", Language: "en"})
	w.sess.page = pagePlugins
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	show := func(id string) {
		w.showMarketplacePlugin(id)
		w.inv.Invalidate()
		d.until("the listing of "+id, func() bool {
			return w.market.status == marketReady && w.market.source == linkedSource && w.market.selected == id
		})
		d.pump()
	}
	label := i18n.Shared(i18n.English, "desktop.plugins.dependency.label")
	show(charts)
	if d.text(label) {
		t.Fatal("a listing without dependencies has a row for them")
	}
	for _, missing := range []struct {
		name, id string
		source   int
	}{{"Charts", charts, linkedSource}, {"Shipped", shipped, officialSource}} {
		show(themes)
		if !d.text(label) {
			t.Fatal("the listing does not name the dependencies")
		}
		d.click(missing.name)
		d.until("the listing of "+missing.name, func() bool {
			return w.market.status == marketReady && w.market.source == missing.source && w.market.selected == missing.id
		})
		if w.pluginTab != pluginTabMarketplace || w.market.linkedMissing() {
			t.Fatalf("%s leads to tab %d without its listing", missing.name, w.pluginTab)
		}
	}
	show(themes)
	d.click("Tables")
	d.until("the installed plugin", func() bool { return w.pluginTab == pluginTabInstalled && w.installed.selected == tables })
}
