package settingswindow

import (
	"errors"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// trustedLocationsPage lists the folders whose every project opens trusted, as Core read them
// from the machine catalog. Opening it only reads; adding or removing a folder is a draft that
// Core checks at once and the footer's Apply writes with the other Build drafts.
func (w *window) trustedLocationsPage() {
	l := w.toolchains.locations
	remote := w.toolchains.remote
	language := w.marketLanguage()
	l.ensureLoaded()
	remote.ensureLoaded()
	w.pageScroll(pageTrustedLocations, func() {
		if l.available() {
			w.card(i18n.Shared(language, "desktop.trustedLocations.folders"), i18n.Shared(language, "desktop.trustedLocations.foldersHelp"), func() {
				w.trustedLocationsList(language, l)
			})
			w.trustedLocationsNotices(language, l)
		}
		if remote.available() {
			ui.Part("remote")
			w.card(i18n.Shared(language, "desktop.trustedLocations.remote"), i18n.Shared(language, "desktop.trustedLocations.remoteHelp"), func() {
				w.remoteTrustList(language, remote)
			})
			w.remoteTrustNotices(language, remote)
		}
	})
}

// remoteTrustList is each connection's records under its name and host: the folders trusted,
// kept in safe mode and trusted as locations, each with the button that removes it, marked when a
// draft removes it. Nothing here adds a record: a remote folder is decided on when it opens.
func (w *window) remoteTrustList(language i18n.Language, r *remoteTrustState) {
	if !r.loaded && r.readFailed != nil {
		return
	}
	p := &w.pal
	ui.Part("remote-list")
	ui.Column().FillWidth().Children(func() {
		if !r.loaded {
			ui.Row().FillWidth().Height(28).Items(ui.Center).Children(func() {
				ui.Text(i18n.Shared(language, "desktop.toolchains.loading")).FontSize(12).Color(p.muted)
			})
			return
		}
		busy := r.busy()
		groups := r.groups()
		if len(groups) == 0 {
			ui.Row().FillWidth().MinHeight(28).PadY(4).Items(ui.Center).Children(func() {
				ui.Wrap(i18n.Shared(language, "desktop.trustedLocations.remoteEmpty")).FontSize(12).Color(p.muted).Grow(1).Shrink(1).MinWidth(0)
			})
			return
		}
		for index, group := range groups {
			ui.Key(string(group.target.Target))
			ui.Column().FillWidth().Children(func() {
				if index > 0 {
					ui.Part("gap")
					ui.Row().FillWidth().Height(1).Shrink(0).Background(p.line)
				}
				place := group.target.Place()
				name := group.target.Label
				if name == "" {
					name, place = place, ""
				}
				if name == "" {
					name = i18n.Shared(language, "desktop.trustedLocations.remoteUnnamed")
				}
				ui.Part("head")
				ui.Row().FillWidth().MinWidth(0).Height(28).Gap(8).Items(ui.Center).Children(func() {
					ui.Icon(icons.Server).Size(14, 14).Color(p.muted).Shrink(0)
					ui.Text(name).FontSize(12).Weight(gfx.WeightSemibold).Color(p.text).Shrink(1).MinWidth(0).Ellipsis()
					if place != "" {
						ui.Text(place).FontSize(12).Mono().Color(p.muted).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
					}
				})
				for _, entry := range group.entries {
					ui.Key(entry.list + "\x00" + entry.path)
					ui.Row().FillWidth().MinWidth(0).Height(28).PadLeft(22).Gap(8).Items(ui.Center).Children(func() {
						words := p.text
						if entry.revoked {
							words = p.subtle
						}
						switch entry.list {
						case core.RemoteTrustDistrustedWorkspaces:
							ui.Part("kind")
							w.tag(tagWarn, i18n.Shared(language, "desktop.trustedLocations.remoteDistrusted"))
						case core.RemoteTrustTrustedLocations:
							ui.Part("kind")
							w.tag(tagBlue, i18n.Shared(language, "desktop.trustedLocations.remoteLocation"))
						default:
							ui.Part("kind")
							w.tag(tagGreen, i18n.Shared(language, "desktop.trustedLocations.remoteTrusted"))
						}
						// The tooltip shows a path the row's width cuts; it needs an element with an identity.
						ui.Part("path")
						ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).
							HitWith(ui.ID(), entry.path, gfx.HitOptions{Role: gfx.RoleGroup}).Tooltip(entry.path).Children(func() {
							ui.Text(entry.path).FontSize(12).Mono().Color(words).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
						})
						if entry.revoked {
							ui.Part("mark")
							w.tag(tagErr, i18n.Shared(language, "desktop.trustedLocations.pendingRemove"))
							ui.Part("undo")
							if w.button(buttonLinkSmall, i18n.Shared(language, "desktop.buildSettings.undoChange"), busy) {
								r.toggle(group.target, entry.list, entry.path)
							}
							return
						}
						ui.Part("remove")
						if w.iconButton(icons.X, i18n.Shared(language, "desktop.trustedLocations.remoteRemove"), busy) {
							r.toggle(group.target, entry.list, entry.path)
						}
					})
				}
			})
		}
	})
}

// remoteTrustNotices are the read's and the write's failures, and the write that is out.
func (w *window) remoteTrustNotices(language i18n.Language, r *remoteTrustState) {
	if r.readFailed == nil && r.failed == nil && !r.saving {
		return
	}
	ui.Part("remote-notices")
	ui.Column().FillWidth().Shrink(0).Gap(8).Children(func() {
		if r.readFailed != nil {
			message := remoteTrustFailureMessage(language, r.readFailed)
			ui.Part("load-failed")
			w.box(boxErr, func(words gfx.Color) {
				boxIcon(icons.CircleX, words)
				boxText(message, words)
				ui.Part("load-retry")
				if w.button(buttonSmall, i18n.Shared(language, "desktop.toolchains.reload"), r.busy()) {
					r.reload()
				}
			})
		}
		if r.failed != nil {
			message := remoteTrustFailureMessage(language, r.failed)
			ui.Part("failed")
			w.box(boxErr, func(words gfx.Color) {
				boxIcon(icons.CircleX, words)
				boxText(message, words)
			})
		}
		if r.saving {
			ui.Part("busy")
			w.box(boxInfo, func(words gfx.Color) {
				boxIcon(icons.Clock, words)
				boxText(i18n.Shared(language, "desktop.toolchains.saving"), words)
			})
		}
	})
}

// trustedLocationsList is one row per folder, marked when a draft adds or removes it, then
// the button that adds one.
func (w *window) trustedLocationsList(language i18n.Language, l *trustedLocationsState) {
	if !l.loaded && l.readFailed != nil {
		return
	}
	p := &w.pal
	ui.Part("list")
	ui.Column().FillWidth().Children(func() {
		if !l.loaded {
			ui.Row().FillWidth().Height(28).Items(ui.Center).Children(func() {
				ui.Text(i18n.Shared(language, "desktop.toolchains.loading")).FontSize(12).Color(p.muted)
			})
			return
		}
		busy := w.toolchains.busy()
		rows := l.rows()
		if len(rows) == 0 {
			ui.Row().FillWidth().MinHeight(28).PadY(4).Items(ui.Center).Children(func() {
				ui.Wrap(i18n.Shared(language, "desktop.trustedLocations.empty")).FontSize(12).Color(p.muted).Grow(1).Shrink(1).MinWidth(0)
			})
		}
		for _, row := range rows {
			ui.Key(row.folder)
			shown := filepath.FromSlash(row.folder)
			ui.Row().FillWidth().MinWidth(0).Height(28).Gap(8).Items(ui.Center).Children(func() {
				words := p.text
				if row.mark == locationRemoved {
					words = p.subtle
				}
				ui.Icon(icons.Folder).Size(14, 14).Color(p.muted).Shrink(0)
				// The tooltip shows a path the row's width cuts; it needs an element with an identity.
				ui.Part("path")
				ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).
					HitWith(ui.ID(), shown, gfx.HitOptions{Role: gfx.RoleGroup}).Tooltip(shown).Children(func() {
					ui.Text(shown).FontSize(12).Mono().Color(words).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
				})
				switch row.mark {
				case locationAdded:
					ui.Part("mark")
					w.tag(tagGreen, i18n.Shared(language, "desktop.trustedLocations.pendingAdd"))
					ui.Part("undo")
					if w.button(buttonLinkSmall, i18n.Shared(language, "desktop.buildSettings.undoChange"), busy) {
						l.undo(row.folder)
					}
				case locationRemoved:
					ui.Part("mark")
					w.tag(tagErr, i18n.Shared(language, "desktop.trustedLocations.pendingRemove"))
					ui.Part("undo")
					if w.button(buttonLinkSmall, i18n.Shared(language, "desktop.buildSettings.undoChange"), busy) {
						l.undo(row.folder)
					}
				default:
					ui.Part("remove")
					if w.iconButton(icons.X, i18n.Shared(language, "desktop.trustedLocations.remove"), busy) {
						l.change(row.folder, false)
					}
				}
			})
		}
		ui.Row().FillWidth().Height(1).Shrink(0).Background(p.line)
		ui.Row().FillWidth().PadTop(6).PadBottom(2).Items(ui.Center).Children(func() {
			ui.Part("add")
			if w.button(buttonSmall, i18n.Shared(language, "desktop.trustedLocations.add"), busy) {
				// The native picker runs a modal message loop on Windows, so it must run after paint.
				ui.After(func() { w.pickTrustedLocation(language) })
			}
		})
	})
}

// trustedLocationsNotices are the read's, the check's and the write's failures, and the write
// that is out.
func (w *window) trustedLocationsNotices(language i18n.Language, l *trustedLocationsState) {
	if l.readFailed == nil && l.refused == nil && l.failed == nil && !l.saving {
		return
	}
	ui.Part("notices")
	ui.Column().FillWidth().Shrink(0).Gap(8).Children(func() {
		if l.readFailed != nil {
			message := toolchainFailureMessage(language, l.readFailed)
			ui.Part("load-failed")
			w.box(boxErr, func(words gfx.Color) {
				boxIcon(icons.CircleX, words)
				boxText(message, words)
				ui.Part("load-retry")
				if w.button(buttonSmall, i18n.Shared(language, "desktop.toolchains.reload"), w.toolchains.busy()) {
					l.reload()
				}
			})
		}
		for _, failure := range []struct {
			key string
			err error
		}{{"refused", l.refused}, {"failed", l.failed}} {
			if failure.err == nil {
				continue
			}
			message := toolchainFailureMessage(language, failure.err)
			ui.Part(failure.key)
			w.box(boxErr, func(words gfx.Color) {
				boxIcon(icons.CircleX, words)
				boxText(message, words)
			})
		}
		if l.saving {
			ui.Part("busy")
			w.box(boxInfo, func(words gfx.Color) {
				boxIcon(icons.Clock, words)
				boxText(i18n.Shared(language, "desktop.toolchains.saving"), words)
			})
		}
	})
}

// pickTrustedLocation asks for a folder and adds it as a draft once Core accepts it.
func (w *window) pickTrustedLocation(language i18n.Language) {
	defer w.inv.Invalidate()
	path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: i18n.Shared(language, "desktop.trustedLocations.chooseFolder")})
	// log-exempt: 用户取消：关闭目录选择器不修改可信位置草稿。
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	l := w.toolchains.locations
	if err != nil {
		l.failed = err
		if w.ctrl.opts.MarketplaceError != nil {
			w.ctrl.opts.MarketplaceError(err)
		}
		return
	}
	l.change(path, true)
}
