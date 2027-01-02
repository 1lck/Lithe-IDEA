package settingswindow

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/ui"
)

// serverDownloads reads the community catalog once, independently of the source and
// search selected in Plugins. Only a confirmed install downloads a package.
type serverDownloads struct {
	open    bool
	status  marketStatus
	request int
	fetch   *ui.EffectState[serverCatalog, int]
	catalog serverCatalog
}

type serverCatalog map[string][]core.MarketplacePlugin

func (s *serverDownloads) bind(fetch func(context.Context) (marketplace.Snapshot, error)) {
	s.fetch = ui.NewEffect[serverCatalog, int](func(ctx context.Context) (serverCatalog, error) {
		snapshot, err := fetch(ctx)
		if err != nil {
			return nil, err
		}
		return indexServerOffers(snapshot.Index.Plugins), nil
	})
}

// The index has a capability set per version, but no language IDs. Use exact
// tags and name tokens to suggest packages. Only installed manifests can add
// actual providers. Keep punctuation in language names such as C++ and C#.
func indexServerOffers(plugins []core.MarketplacePlugin) serverCatalog {
	catalog := make(serverCatalog)
	for _, plugin := range plugins {
		if plugin.Unreviewed || plugin.Availability.Status != "available" {
			continue
		}
		offered := offeredVersion(plugin)
		if !slices.ContainsFunc(plugin.Versions, func(version core.MarketplaceVersion) bool {
			_, provides := version.Requires["languageServers"]
			return version.Version == offered && provides
		}) {
			continue
		}
		tokens := strings.FieldsFunc(plugin.Name, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune("/&,()", r)
		})
		seen := make(map[string]bool)
		for _, token := range append(tokens, plugin.Tags...) {
			key := strings.ToLower(token)
			if !seen[key] {
				catalog[key] = append(catalog[key], plugin)
				seen[key] = true
			}
		}
	}
	return catalog
}

func (s *serverDownloads) take(report func(error)) {
	if s.status != marketLoading {
		return
	}
	catalog, err, ok := s.fetch.Take()
	if !ok {
		return
	}
	if err != nil {
		s.status = marketFailed
		if report != nil {
			report(err)
		}
		return
	}
	s.status, s.catalog = marketReady, catalog
}

func (s *serverDownloads) declare() {
	if s.status == marketLoading {
		ui.Effect(s.fetch, s.request)
	}
}

// serverCommandStatus uses the same command lookup and install dialog as the
// Installed tab, including managed archives and toolchain-backed installers.
func (w *window) serverCommandStatus(language i18n.Language, id string, server core.ListedServer) {
	missing, ok := missingFor(w.commands.want(server.PluginID), PluginCapability{Kind: CapabilityLanguageServer, ID: id})
	if ok {
		w.commandMissingStatus(language, PluginFacts{ID: server.PluginID, Name: server.DisplayName}, missing)
	}
}

// A disabled local package can be enabled even without a marketplace connection.
func (w *window) serverSupport(language i18n.Language, row LanguageServerLanguage) {
	hasDisabled := false
	opts := w.ctrl.opts
	if opts.InstalledPlugins != nil && opts.SetPluginEnabled != nil {
		for _, fact := range opts.InstalledPlugins() {
			if !slices.ContainsFunc(fact.Capabilities, func(c PluginCapability) bool {
				return c.Kind == CapabilityLanguageServer && c.ID == row.ID
			}) {
				continue
			}
			state := w.pluginState(fact.ID)
			if state.Installed && !state.Enabled {
				hasDisabled = true
				ui.Key("disabled:" + fact.ID)
				if w.serverPackageButton(installedName(fact), fact.Version, i18n.Shared(language, "desktop.marketplace.enable")) {
					opts.SetPluginEnabled(fact.ID, true)
				}
			}
		}
	}
	s := &w.languageServers.downloads
	if s.fetch == nil {
		return
	}
	if s.status == marketIdle {
		s.request++
		s.status = marketLoading
	}
	switch s.status {
	case marketLoading:
		ui.Text(i18n.Shared(language, "native.loading")).FontSize(buildSmall).Color(w.bp.sub)
	case marketFailed:
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(language, "native.pluginMarketplaceIsNotAvailable")).Color(w.bp.sub).FontSize(buildSmall).Shrink(1).Ellipsis()
			if ui.Button(i18n.Shared(language, "ui.retry")).Outline().Small().Clicked() {
				s.request++
				s.status = marketLoading
			}
		})
	case marketReady:
		keys := []string{row.ID, strings.ToLower(row.Name)}
		seen := make(map[string]bool)
		for _, key := range slices.Compact(keys) {
			for _, plugin := range s.catalog[key] {
				if seen[plugin.ID] || w.marketOfferFor(plugin) != offerInstall {
					continue
				}
				seen[plugin.ID] = true
				ui.Key("offer:" + plugin.ID)
				ui.Column().FillWidth().MinWidth(0).Gap(2).Children(func() {
					if w.serverPackageButton(plugin.Name, offeredVersion(plugin), i18n.Shared(language, "native.download")) {
						w.startMarketplaceInstall(plugin)
					}
					if detail := w.marketDescription(plugin); detail != "" {
						ui.Wrap(detail).PadX(8).FontSize(buildSmall).Color(w.bp.sub)
					}
				})
			}
		}
		if !hasDisabled && len(seen) == 0 {
			ui.Wrap(i18n.Shared(language, "desktop.languageServers.noDownloads")).PadX(8).FontSize(buildSmall).Color(w.bp.sub)
		}
	}
}

func (w *window) serverPackageButton(name, version, action string) bool {
	pressed := false
	ui.Row().FillWidth().MinWidth(0).Height(32).PadX(8).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(name).FontSize(buildFont).Color(w.bp.text).Shrink(1).MinWidth(0).Ellipsis()
		ui.Text(version).FontSize(buildSmall).Color(w.bp.sub).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
		pressed = ui.Button(action).Primary().Small().Disabled(w.install != nil).Clicked() && w.install == nil
	})
	return pressed
}
