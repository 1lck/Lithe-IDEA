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
	open     bool
	status   marketStatus
	request  int
	fetch    *ui.EffectState[serverCatalog, int]
	catalog  serverCatalog
	upstream serverReleases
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
	if r := &s.upstream; r.status == marketLoading {
		ui.Effect(r.fetch, r.request)
	}
	if dialog := s.upstream.dialog; dialog != nil && dialog.running {
		ui.Effect(dialog.effect, dialog.attempt)
	}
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
	hasReleases := w.serverReleaseRows(language, row)
	hasPlugins := false
	pluginHeading := func() {
		if !hasPlugins {
			ui.Text(i18n.Shared(language, "desktop.languageServers.pluginOffers")).FontSize(buildSmall).Color(w.bp.sub).PadTop(6).PadLeft(8)
			hasPlugins = true
		}
	}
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
				pluginHeading()
				ui.Key("disabled:" + fact.ID)
				if w.serverPackageButton(row, fact.ID, installedName(fact), fact.Version, "", i18n.Shared(language, "desktop.marketplace.enable")) {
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
				pluginHeading()
				ui.Key("offer:" + plugin.ID)
				icon := ""
				if plugin.Icon != nil {
					icon = *plugin.Icon
				}
				if w.serverPackageButton(row, plugin.ID, plugin.Name, offeredVersion(plugin), icon, i18n.Shared(language, "desktop.languageServers.installPlugin")) {
					w.startMarketplaceInstall(plugin)
				}
			}
		}
		if !hasPlugins && !hasReleases {
			ui.Wrap(i18n.Shared(language, "desktop.languageServers.noDownloads")).PadX(8).FontSize(buildSmall).Color(w.bp.sub)
		}
	}
}

// A bundled server version is known only for the exact package in the release catalog.
func (w *window) serverPackageButton(row LanguageServerLanguage, id, name, version, icon, action string) bool {
	label := name
	serverVersion := ""
	if offer, ok := w.languageServers.downloads.upstream.pluginOffer(row.ID, id, version); ok {
		label, serverVersion = offer.Name, offer.Plugin.ServerVersion
		if offer.Icon != "" {
			icon = offer.Icon
		}
	}
	pressed := false
	ui.Row().FillWidth().MinWidth(0).Height(44).PadX(8).Gap(8).Items(ui.Center).Children(func() {
		w.serverLogo(icon, row)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row().FillWidth().MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
				ui.Text(label).FontSize(buildFont).Color(w.bp.text).Shrink(1).MinWidth(0).Ellipsis()
				if serverVersion != "" {
					ui.Text(serverVersion).FontSize(buildSmall).Color(w.bp.sub)
				}
			})
			if label != name {
				ui.Text(name).FontSize(buildTiny).Color(w.bp.sub).Ellipsis()
			}
		})
		pressed = ui.Button(action).Outline().Small().Disabled(w.install != nil).Clicked() && w.install == nil
	})
	return pressed
}
