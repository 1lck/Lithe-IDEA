package settingswindow

import (
	"errors"
	"hash/fnv"
	"slices"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var openPluginPackageFiles = app.OpenFiles

// The plugin page is laid out as the macOS client's is, which follows IntelliJ IDEA's
// plugin manager: a header with the Marketplace and Installed tabs and a gear menu for
// the plugin repositories and disk installs, then a list beside the selected plugin.
// The gear menu only manages where plugins come from; each tab keeps its own list,
// search and detail.

const (
	marketListWidth = 320
	// marketRowHeight is the height of a plugin in the marketplace list.
	marketRowHeight = 50
	// marketMinWidth and marketMaxWidth bound the plugin list's width, and marketMinDetail
	// is what the detail beside it keeps.
	marketMinWidth  = 200
	marketMaxWidth  = 520
	marketMinDetail = 160
	// marketSplitterWidth is the thickness of the divider between the list and the detail.
	marketSplitterWidth = 8
	// pluginHeaderHeight is the height of the page's header with the tabs.
	pluginHeaderHeight = 42
)

// The tabs of the plugin page. Installed is first in value because a window opens on
// it; the header shows Marketplace first, as the macOS client does.
const (
	pluginTabInstalled = iota
	pluginTabMarketplace
)

func (w *window) marketLanguage() i18n.Language {
	language := i18n.English
	if w.ctrl.opts.Language != nil {
		language = w.ctrl.opts.Language()
	}
	return language
}

// marketSourceLabel is the words of source.
func (w *window) marketSourceLabel(source int) string {
	switch {
	case source == 1:
		return i18n.Shared(w.marketLanguage(), "desktop.marketplace.officialSource")
	case source == 2:
		return i18n.Shared(w.marketLanguage(), "desktop.marketplace.installedSource")
	case source == w.market.aggregateSource():
		return i18n.Shared(w.marketLanguage(), "native.allRepositories")
	case source >= marketFixedSources && source-marketFixedSources < len(w.market.custom):
		return w.market.custom[source-marketFixedSources]
	}
	return i18n.Shared(w.marketLanguage(), "desktop.marketplace.communitySource")
}

// marketplacePage declares the plugin page: the header with its tabs, then the open tab.
// The marketplace index is read whichever tab is open, because the Installed tab finds
// updates, descriptions and repositories in it.
func (w *window) marketplacePage() {
	m := w.market
	w.marketShown = true
	if m.status == marketIdle {
		m.start()
	} else if w.marketRecheck {
		// Entering the page again or raising the window shows what the store has now, without
		// hiding the plugins already shown while it is read.
		m.refreshIfStale()
	}
	w.marketRecheck = false
	language := w.marketLanguage()
	ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		w.pluginHeader(language)
		ui.Row().FillWidth().Height(1).Shrink(0).Background(w.pal.line)
		// Both tabs read the same catalog. Associate the cache with it before either tab loads an icon.
		if w.marketIcons.catalog != m.search.catalog {
			w.marketIcons.reset(m.search.catalog)
		}
		if w.pluginTab == pluginTabMarketplace {
			w.marketSearch()
			w.pluginColumns(language, func() { w.marketSidebar(language) }, func() { w.marketDetail(language) })
		} else {
			// The Installed tab draws the same index icons, so it keeps the store as it is: the
			// store is keyed by URL and bounded, and leaving the plugin page releases it.
			w.installedColumns(language)
		}
	})
	w.repositoriesModal(language)
	w.nativeExecutionModal(language)
	w.uninstallModal(language)
}

// marketSearch hands the search text to Core's ranking while the index is shown.
func (w *window) marketSearch() {
	m := w.market
	if m.status != marketReady || m.search.rank == nil {
		return
	}
	query := w.marketQuery
	if !m.search.known || m.search.query != query {
		m.list.ScrollTo(0, ui.ListStart)
	}
	m.search.update(query)
	if m.search.tooLong {
		m.selected = ""
	}
	if m.search.empty && m.selected == "" && len(m.snapshot.Index.Plugins) > 0 {
		m.selected = m.snapshot.Index.Plugins[0].ID
	}
}

// pluginHeader is the page's title, the two tabs between flexible spaces and the gear menu.
func (w *window) pluginHeader(language i18n.Language) {
	ui.Row().FillWidth().Height(pluginHeaderHeight).Shrink(0).PadX(16).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(titleOf(&w.text.Settings, pagePlugins)).FontSize(13).Weight(gfx.WeightSemibold).Color(w.pal.text)
		ui.Spacer()
		w.pluginTabButton(pluginTabMarketplace, i18n.Shared(language, "native.marketplace"))
		w.pluginTabButton(pluginTabInstalled, i18n.Shared(language, "native.installed"))
		ui.Spacer()
		w.pluginMenu(language)
	})
}

// pluginTabButton is one tab of the header: its words on the selection's fill while it is
// open, in the secondary color otherwise.
func (w *window) pluginTabButton(tab int, label string) {
	ui.KeyInt(tab)
	chosen := w.pluginTab == tab
	button := ui.Row().Shrink(0).PadX(12).PadY(7).Radius(7).Items(ui.Center).
		HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleTab, Cursor: gfx.PointerCursorHand, Selected: chosen})
	color := w.pal.muted
	if chosen {
		button = button.Background(w.pal.selection)
		color = w.pal.text
	} else {
		button = button.Hover(ui.Look{}.Background(w.pal.hover))
	}
	button.Children(func() {
		ui.Text(label).FontSize(13).Color(color)
	})
	if button.Clicked() {
		w.pluginTab = tab
	}
}

// pluginMenu is the gear of the header: managing and refreshing the plugin repositories,
// and installing a package from disk.
func (w *window) pluginMenu(language i18n.Language) {
	label := i18n.Shared(language, "desktop.pluginSettings.title")
	gear := ui.Button(label).Icon(icons.Settings).IconOnly().Ghost().Size(26, 26).Tooltip(label)
	if gear.Clicked() {
		w.pluginMenuOpen = !w.pluginMenuOpen
	}
	ui.Menu(gear, &w.pluginMenuOpen, func(menu *ui.MenuItems) {
		menu.WidthRange(220, 320)
		if w.ctrl.opts.SetMarketplaceSources != nil && menu.Item(i18n.Shared(language, "native.managePluginRepositories")).Clicked() {
			ui.After(func() { w.repositoriesOpen = true })
		}
		if menu.Item(i18n.Shared(language, "native.refreshPluginRepositories")).Clicked() {
			ui.After(w.refreshMarket)
		}
		if w.ctrl.opts.SetAutoUpdatePlugins != nil {
			menu.Separator()
			if w.sess.values.AutoUpdatePlugins {
				if menu.Item(i18n.Shared(language, "desktop.marketplace.disableAutoUpdates")).Clicked() {
					ui.After(func() {
						w.sess.values.AutoUpdatePlugins = false
						w.ctrl.opts.SetAutoUpdatePlugins(false)
					})
				}
			} else if menu.Item(i18n.Shared(language, "desktop.marketplace.enableAutoUpdates")).Clicked() {
				ui.After(func() {
					w.sess.values.AutoUpdatePlugins = true
					w.ctrl.opts.SetAutoUpdatePlugins(true)
				})
			}
		}
		if w.ctrl.opts.SetDefaultNativeExecution != nil && w.ctrl.opts.NativeExecutionIsolable {
			menu.Separator()
			if menu.Item(i18n.Shared(language, "desktop.nativeExecution.defaultMenu")).Clicked() {
				ui.After(func() { w.nativeExecutionOpen = true })
			}
		}
		if w.ctrl.opts.InstallPluginFromFile != nil {
			menu.Separator()
			if menu.Item(i18n.Shared(language, "native.installPluginFromDisk.variant2")).Disabled(w.install != nil).Clicked() && w.install == nil {
				ui.After(func() {
					if w.install == nil {
						w.pickPluginPackage()
					}
				})
			}
		}
	})
}

// refreshMarket reads the chosen source's index again.
func (w *window) refreshMarket() {
	w.market.close()
	w.market.start()
}

// pickPluginPackage asks for a plugin package on disk and hands it to the owner, which
// reviews it. Cancelling the native dialog changes nothing.
func (w *window) pickPluginPackage() {
	paths, err := openPluginPackageFiles(app.OpenFileOptions{
		Title:   i18n.Shared(w.marketLanguage(), "desktop.marketplace.installFromFile"),
		Filters: []app.FileFilter{{Name: i18n.Shared(w.marketLanguage(), "desktop.marketplace.packageFilter"), Pattern: "*.zip"}},
	})
	// log-exempt: 用户取消：关闭原生文件选择器不安装任何插件。
	if errors.Is(err, app.ErrCanceled) || len(paths) == 0 {
		return
	}
	if err != nil {
		if w.ctrl.opts.MarketplaceError != nil {
			w.ctrl.opts.MarketplaceError(err)
		}
		return
	}
	if w.install != nil {
		return
	}
	w.startLocalPluginInstall(paths[0])
}

// pluginColumns declares a tab's list beside its detail, with the divider between them.
// Both tabs share the divider, so the list keeps its width when the user switches tabs.
func (w *window) pluginColumns(language i18n.Language, list, detail func()) {
	minDetail := float32(marketMinDetail)
	if w.pluginTab == pluginTabInstalled && w.installed.tab == installedSettings && w.region != nil && w.region.hasGroups {
		// Leave one settings group and the detail's side padding on screen even
		// when the user saved a wide plugin list on a larger display.
		minDetail = pluginview.SettingsGroupWidth + 2*22
	}
	w.syncMarketSplit(minDetail)
	ui.Row().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		ui.Column().Width(w.marketApplied).FillHeight().Shrink(0).Children(list)
		ui.Splitter(&w.marketSplit).Mins(marketMinWidth, minDetail).Maxs(marketMaxWidth, 0).Label(i18n.Shared(language, "settings.resizePlugins"))
		ui.Column().Grow(1).Shrink(1).FillHeight().MinWidth(0).Children(detail)
	})
}

// syncMarketSplit settles the divider before the panes are declared. A position that is not
// the one the last paint gave it was moved by the user (a drag or a key): it becomes the
// preferred width, and is saved once the divider is let go. The width the list gets is the
// preference inside the room the window has, so a narrow window does not forget what the
// user chose.
func (w *window) syncMarketSplit(minDetail float32) {
	if pos := w.marketSplit.Pos; pos != w.marketApplied {
		w.marketPreferred = min(max(pos, marketMinWidth), marketMaxWidth)
		w.marketMoved = true
	}
	if w.marketMoved && !w.marketSplit.Dragging() {
		w.marketMoved = false
		if w.ctrl.opts.MarketplaceResized != nil {
			w.ctrl.opts.MarketplaceResized(w.marketPreferred)
		}
	}
	hi := min(marketMaxWidth, w.extent-marketSplitterWidth-minDetail)
	w.marketApplied = min(max(w.marketPreferred, min(marketMinWidth, hi)), hi)
	if !w.marketMoved || !w.marketSplit.Dragging() {
		w.marketSplit.Pos = w.marketApplied
	}
}

// marketNotice is a sentence in the middle of a list's column.
func (w *window) marketNotice(text string, color ui.Color) {
	ui.Column().FillWidth().Grow(1).Center().Children(func() { ui.Text(text).Color(color) })
}

// marketSidebar is the marketplace tab's list column: the search, the repository and the
// order, then the plugins.
func (w *window) marketSidebar(language i18n.Language) {
	m := w.market
	if m.search.rank != nil {
		ui.Row().FillWidth().Height(44).Shrink(0).PadX(8).Items(ui.Center).Children(func() {
			search := i18n.Shared(language, "native.searchPlugins")
			ui.TextField(&w.marketQuery, search, search).Icon(icons.Search).FillWidth().Height(30)
		})
	}
	ui.Row().FillWidth().Shrink(0).PadX(8).PadBottom(8).Gap(8).Items(ui.Center).Children(func() {
		if choices := w.repositoryChoices(); len(choices) > 1 {
			w.marketSourcePick = m.source
			ui.Select(&w.marketSourcePick, choices, w.marketSourceLabel).Width(132).Label(i18n.Shared(language, "native.pluginRepository"))
			if w.marketSourcePick != m.source {
				m.chooseSource(w.marketSourcePick)
				m.list.ScrollTo(0, ui.ListStart)
			}
		}
		ui.Spacer()
		sort := m.sort
		ui.Select(&sort, []int{marketSortName, marketSortUpdated}, func(order int) string {
			if order == marketSortUpdated {
				return i18n.Shared(language, "native.sortByLastUpdated")
			}
			return i18n.Shared(language, "native.sortByName")
		}).Width(120).Label(i18n.Shared(language, "native.sortPlugins"))
		if sort != m.sort {
			m.sort = sort
			m.list.ScrollTo(0, ui.ListStart)
		}
	})
	for _, failure := range m.failures {
		name := failure.name
		switch name {
		case "":
			name = i18n.Shared(language, "desktop.marketplace.communitySource")
		case "official":
			name = i18n.Shared(language, "desktop.marketplace.officialSource")
		}
		message := i18n.SharedFormat(language, "desktop.marketplace.sourceUnavailable", map[string]string{"source": name})
		if failure.err != nil {
			message += ": " + failure.err.Error()
		}
		ui.Wrap(message).FontSize(11).Color(w.pal.danger).PadX(12).PadBottom(6)
	}
	ui.Row().FillWidth().Height(1).Shrink(0).Background(w.pal.line)
	plugins := m.snapshot.Index.Plugins
	rows := m.rows()
	switch {
	case m.status == marketLoading || m.status == marketIdle:
		w.marketNotice(i18n.Shared(language, "native.loading"), w.pal.muted)
	case m.status == marketFailed:
		ui.Column().FillWidth().Grow(1).Center().Gap(8).Children(func() {
			ui.Text(i18n.Shared(language, "native.pluginMarketplaceIsNotAvailable")).Color(w.pal.danger)
			if m.err != nil {
				ui.Wrap(m.err.Error()).FontSize(12).Color(w.pal.muted).PadX(16)
			}
			if ui.Button(i18n.Shared(language, "ui.retry")).Outline().Clicked() {
				m.start()
			}
		})
	case m.search.loading:
		w.marketNotice(i18n.Shared(language, "quickOpen.searching"), w.pal.muted)
	case m.search.failed:
		w.marketNotice(i18n.Shared(language, "search.failed"), w.pal.danger)
	case m.search.tooLong:
		w.marketNotice(i18n.Shared(language, "desktop.marketplace.queryTooLong"), w.pal.muted)
	case len(plugins) == 0 || len(rows) == 0 && strings.TrimSpace(w.marketQuery) == "":
		w.marketNotice(i18n.Shared(language, "native.noPluginsAvailable"), w.pal.muted)
	case len(rows) == 0:
		w.marketNotice(i18n.Shared(language, "native.noMatchingPlugins"), w.pal.muted)
	default:
		w.marketList(language, plugins, rows)
	}
}

// repositoryChoices are the repositories the marketplace select offers: all of them
// first, then each one. The installed plugins are the Installed tab, so the select does
// not offer them as a repository.
func (w *window) repositoryChoices() []int {
	choices := w.market.sourceChoices()
	offered := make([]int, 0, len(choices))
	all := w.market.aggregateSource()
	for _, source := range choices {
		if source == all {
			offered = append([]int{all}, offered...)
		} else if source != 2 {
			offered = append(offered, source)
		}
	}
	return offered
}

// marketList is the plugins the search lists, in the chosen order. Choosing a row, by
// pointer or by the arrows, selects its plugin; a row's own button installs or updates it.
func (w *window) marketList(language i18n.Language, plugins []core.MarketplacePlugin, rows []int) {
	m := w.market
	m.shown.update(&m.list, m.selected, slices.IndexFunc(rows, func(index int) bool { return plugins[index].ID == m.selected }))
	ui.List(&m.list, len(rows), func(row ui.ListRow) {
		plugin := plugins[rows[row.Index]]
		row.Element.FillWidth().Height(marketRowHeight).PadX(14).Gap(10).Items(ui.Center).Hover(ui.Look{}.Background(w.pal.hover))
		if row.Selected() {
			row.Element.Background(w.pal.selectionIdle)
		}
		row.Element.Children(func() {
			w.marketPluginIcon(plugin, 32)
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(plugin.Name).FontSize(13).Weight(gfx.WeightSemibold).Color(w.pal.text).Ellipsis()
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					if plugin.Unreviewed {
						w.unreviewedBadge(language)
					}
					w.experimentalBadge(language, plugin.ID, false)
					ui.Text(plugin.Author + " · " + offeredVersion(plugin)).FontSize(11).Color(w.pal.muted).Shrink(1).MinWidth(0).Ellipsis()
				})
			})
			w.marketRowAction(language, plugin)
		})
	}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Label(i18n.Shared(language, "native.marketplace"))
	if m.list.Changed() {
		if row := m.list.Selected(); row >= 0 && row < len(rows) {
			m.selected = plugins[rows[row]].ID
			m.shown = shownChoice{id: m.selected, row: row}
		}
	}
}

// marketOffer is what the marketplace offers for one plugin against what is installed.
type marketOffer uint8

const (
	// offerInstall is a plugin that is not installed and can be.
	offerInstall marketOffer = iota
	// offerUpdate is an installed plugin with a newer version offered.
	offerUpdate
	// offerInstalled is an installed plugin with nothing newer offered.
	offerInstalled
	// offerUnsupported is a plugin this platform or host cannot install.
	offerUnsupported
)

// marketOfferFor compares the listing with the installed plugin.
func (w *window) marketOfferFor(plugin core.MarketplacePlugin) marketOffer {
	var state PluginState
	if w.ctrl.opts.PluginState != nil {
		state = w.ctrl.opts.PluginState(plugin.ID)
	}
	switch {
	case state.Installed && newerOffered(plugin, state.Version):
		return offerUpdate
	case state.Installed:
		return offerInstalled
	case plugin.Availability.Status != "available":
		return offerUnsupported
	}
	return offerInstall
}

// offeredVersion is the version installing the listing would install.
func offeredVersion(plugin core.MarketplacePlugin) string {
	if plugin.Availability.Version != "" {
		return plugin.Availability.Version
	}
	return plugin.LatestVersion
}

// newerOffered reports whether the listing offers a version released after installed.
// Versions lists the releases newest first, so the offered version is newer when the
// installed one comes after it; an installed version the listing does not know of (a
// package from disk, or one the index dropped) is never offered a replacement.
func newerOffered(plugin core.MarketplacePlugin, installed string) bool {
	return marketplace.NewerOffered(plugin, installed)
}

func marketInstallHelp(language i18n.Language, plugin core.MarketplacePlugin) string {
	if plugin.Bundled {
		return i18n.Shared(language, "desktop.marketplace.bundledInstallHelp")
	}
	return i18n.Shared(language, "desktop.marketplace.installHelp")
}

// marketRowAction is the right end of a marketplace row: Install, Update, or what the
// plugin's state is.
func (w *window) marketRowAction(language i18n.Language, plugin core.MarketplacePlugin) {
	switch w.marketOfferFor(plugin) {
	case offerInstall:
		if w.ctrl.opts.InstallPlugin != nil && ui.Button(i18n.Shared(language, "desktop.marketplace.install")).Tooltip(marketInstallHelp(language, plugin)).Outline().XSmall().Disabled(w.install != nil).Clicked() && w.install == nil {
			w.startMarketplaceInstall(plugin)
		}
	case offerUpdate:
		if w.ctrl.opts.InstallPlugin != nil && ui.Button(i18n.Shared(language, "native.update")).Outline().XSmall().Disabled(w.install != nil).Clicked() && w.install == nil {
			w.startMarketplaceUpdate(plugin)
		}
	case offerInstalled:
		ui.Text(i18n.Shared(language, "native.installed")).FontSize(11).Color(w.pal.muted).Shrink(0)
	case offerUnsupported:
		ui.Text(i18n.Shared(language, "native.notSupported")).FontSize(11).Color(w.pal.muted).Shrink(0)
	}
}

// marketDetail is the selected listing: who made it, its tags and description, where it
// comes from and what the user can do with it.
func (w *window) marketDetail(language i18n.Language) {
	m := w.market
	index, found := m.index[m.selected]
	if m.linkedMissing() {
		w.emptyDetail(i18n.SharedFormat(language, "desktop.marketplace.linkedPluginMissing", map[string]string{"plugin": m.linked}), 36)
		return
	}
	if m.status != marketReady || !found {
		w.emptyDetail(i18n.Shared(language, "native.selectAPlugin"), 36)
		return
	}
	selected := m.snapshot.Index.Plugins[index]
	ui.Part("market-detail")
	ui.Scroll().Scrollbars().Grow(1).Shrink(1).FillHeight().MinWidth(0).Children(func() {
		ui.Column().FillWidth().Shrink(0).MinWidth(0).Pad(24).Gap(18).Children(func() {
			ui.Row().FillWidth().Gap(14).Items(ui.Start).Children(func() {
				w.marketPluginIcon(selected, 48)
				ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
					ui.Text(selected.Name).FontSize(20).Weight(gfx.WeightBold).Color(w.pal.text).Ellipsis()
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						if selected.Unreviewed {
							w.unreviewedBadge(language)
						} else {
							w.originBadge(language, m.source == 1 || selected.Bundled)
						}
						w.experimentalBadge(language, selected.ID, true)
						if selected.Bundled && !selected.Optional {
							ui.Text(i18n.Shared(language, "desktop.marketplace.bundled")).FontSize(12).Color(w.pal.muted)
						}
						byline := selected.Author
						if repository := repositoryName(selected.Repository); repository != "" {
							byline += " · " + repository
						}
						ui.Text(byline).FontSize(12).Color(w.pal.muted).Shrink(1).MinWidth(0).Ellipsis()
					})
				})
				ui.Row().Shrink(0).PadTop(4).Gap(8).Items(ui.Center).Children(func() {
					w.marketDetailAction(language, selected)
				})
			})
			if selected.Unreviewed {
				pluginview.WarningNotice(w.regionPalette(), "", i18n.Shared(language, "desktop.marketplace.unreviewedListing"))
			}
			if len(selected.Tags) > 0 {
				ui.Flow().FillWidth().Gap(6).Children(func() {
					for _, tag := range selected.Tags {
						ui.Key(tag)
						ui.Row().PadX(7).PadY(2).Radius(4).Background(w.pal.selection).Children(func() {
							ui.Text(tag).FontSize(11).Color(w.pal.text)
						})
					}
				})
			}
			if description := w.marketDescription(selected); description != "" {
				ui.Wrap(description).FontSize(13).Color(w.pal.text)
			}
			ui.Column().FillWidth().Gap(8).Children(func() {
				w.marketMetadata(i18n.Shared(language, "native.repository"), w.marketSourceLabel(m.source))
				w.marketMetadata(i18n.Shared(language, "native.version"), offeredVersion(selected))
				if date := selected.Availability.ReleaseDate; date != "" || selected.LatestReleaseDate != "" {
					if date == "" {
						date = selected.LatestReleaseDate
					}
					w.marketMetadata(i18n.Shared(language, "native.releaseDate"), date)
				}
				if selected.License != "" {
					w.marketMetadata(i18n.Shared(language, "native.license"), selected.License)
				}
				if len(selected.Platforms) > 0 {
					w.marketMetadata(i18n.Shared(language, "native.platforms"), strings.Join(selected.Platforms, ", "))
				}
				if len(selected.Dependencies) > 0 {
					ui.Row().FillWidth().Gap(12).Items(ui.Baseline).Children(func() {
						ui.Text(i18n.Shared(language, "desktop.plugins.dependency.label")).Width(96).Shrink(0).FontSize(12).Color(w.pal.muted)
						w.dependencyPills(language, selected.Dependencies)
					})
				}
				if state := w.pluginState(selected.ID); state.Installed {
					ui.Wrap(i18n.SharedFormat(language, "native.versionIsInstalled", map[string]string{"arg1": state.Version})).FontSize(12).Color(w.pal.success)
				} else if selected.Availability.Status != "available" && selected.Availability.Message != "" {
					// Core's own sentence about why this platform cannot install it.
					ui.Wrap(selected.Availability.Message).FontSize(12).Color(w.pal.warning)
				}
			})
			if i, ok := m.bundledIndex[selected.ID]; m.source == 1 && ok && !selected.Bundled {
				local := m.bundled[i]
				ui.Row().FillWidth().Gap(12).Items(ui.Center).Children(func() {
					ui.Text(i18n.Shared(language, "desktop.marketplace.bundled")).Width(96).FontSize(12).Color(w.pal.muted)
					ui.Text(offeredVersion(local)).FontSize(12).Color(w.pal.text)
					if !w.pluginState(local.ID).Installed && w.ctrl.opts.InstallPlugin != nil && ui.Button(i18n.Shared(language, "desktop.marketplace.installBundled")).Small().Outline().Tooltip(marketInstallHelp(language, local)).Disabled(w.install != nil).Clicked() && w.install == nil {
						w.startMarketplaceInstall(local)
					}
				})
			}
			w.marketLinks(language, selected)
			w.marketOverview(selected)
			if m.source == 1 || selected.Bundled || selected.Unreviewed {
				return
			}
			ui.Row().FillWidth().Gap(8).Pad(10).Radius(6).Background(w.pal.card).Stroke(1, w.pal.line).Children(func() {
				ui.Icon(icons.Info).Size(14, 14).Color(w.pal.muted).Shrink(0)
				ui.Wrap(i18n.Shared(language, "native.thisPluginIsMaintainedByACommunityDeveloperNotByLitheLitheVerifiedThatTheDownl1989920b43")).
					FontSize(12).Color(w.pal.muted).Grow(1).Shrink(1).MinWidth(0)
			})
		})
	})
}

// marketDetailAction is the button of the listing's header.
func (w *window) marketDetailAction(language i18n.Language, plugin core.MarketplacePlugin) {
	install := w.ctrl.opts.InstallPlugin
	switch w.marketOfferFor(plugin) {
	case offerInstall:
		if ui.Button(i18n.Shared(language, "desktop.marketplace.install")).Primary().Tooltip(marketInstallHelp(language, plugin)).Small().Disabled(install == nil || w.install != nil).Clicked() && install != nil && w.install == nil {
			w.startMarketplaceInstall(plugin)
		}
	case offerUpdate:
		label := i18n.SharedFormat(language, "native.updateTo.variant2", map[string]string{"arg1": offeredVersion(plugin)})
		if ui.Button(label).Primary().Small().Disabled(install == nil || w.install != nil).Clicked() && install != nil && w.install == nil {
			w.startMarketplaceUpdate(plugin)
		}
	case offerInstalled:
		ui.Button(i18n.Shared(language, "native.installed")).Small().Secondary().Disabled(true)
		if w.ctrl.opts.UninstallPlugin != nil && ui.Button(i18n.Shared(language, "desktop.marketplace.uninstall")).Small().Outline().Disabled(w.install != nil).Clicked() && w.install == nil {
			w.askUninstall(plugin.ID, plugin.Name)
		}
	case offerUnsupported:
		ui.Button(i18n.Shared(language, "native.notSupported")).Small().Secondary().Disabled(true)
	}
}

// marketLinks are the listing's source repository and homepage, opened in the browser.
func (w *window) marketLinks(language i18n.Language, plugin core.MarketplacePlugin) {
	open := w.ctrl.opts.OpenURL
	homepage := ""
	if plugin.Homepage != nil {
		homepage = *plugin.Homepage
	}
	if open == nil || !webURL(plugin.Repository) && !webURL(homepage) {
		return
	}
	ui.Row().FillWidth().Gap(16).Items(ui.Center).Children(func() {
		if webURL(plugin.Repository) && w.installedLink(i18n.Shared(language, "native.sourceRepository")).Tooltip(plugin.Repository).Clicked() {
			open(plugin.Repository)
		}
		if webURL(homepage) && homepage != plugin.Repository && w.installedLink(i18n.Shared(language, "native.homepage")).Tooltip(homepage).Clicked() {
			open(homepage)
		}
	})
}

// webURL reports whether a listing's address can be opened in the browser.
func webURL(url string) bool {
	return strings.HasPrefix(url, "https://") && len(url) > len("https://")
}

// repositoryName is how a header names a source repository: owner/name for a GitHub
// address, the address without its scheme otherwise.
func repositoryName(repository string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(repository, "https://"), "/")
	name = strings.TrimSuffix(name, ".git")
	return strings.TrimPrefix(name, "github.com/")
}

// marketDescription is the listing's description in the window's language when the
// listing has one, the description it gives otherwise.
func (w *window) marketDescription(plugin core.MarketplacePlugin) string {
	return w.listingText(plugin.Description, plugin.LocalizedDescriptions)
}

// listingText is a listing's text in the window's language, or text when it has no translation.
func (w *window) listingText(text string, localized map[string]string) string {
	if w.marketLanguage() == i18n.Chinese {
		if value := localized["zh-Hans"]; value != "" {
			return value
		}
	}
	return text
}

// overviewMaxWidth keeps an overview's lines readable in a wide window.
const overviewMaxWidth = 760

// overviewText is the overview shown last, parsed and laid out. One detail shows at a time, so
// one is kept.
type overviewText struct {
	source string
	text   *markdownText
}

// marketOverview is the listing's introduction in Markdown, under a line that sets it apart from
// the facts above it. A listing without one takes no space.
func (w *window) marketOverview(plugin core.MarketplacePlugin) {
	source := w.listingText(plugin.Overview, plugin.LocalizedOverviews)
	if source == "" {
		return
	}
	if w.overview.text == nil || w.overview.source != source {
		w.overview = overviewText{source: source, text: newMarkdownText(source, w.ctrl.opts.OpenURL)}
	}
	ui.Row().FillWidth().Height(1).Shrink(0).Background(w.pal.line)
	ui.Part("overview")
	ui.Column().FillWidth().MaxWidth(overviewMaxWidth).Children(func() {
		w.overview.text.declare(plugin.Name)
	})
}

// pluginState is what the owner reports about an installed plugin.
func (w *window) pluginState(id string) PluginState {
	if w.ctrl.opts.PluginState == nil {
		return PluginState{}
	}
	return w.ctrl.opts.PluginState(id)
}

// originBadge says who stands behind a plugin: Lithe for an official one, a community
// developer for every other.
func (w *window) originBadge(language i18n.Language, official bool) {
	label, color := i18n.Shared(language, "native.community"), w.pal.warning
	if official {
		label, color = i18n.Shared(language, "native.official"), w.pal.accent
	}
	w.pluginSourceBadge(label, color)
}

// unreviewedBadge marks a plugin that was listed automatically, without anyone looking at it.
func (w *window) unreviewedBadge(language i18n.Language) {
	w.pluginSourceBadge(i18n.Shared(language, "desktop.marketplace.unreviewed"), w.pal.danger)
}

// experimentalBadge labels a plugin this client ships as experimental. It asks the shipped
// listing, because a newer official row for the same plugin comes from an index without the flag.
func (w *window) experimentalBadge(language i18n.Language, id string, tip bool) {
	if shipped, _ := w.market.bundledListing(id); shipped.Experimental {
		uistyle.ExperimentalTag(language, w.pal.warning, tip)
	}
}

func (w *window) pluginSourceBadge(label string, color gfx.Color) {
	ui.Row().Shrink(0).PadX(6).PadY(2).Radius(4).Stroke(1, color).Children(func() {
		ui.Text(label).FontSize(10).Weight(gfx.WeightSemibold).Color(color)
	})
}

// emptyDetail is the detail pane with nothing chosen: a placeholder icon over a sentence.
func (w *window) emptyDetail(text string, size float32) {
	ui.Column().FillWidth().Grow(1).Center().Gap(10).Children(func() {
		ui.Row().Size(size, size).Radius(size * 0.235).Background(w.pal.selectionIdle).Center().Children(func() {
			ui.Icon(icons.Cpu).Size(size*0.6, size*0.6).Color(w.pal.subtle)
		})
		ui.Text(text).FontSize(15).Weight(gfx.WeightMedium).Color(w.pal.muted)
	})
}

func (w *window) marketMetadata(label, value string) {
	ui.Row().FillWidth().Gap(12).Children(func() {
		ui.Text(label).Width(96).Shrink(0).FontSize(12).Color(w.pal.muted)
		ui.Text(value).Grow(1).Shrink(1).FontSize(12).Color(w.pal.text).Ellipsis()
	})
}

// marketPluginIcon keeps the index SVG's fill colors and transparent background.
// The same URL in a row and the detail shares a read and compiled icon.
func (w *window) marketPluginIcon(plugin core.MarketplacePlugin, size float32) {
	w.pluginIcon(plugin.Icon, plugin.ID, plugin.Name, size, nil)
}

// pluginIcon draws the SVG at address when it has been read and compiled, and the initials
// avatar of id and name until then, and when there is no address or the SVG is unusable.
// Without an address, a plugin this client ships uses the icon it was packaged with. The
// market tab and the Installed tab both use it, so one URL is read once between them.
func (w *window) pluginIcon(address *string, id, name string, size float32, installed *PluginFacts) {
	if address == nil {
		shipped, _ := w.market.bundledListing(id)
		address = shipped.Icon
	}
	var url string
	if address != nil {
		url = *address
	}
	var preview *installedIconPreview
	if installed != nil {
		preview = w.installedPreview(installed, url)
	}
	var icon gfx.Icon
	if preview != nil && w.market.status != marketReady {
		icon = preview.icon
	} else {
		var ok bool
		icon, ok = w.marketIcons.lookup(url, preview)
		if !ok {
			w.marketAvatar(id, name, size)
			return
		}
		if installed != nil && preview == nil {
			w.rememberInstalledIcon(installed, url, icon)
		}
	}
	ui.Icon(icon).Size(size, size).Shrink(0).Color(gfx.RGB24(0))
}

// marketAvatar is the fallback while an SVG is loading, absent or unreadable.
// Its stable color and initials use the native client's presentation metrics.
func (w *window) marketAvatar(id, name string, size float32) {
	colors := [...][2]uint32{
		{0xe08855, 0xe9806f}, {0xb08b14, 0xbb7f19}, {0xa1a359, 0x87aa59},
		{0x3b92b8, 0x6183ec}, {0x3574f0, 0x7a64f0}, {0xc84d8f, 0xa956cf},
		{0x955ae0, 0xa84de0}, {0x24a394, 0x279ccd}, {0x5fad65, 0x3d968b},
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(id))
	color := colors[hash.Sum64()%uint64(len(colors))]
	label := marketplaceInitials(name)
	ui.Row().Size(size, size).Shrink(0).Radius(size*0.235).
		Gradient(ui.ToBottomRight, gfx.RGB24(color[0]), gfx.RGB24(color[1])).Center().Children(func() {
		if label == "" {
			ui.Icon(icons.Cpu).Size(size*0.65, size*0.65).Color(w.pal.white)
		} else {
			ui.Text(label).FontSize(size * 0.65).Mono().Weight(gfx.WeightSemibold).Color(w.pal.white)
		}
	})
}

func marketplaceInitials(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	if len(words) == 0 {
		return ""
	}
	first := []rune(words[0])
	if unicode.Is(unicode.Han, first[0]) || unicode.Is(unicode.Hiragana, first[0]) || unicode.Is(unicode.Katakana, first[0]) || unicode.Is(unicode.Hangul, first[0]) {
		return string(first[0])
	}
	if len(words) > 1 {
		second := []rune(words[1])[0]
		if !unicode.Is(unicode.Han, second) && !unicode.Is(unicode.Hiragana, second) && !unicode.Is(unicode.Katakana, second) && !unicode.Is(unicode.Hangul, second) {
			return strings.ToUpper(string([]rune{first[0], second}))
		}
	}
	return strings.ToUpper(string(first[:min(2, len(first))]))
}
