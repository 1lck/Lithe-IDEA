package settingswindow

import (
	"context"
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/app"
)

const linkMissingPlugin = "dev.lithe.test.missing"

// A plugin a link names stays selected when the store's index lacks it, so the detail can say so
// instead of showing another plugin; once the user picks another, a refresh treats it as usual.
func TestMarketplaceLinkKeepsAMissingPluginSelected(t *testing.T) {
	const first, second = "dev.lithe.test.first", "dev.lithe.test.second"
	m := newMarketplaceState(nil)
	m.apply(indexOf(first, second), nil)
	m.showLinked(second)
	if m.selected != second || m.linkedMissing() {
		t.Fatalf("linked listing = %q, missing %v", m.selected, m.linkedMissing())
	}

	m.showLinked(linkMissingPlugin)
	m.apply(indexOf(first, second), nil)
	if m.selected != linkMissingPlugin || !m.linkedMissing() {
		t.Fatalf("missing linked plugin = %q, missing %v", m.selected, m.linkedMissing())
	}

	m.selected = first
	if m.linkedMissing() {
		t.Fatal("a plugin the user chose was reported missing")
	}
	m.apply(indexOf(second), nil)
	if m.selected != second {
		t.Fatalf("refresh after the user chose another plugin selected %q", m.selected)
	}
}

// A link opens the plugin page on the community store's listing of its plugin, scrolled to its
// row; a later link to an open window switches back from another store, and one the store does
// not list says so.
func TestMarketplaceLinkOpensTheCommunityListing(t *testing.T) {
	plugins := make([]core.MarketplacePlugin, 60)
	for i := range plugins {
		plugins[i] = core.MarketplacePlugin{ID: fmt.Sprintf("dev.lithe.test.p%02d", i), Name: fmt.Sprintf("Plugin %d", i)}
	}
	const row = 55
	linked := plugins[row].ID
	w := newWindow(NewController(Options{
		Language: func() i18n.Language { return i18n.English },
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: plugins}}, nil
		},
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) {
			return indexOf("dev.lithe.test.official"), nil
		},
	}), Values{MarketplaceQuery: new("unrelated"), MarketplacePlugin: &linked})
	w.sess.page = pagePlugins
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the linked plugin's row", func() bool {
		_, shown := d.pluginRows()[row]
		return w.market.status == marketReady && shown
	})
	if w.pluginTab != pluginTabMarketplace || w.marketQuery != "" || w.market.source != linkedSource || w.market.selected != linked {
		t.Fatalf("link opened tab %d, query %q, source %d, plugin %q", w.pluginTab, w.marketQuery, w.market.source, w.market.selected)
	}

	w.market.chooseSource(1)
	d.until("the official index", func() bool { return w.market.status == marketReady && w.market.source == 1 })
	w.requestMarketplacePlugin(linkMissingPlugin)
	missing := i18n.SharedFormat(i18n.English, "desktop.marketplace.linkedPluginMissing", map[string]string{"plugin": linkMissingPlugin})
	d.until("the missing plugin's notice", func() bool { return d.text(missing) })
	if w.market.source != linkedSource || w.market.selected != linkMissingPlugin {
		t.Fatalf("missing link shows source %d, plugin %q", w.market.source, w.market.selected)
	}
}
