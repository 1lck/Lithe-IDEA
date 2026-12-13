package workbench

import (
	"path"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file draws the folder browser of remote_browse.go in the Remote Development window's page.

// remoteFolderRowHeight is the height of a row of the folder list.
const remoteFolderRowHeight = 34

// remoteBrowserView declares the browser: the connected host, the path field, the folders used
// often, the path of the folder shown and its entries. A click selects a subfolder for Open; a
// double click or Enter lists it. Files show greyed, as what the folder holds. While the host's
// containers are listed, they show in place of all but the head.
func (a *App) remoteBrowserView(b *remoteBrowser) {
	language := a.language()
	ui.Part("browser")
	ui.Column().Fill().Gap(12).PadSides(20, 24, 16, 24).Children(func() {
		ui.Part("head")
		a.remoteBrowserHead(language, b)
		ui.Row().FillWidth().Height(1).Shrink(0).Background(a.colors.Line)
		if b.containers != nil {
			ui.Part("containers")
			a.remoteHostContainersView(language, b.containers)
			return
		}
		ui.Part("path")
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Part("field")
			if ui.TextField(&b.path, i18n.Shared(language, "desktop.remote.browse.path"), i18n.Shared(language, "desktop.remote.browse.pathPlaceholder")).
				Grow(1).MinWidth(0).Disabled(b.opening).Submitted() {
				ui.After(a.goRemoteFolder)
			}
			ui.Part("go")
			if ui.Button(i18n.Shared(language, "desktop.remote.browse.go")).Outline().Shrink(0).Disabled(b.opening).Clicked() {
				ui.After(a.goRemoteFolder)
			}
		})
		a.remoteFolderShortcuts(language, b)
		a.remoteFolderCrumbs(b)
		if b.readErr != "" {
			ui.Part("read")
			a.remoteNotice(icons.CircleAlert, a.theme.Danger, b.readErr)
		}
		if b.err != "" {
			ui.Part("error")
			a.remoteNotice(icons.CircleX, a.theme.Danger, b.err)
		}
		ui.Part("entries")
		ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).
			Border(1, a.colors.Line).Radius(a.theme.Metrics.RadiusItem()).Clip().Children(func() {
			if b.dir != "" && b.dir != "/" {
				ui.Part("up")
				a.remoteFolderUp(language, b)
				ui.Row().FillWidth().Height(1).Shrink(0).Background(a.colors.Line)
			}
			ui.Part("folders")
			a.remoteFolderList(b)
		})
		if text := remoteSkippedText(language, b.skipped); text != "" {
			ui.Paragraph(text, 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		}
	})
}

// remoteBrowserHead declares the page's head: the host's mark, which host the folder is chosen
// on, that it is connected, its address and system, the host's containers for a host that can
// run them, and Disconnect.
func (a *App) remoteBrowserHead(language i18n.Language, b *remoteBrowser) {
	r := &a.remote
	mark, system := "", ""
	var color core.RemoteConnectionColor
	if entry := r.entry(b.entryID); entry != nil {
		outcome := r.probedOutcome(entry.Connection)
		mark, color = remoteSystemMark(outcome), entry.Color
		system = remoteSystemLine(outcome)
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
		ui.Part("tile")
		a.remoteTile(mark, b.name, color, remoteHeroTile, 15)
		ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(5).Children(func() {
			title := i18n.SharedFormat(language, "desktop.remote.browse.title", map[string]string{"name": b.name})
			if b.containers != nil {
				title = i18n.SharedFormat(language, "desktop.remote.hostContainers.title", map[string]string{"name": b.name})
			}
			ui.Text(title).
				FontSize(16).Weight(gfx.WeightSemibold).Ellipsis().Shrink(1).MinWidth(0)
			ui.Part("state")
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Part("live")
				a.remoteStatusPill(i18n.Shared(language, "desktop.remote.browse.connected"), a.colors.Success)
				ui.Text(b.host.address()).Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
				if system != "" {
					ui.Text(system).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
				}
			})
		})
		ui.Part("containers")
		if b.hostsContainers() && b.containers == nil &&
			ui.Button(i18n.Shared(language, "desktop.remote.hostContainers.show")).Icon(icons.Server).Outline().Shrink(0).Disabled(b.opening).Clicked() {
			ui.After(a.showRemoteHostContainers)
		}
		ui.Part("disconnect")
		if ui.Button(i18n.Shared(language, "desktop.remote.browse.disconnect")).Outline().Shrink(0).Disabled(b.opening).Clicked() {
			ui.After(a.backFromRemoteBrowser)
		}
	})
}

// remoteSystemLine is the tested host's system and processor, such as "Ubuntu 24.04 LTS x86_64",
// or "" for a host never tested.
func remoteSystemLine(outcome *remoteProbeOutcome) string {
	if outcome == nil || outcome.err != nil || outcome.result.Host == nil {
		return ""
	}
	host := outcome.result.Host
	system := strings.TrimSpace(host.Details.OperatingSystem)
	if system == "" {
		system = strings.TrimSpace(host.System)
	}
	return strings.TrimSpace(system + " " + strings.TrimSpace(host.Machine))
}

// remoteFolderShortcuts declares the folders used often: the account's home folder and those
// opened over the connection before. Choosing one lists it.
func (a *App) remoteFolderShortcuts(language i18n.Language, b *remoteBrowser) {
	home := b.session.HomeDirectory
	type shortcut struct{ label, dir string }
	var shortcuts []shortcut
	if path.IsAbs(home) {
		shortcuts = append(shortcuts, shortcut{i18n.Shared(language, "desktop.remote.browse.home"), path.Clean(home)})
	}
	for _, folder := range b.recent {
		if dir, ok := remoteFolderPath(folder, home); ok {
			shortcuts = append(shortcuts, shortcut{remoteHomeRelative(dir, home), dir})
		}
	}
	if len(shortcuts) == 0 {
		return
	}
	ui.Part("shortcuts")
	ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.Text(i18n.Shared(language, "desktop.remote.browse.shortcuts")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		for i, item := range shortcuts {
			ui.Part("shortcut" + strconv.Itoa(i))
			if ui.Button(item.label).Ghost().Small().Radius(12).Background(a.colors.Hover).Shrink(1).MinWidth(0).Tooltip(item.dir).Disabled(b.opening).Clicked() {
				dir := item.dir
				ui.After(func() {
					a.performed("remote.browse.recent", surfaceButton)
					a.listRemoteFolder(dir)
				})
			}
		}
	})
}

// remoteHomeRelative writes dir under home with a leading ~.
func remoteHomeRelative(dir, home string) string {
	home = path.Clean(home)
	switch {
	case !path.IsAbs(home) || home == "/":
		return dir
	case dir == home:
		return "~"
	case strings.HasPrefix(dir, home+"/"):
		return "~" + dir[len(home):]
	}
	return dir
}

// remoteFolderCrumbs declares the path of the folder shown, a button for each folder above it.
func (a *App) remoteFolderCrumbs(b *remoteBrowser) {
	if b.dir == "" {
		return
	}
	parts := strings.Split(strings.Trim(b.dir, "/"), "/")
	if b.dir == "/" {
		parts = nil
	}
	ui.Part("crumbs")
	ui.Row().FillWidth().Gap(2).Items(ui.Center).Children(func() {
		crumb := func(i int, label, dir string) {
			if i == len(parts) {
				ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightSemibold).Ellipsis().Shrink(1).MinWidth(0)
				return
			}
			ui.Part("crumb" + strconv.Itoa(i))
			if ui.Button(label).Ghost().Small().Shrink(1).MinWidth(0).Disabled(b.opening).Clicked() {
				ui.After(func() {
					a.performed("remote.browse.crumb", surfaceButton)
					a.listRemoteFolder(dir)
				})
			}
		}
		crumb(0, "/", "/")
		for i, part := range parts {
			ui.Icon(icons.ChevronRight).Size(12, 12).Shrink(0).Color(a.colors.Subtle)
			crumb(i+1, part, "/"+strings.Join(parts[:i+1], "/"))
		}
	})
}

// remoteFolderUp declares the row that lists the parent of the folder shown.
func (a *App) remoteFolderUp(language i18n.Language, b *remoteBrowser) {
	label := i18n.Shared(language, "desktop.remote.browse.up")
	row := ui.Row().FillWidth().Height(30).Shrink(0).PadX(12).Gap(8).Items(ui.Center).
		Hit(ui.ID(), label).Hover(ui.Look{}.Background(a.colors.Hover))
	row.Children(func() {
		ui.Icon(icons.ArrowUp).Size(14, 14).Shrink(0).Color(a.colors.Subtle)
		ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
	})
	if row.Clicked() && !b.opening {
		ui.After(a.upRemoteFolder)
	}
}

// remoteFolderList declares the entries of the folder shown: its subfolders, then its files.
func (a *App) remoteFolderList(b *remoteBrowser) {
	language := a.language()
	title := i18n.Shared(language, "desktop.remote.browse.folders")
	count := len(b.folders) + len(b.files)
	if b.loading || count == 0 {
		text := i18n.Shared(language, "desktop.remote.browse.empty")
		switch {
		case b.loading:
			text = i18n.Shared(language, "native.loading")
		case b.readErr != "":
			text = ""
		}
		ui.Part("empty")
		ui.Row().FillWidth().Pad(12).Children(func() {
			ui.Paragraph(text, 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		})
		return
	}
	hint := i18n.Shared(language, "desktop.remote.browse.enterHint")
	b.list.Label = func(row int) string {
		switch {
		case row >= 0 && row < len(b.folders):
			return b.folders[row]
		case row >= len(b.folders) && row < len(b.folders)+len(b.files):
			return b.files[row-len(b.folders)]
		}
		return ""
	}
	ui.Part("rows")
	ui.List(&b.list, count, func(row ui.ListRow) {

		row.Element.Height(remoteFolderRowHeight).PadX(12).Gap(10).Items(ui.Center).Hover(ui.Look{}.Background(a.colors.Hover))
		if row.Index >= len(b.folders) {
			name := b.files[row.Index-len(b.folders)]
			row.Element.Children(func() {
				ui.Icon(icons.File).Size(15, 15).Shrink(0).Color(a.colors.Subtle.WithAlpha(0.7))
				ui.Text(name).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
			})
			return
		}
		name := b.folders[row.Index]
		row.Element.Children(func() {
			ui.Icon(icons.Folder).Size(15, 15).Shrink(0).Color(a.colors.Subtle)
			ui.Text(name).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			if b.repositories[name] {
				ui.Part("git")
				a.remoteTag(i18n.Shared(language, "desktop.remote.browse.git"), a.colors.Subtle)
			}
			ui.Text(hint).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
		})
	}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Label(title)
	if at, ok := b.list.Submitted(); ok && at >= 0 && at < len(b.folders) && !b.opening {
		dir := path.Join(b.dir, b.folders[at])
		ui.After(func() {
			a.performed("remote.browse.enter", surfaceButton)
			a.listRemoteFolder(dir)
		})
	}
}

// remoteBrowserFooter declares Choose Later, which ends the session, and Open, naming the folder
// it opens.
func (a *App) remoteBrowserFooter(b *remoteBrowser) {
	language := a.language()
	if b.containers != nil {
		a.remoteHostContainersFooter(language, b.containers)
		return
	}
	ui.Spacer()
	ui.Part("back")
	if ui.Button(i18n.Shared(language, "desktop.remote.browse.back")).Outline().Disabled(b.opening).Clicked() {
		ui.After(a.backFromRemoteBrowser)
	}
	label := i18n.Shared(language, "desktop.remote.browse.opening")
	if !b.opening {
		label = i18n.SharedFormat(language, "desktop.remote.browse.open", map[string]string{"name": path.Base(b.target())})
	}
	ui.Part("open")
	if ui.Button(label).Primary().Disabled(!b.openable()).Tooltip(b.target()).Clicked() {
		ui.After(a.openRemoteFolder)
	}
}
