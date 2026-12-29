package settingswindow

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

const (
	unreviewedPlugin = "io.github.example.quill"
	reviewedPlugin   = "io.github.example.paper"
)

// unreviewedListings is a store with one reviewed plugin and a newer unreviewed one.
func unreviewedListings() marketplace.Snapshot {
	listing := func(id, name, date string, unreviewed bool) core.MarketplacePlugin {
		return core.MarketplacePlugin{
			ID: id, Name: name, Author: "Fixture", Description: "Works with fixtures.", License: "MIT",
			Repository: "https://github.com/example/" + name, Tags: []string{"fixture"},
			LatestVersion: "2.0.0", LatestReleaseDate: date, Unreviewed: unreviewed,
			Availability: core.MarketplaceAvailability{Status: "available", Version: "2.0.0", ReleaseDate: date},
			Versions:     []core.MarketplaceVersion{{Version: "2.0.0"}, {Version: "1.0.0"}},
		}
	}
	return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{
		listing(reviewedPlugin, "Paper Tools", "2026-11-01", false),
		listing(unreviewedPlugin, "Quill Tools", "2026-12-20", true),
	}}}
}

func unreviewedWindow(language i18n.Language, install func(core.MarketplacePlugin, PluginInstallFeedback)) *window {
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(language) }, Language: func() i18n.Language { return language },
		SystemLanguage: language,
		Marketplace:    func(context.Context) (marketplace.Snapshot, error) { return unreviewedListings(), nil },
		InstalledPlugins: func() []PluginFacts {
			return []PluginFacts{{ID: "io.github.example.ink", Name: "Ink Tools", Vendor: "Fixture", Version: "1.0.0", Source: PluginSourceMarketplace, Unreviewed: true}}
		},
		InstallPlugin: install,
	}), Values{Language: language.Code()})
	w.sess.page, w.pluginTab = pagePlugins, pluginTabMarketplace
	return w
}

func shownIDs(m *marketplaceState) []string {
	ids := []string{}
	for _, row := range m.rows() {
		ids = append(ids, m.snapshot.Index.Plugins[row].ID)
	}
	return ids
}

// showsUnbroken reports whether the frame holds value, however it wraps. Chinese breaks without a
// space, so spaces are left out of the comparison.
func (d *windowDriver) showsUnbroken(value string) bool {
	var shown strings.Builder
	for _, label := range d.driver.Snapshot().Labels {
		shown.WriteString(strings.ReplaceAll(label.Value, " ", ""))
	}
	return strings.Contains(shown.String(), strings.ReplaceAll(value, " ", ""))
}

// installSelected presses Install in the detail, which is right of the ones in the list, and lets
// the dialog settle.
func (d *windowDriver) installSelected(language i18n.Language) {
	d.t.Helper()
	button := d.hit(i18n.Shared(language, "desktop.marketplace.install"))
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.Label == button.Label && !hit.IsLabel && hit.Bounds.X > button.Bounds.X {
			button = hit
		}
	}
	d.clickHit(button)
	if err := d.driver.Advance(time.Second); err != nil {
		d.t.Fatal(err)
	}
	d.pump()
}

func TestUnreviewedPluginsAreListedAfterReviewedOnes(t *testing.T) {
	w := unreviewedWindow(i18n.English, nil)
	d := openWindow(t, w)
	d.until("the listings", func() bool { return w.market.status == marketReady && !w.market.active })
	want := []string{reviewedPlugin, unreviewedPlugin}
	for name, order := range map[string]int{"name": marketSortName, "updated": marketSortUpdated} {
		w.market.sort = order
		if got := shownIDs(w.market); !slices.Equal(got, want) {
			t.Errorf("by %s: %v, want %v", name, got, want)
		}
	}
}

// The community store is read first, so without this rule anyone could take the place of a
// plugin that another source lists.
func TestAllSourcesPreferAReviewedPlugin(t *testing.T) {
	source := func(plugins ...core.MarketplacePlugin) namedRun {
		return namedRun{run: func(context.Context) (marketResult, error) {
			return marketResult{snapshot: marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: plugins}}}, nil
		}}
	}
	result, err := aggregateRun([]namedRun{
		source(core.MarketplacePlugin{ID: "taken", Name: "copy", Unreviewed: true}, core.MarketplacePlugin{ID: "free", Name: "only", Unreviewed: true}),
		source(core.MarketplacePlugin{ID: "taken", Name: "original"}),
	})(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, plugin := range result.snapshot.Index.Plugins {
		names = append(names, plugin.Name)
	}
	if want := []string{"original", "only"}; !slices.Equal(names, want) {
		t.Fatalf("plugins = %v, want %v", names, want)
	}
}

func TestUnreviewedPluginWarnsBeforeEveryInstallStep(t *testing.T) {
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		words := func(key string) string { return i18n.Shared(language, key) }
		for _, id := range []string{unreviewedPlugin, reviewedPlugin} {
			t.Run(language.Code()+" "+id, func(t *testing.T) {
				var feedback PluginInstallFeedback
				w := unreviewedWindow(language, func(_ core.MarketplacePlugin, install PluginInstallFeedback) { feedback = install })
				d := openWindow(t, w)
				d.until("the listings", func() bool { return w.market.status == marketReady && !w.market.active })
				w.market.selected = id
				d.pump()
				warned := func(step, key string) {
					t.Helper()
					if got := d.showsUnbroken(words(key)); got != (id == unreviewedPlugin) {
						t.Errorf("%s: warning shown = %v", step, got)
					}
				}
				warned("detail", "desktop.marketplace.unreviewedListing")

				d.installSelected(language)
				warned("download", "desktop.marketplace.unreviewedInstall")
				d.click(words("native.download"))
				if err := d.driver.Advance(time.Second); err != nil {
					t.Fatal(err)
				}
				decision := pluginReviewDecision(t, w, feedback, plugintrust.Review{Permissions: []string{"example.read"}}, false)
				d.until("the permissions", func() bool { return d.text("example.read") })
				warned("review", "desktop.marketplace.unreviewedInstall")
				d.click(words("desktop.marketplace.confirmInstall"))
				expectPluginDecision(t, decision, true)
				feedback.Finish(false)
				d.pump()
			})
		}
	}
}

func TestInstalledPluginKeepsItsUnreviewedMark(t *testing.T) {
	w := unreviewedWindow(i18n.English, nil)
	w.pluginTab = pluginTabInstalled
	d := openWindow(t, w)
	d.pump()
	for _, key := range []string{"desktop.marketplace.unreviewed", "desktop.marketplace.unreviewedInstalled"} {
		if !d.showsUnbroken(i18n.Shared(i18n.English, key)) {
			t.Errorf("the installed tab lacks %s", key)
		}
	}
	if d.text(i18n.Shared(i18n.English, "native.community")) {
		t.Error("an unreviewed plugin is also marked as a community one")
	}
}
