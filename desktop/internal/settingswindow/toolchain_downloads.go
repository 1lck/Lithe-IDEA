package settingswindow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// Keep download-specific recovery advice out of server dependency repairs.
type toolDownloadError struct{ error }

func (e *toolDownloadError) Unwrap() error { return e.error }

func (e *toolDownloadError) message(language i18n.Language) string {
	// The two destinations the host refuses before downloading: a folder inside an open
	// project becomes workspace code, and the client's own installation is the release
	// baseline. Both name where the installation may go instead.
	if errors.Is(e.error, pluginservice.ErrTargetInWorkspace) {
		return i18n.Shared(language, "desktop.toolDownloads.locationProject")
	}
	if errors.Is(e.error, pluginruntime.ErrTargetPackage) {
		return i18n.Shared(language, "desktop.toolDownloads.locationInstalledPackage")
	}
	var rejection *core.MarketplaceRejection
	if errors.As(e.error, &rejection) {
		switch rejection.Code {
		case "plugin.managedRuntime.unavailable":
			return i18n.Shared(language, "desktop.toolDownloads.changed")
		case "plugin.managedRuntime.invalidResolution":
			return i18n.Shared(language, "desktop.toolDownloads.mismatch")
		}
	}

	return i18n.Shared(language, "desktop.toolDownloads.failed")
}

// toolDownloadReview is the open download dialog: the tool as it was when the dialog opened
// and the chosen release line and vendor build within it.
type toolDownloadReview struct {
	open     bool
	scope    *toolchainScope
	revision int
	tool     toolchain.Tool
	releases []toolDownloadLine
	release  int
	vendor   int
	// location is the required field: empty until the user enters a folder or picks
	// Managed with the plugin, which managed marks while the field still shows its words.
	location string
	managed  bool
	menu     bool
	// parent is the folder the user browsed to; the field then follows the chosen build's
	// folder name in it until the user edits the field.
	parent, suggested string
}

// toolDownloadFolder names a build's folder inside a browsed parent, like
// eclipse-temurin-21.0.13.1.
func toolDownloadFolder(choice *toolchain.Download) string {
	vendor := choice.Vendor
	if vendor == "" {
		vendor = choice.ID
	}
	var name strings.Builder
	for _, r := range strings.ToLower(vendor + "-" + choice.Version) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' {
			name.WriteRune(r)
		} else if !strings.HasSuffix(name.String(), "-") {
			name.WriteRune('-')
		}
	}
	return strings.Trim(name.String(), "-")
}

// toolDownloadTarget is the absolute folder the field names, with a leading ~ for the home
// folder; ok is false for an empty or relative entry.
func toolDownloadTarget(location string) (string, bool) {
	location = strings.TrimSpace(location)
	if location == "~" || strings.HasPrefix(location, "~/") || strings.HasPrefix(location, "~"+string(filepath.Separator)) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		location = filepath.Join(home, location[1:])
	}
	if location == "" || !filepath.IsAbs(location) {
		return "", false
	}
	return filepath.Clean(location), true
}

// toolDownloadLine is one release line: the indexes into the tool's downloads that share it.
type toolDownloadLine struct {
	label     string
	downloads []int
}

// toolDownloadLines groups adjacent downloads of one plugin and release line. Core orders the
// downloads newest line first and by vendor within a line, so the dialog only presents them.
func toolDownloadLines(downloads []toolchain.Download) []toolDownloadLine {
	var lines []toolDownloadLine
	previous := ""
	for index, choice := range downloads {
		release := choice.Release
		if release == "" {
			release = choice.Version
		}
		key := choice.PluginID + "\x00" + release
		if len(lines) == 0 || key != previous {
			lines = append(lines, toolDownloadLine{label: release})
		}
		previous = key
		last := &lines[len(lines)-1]
		last.downloads = append(last.downloads, index)
	}
	return lines
}

// toolDownloadVendorLabel names a vendor build with its exact version and architecture.
func toolDownloadVendorLabel(choice *toolchain.Download) string {
	vendor := choice.Vendor
	if vendor == "" {
		vendor = choice.ID
	}
	return strings.Join([]string{vendor, choice.Version, choice.Arch}, "  ")
}

// toolDownloadEntry is the link in a tool's choices that opens the download dialog; it shows
// only when the tool's plugins offer downloads and the host can install them.
func (w *window) toolDownloadEntry(language i18n.Language, scope *toolchainScope, tool *toolchain.Tool, opened func()) {
	t := w.toolchains
	if len(tool.Downloads) == 0 || t.runtimeEffect == nil || tool.ManagedOnly {
		return
	}
	label := i18n.SharedFormat(language, "desktop.toolDownloads.open", map[string]string{"tool": toolchainName(tool)})
	if w.button(buttonLinkSmall, label, t.busy()) {
		if opened != nil {
			opened()
		}
		review := &toolDownloadReview{open: true, scope: scope, revision: scope.revision, tool: *tool, releases: toolDownloadLines(tool.Downloads)}
		ui.After(func() { t.review = review })
	}
}

func (w *window) toolDownloadModal() {
	t := w.toolchains
	if t == nil || t.review == nil {
		return
	}
	r := t.review
	if len(r.releases) == 0 {
		t.review = nil
		return
	}
	language := w.marketLanguage()
	r.release = min(max(r.release, 0), len(r.releases)-1)
	line := &r.releases[r.release]
	r.vendor = min(max(r.vendor, 0), len(line.downloads)-1)
	choice := r.tool.Downloads[line.downloads[r.vendor]]
	if r.parent != "" && r.location == r.suggested {
		r.location = filepath.Join(r.parent, toolDownloadFolder(&choice))
		r.suggested = r.location
	}
	managedWords := i18n.Shared(language, "desktop.toolDownloads.locationManaged")
	busy := t.busy()
	var target string
	var cancelled, confirmed bool
	title := i18n.SharedFormat(language, "desktop.toolDownloads.title", map[string]string{"tool": toolchainName(&r.tool)})
	closed := ui.Modal(&r.open, title, ui.ModalSpec{Width: 520, Description: choice.PluginID}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			field := func(label string, value func()) {
				ui.Row().FillWidth().MinWidth(0).Gap(10).Items(ui.Center).Children(func() {
					ui.Row().Width(72).Shrink(0).Children(func() {
						ui.Text(label).FontSize(13).Color(w.pal.muted).Ellipsis()
					})
					ui.Row().Grow(1).Shrink(1).MinWidth(0).Children(value)
				})
			}
			versionLabel := i18n.Shared(language, "desktop.toolDownloads.version")
			field(versionLabel, func() {
				ui.Part("version")
				lines := make([]int, len(r.releases))
				for index := range lines {
					lines[index] = index
				}
				if ui.Select(&r.release, lines, func(index int) string { return r.releases[index].label }).Width(140).Label(versionLabel).Disabled(busy).Changed() && !busy {
					r.vendor = 0
				}
			})
			vendorLabel := i18n.Shared(language, "desktop.toolDownloads.vendor")
			field(vendorLabel, func() {
				ui.Part("vendor")
				vendors := make([]int, len(line.downloads))
				for index := range vendors {
					vendors[index] = index
				}
				ui.Select(&r.vendor, vendors, func(index int) string {
					return toolDownloadVendorLabel(&r.tool.Downloads[line.downloads[index]])
				}).FillWidth().Label(vendorLabel).Disabled(busy)
			})
			field(i18n.Shared(language, "desktop.toolDownloads.location"), func() {
				w.toolDownloadLocation(language, r, &choice, busy)
			})
			if !r.managed && strings.TrimSpace(r.location) != "" {
				if _, ok := toolDownloadTarget(r.location); !ok {
					ui.Wrap(i18n.Shared(language, "desktop.toolDownloads.locationInvalid")).FontSize(12).Color(w.pal.warning)
				}
			}
			ui.Wrap(i18n.Shared(language, "desktop.plugins.commandInstallDownloadNetwork") + " " + i18n.Shared(language, "desktop.toolDownloads.help")).FontSize(12).Color(w.pal.muted)
			ui.Column().FillWidth().Gap(2).Pad(8).Radius(6).Background(w.pal.card).Stroke(1, w.pal.line).Children(func() {
				ui.Wrap(choice.URL).Mono().FontSize(11).Color(w.pal.text)
				for _, mirror := range choice.Mirrors {
					ui.Wrap(i18n.Shared(language, "desktop.plugins.commandInstallMirror") + "  " + mirror).Mono().FontSize(11).Color(w.pal.muted)
				}
				ui.Wrap(i18n.Shared(language, "desktop.plugins.commandInstallDigest") + "  " + choice.SHA256).Mono().FontSize(11).Color(w.pal.muted)
			})
		})
	}, func() {
		cancelled = ui.Button(i18n.Shared(language, "ui.cancel")).Outline().Clicked()
		label := i18n.Shared(language, "desktop.toolDownloads.download")
		if choice.InstalledHome != "" {
			label = i18n.Shared(language, "desktop.toolchains.verifyRuntime")
		}
		// The footer is declared after the field, so it sees this frame's edit.
		if r.managed && r.location != managedWords {
			r.managed = false
		}
		located := false
		target, located = toolDownloadTarget(r.location)
		ready := r.managed || located
		confirmed = ui.Button(label).Primary().Disabled(busy || !ready).Clicked() && !busy && ready
	})
	if closed || cancelled || confirmed {
		ui.After(func() {
			t.review = nil
			if confirmed && !t.busy() && r.scope == t.current() && r.scope.revision == r.revision {
				if !r.managed {
					choice.Target = target
				}
				t.beginPrepareRuntime(r.tool, &choice)
			}
		})
	}
}

// toolDownloadLocation is the required location field: a folder the user types or browses
// to, or, from the field's menu, Managed with the plugin.
func (w *window) toolDownloadLocation(language i18n.Language, r *toolDownloadReview, choice *toolchain.Download, disabled bool) {
	b := &w.bp
	managed := i18n.Shared(language, "desktop.toolDownloads.locationManaged")
	label := i18n.Shared(language, "desktop.toolDownloads.location")
	if disabled {
		r.menu = false
	}
	ui.Row().FillWidth().MinWidth(0).Gap(6).Items(ui.Center).Children(func() {
		var anchor ui.Box
		row := ui.Row().Grow(1).Shrink(1).MinWidth(0).Height(28).PadSides(0, 2, 0, 8).Gap(4).Items(ui.Center).Radius(6).Border(1, b.line).Background(b.surface)
		if disabled {
			row = row.Opacity(0.62)
		}
		anchor = row.Children(func() {
			ui.Part("field")
			ui.TextFieldBase(&r.location, label, i18n.Shared(language, "desktop.toolDownloads.locationPlaceholder")).Grow(1).Shrink(1).MinWidth(0).FillHeight().FontSize(13).Color(b.text).Disabled(disabled)
			ui.Part("options")
			options := i18n.Shared(language, "desktop.toolDownloads.locationOptions")
			button := ui.ButtonBase(options).Size(24, 24).Shrink(0).Radius(5).Center().Hover(ui.Look{}.Background(b.hover)).Tooltip(options)
			if disabled {
				button = button.Disabled(true).Opacity(0.45)
			}
			if button.Clicked() && !disabled {
				r.menu = !r.menu
			}
			button.Children(func() { ui.Icon(icons.ChevronDown).Size(12, 12).Color(b.sub) })
		})
		ui.Menu(anchor, &r.menu, func(menu *ui.MenuItems) {
			if menu.Item(managed).Checked(r.managed).Clicked() {
				r.location, r.managed, r.parent, r.suggested = managed, true, "", ""
			}
		})
		ui.Part("browse")
		if w.button(buttonSmall, i18n.Shared(language, "desktop.pluginSettings.browse"), disabled) {
			folder := toolDownloadFolder(choice)
			// The native picker runs a modal message loop on Windows, so it must run after paint.
			ui.After(func() {
				if !w.toolchains.busy() {
					w.pickToolDownloadParent(r, folder, label)
				}
			})
		}
		ui.Part("help")
		w.infoButton(i18n.Shared(language, "desktop.toolDownloads.locationHelp"))
	})
}

// pickToolDownloadParent fills the field with the chosen build's folder inside the folder
// the user picks.
func (w *window) pickToolDownloadParent(r *toolDownloadReview, folder, title string) {
	defer w.inv.Invalidate()
	path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: title})
	// log-exempt: 用户取消：关闭目录选择器不修改下载位置。
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		w.toolchains.failed = err
		reportSettingsError(w.ctrl.opts, "toolchain_download_directory_pick", err)
		return
	}
	if path != "" && w.toolchains.review == r && !w.toolchains.busy() {
		r.parent, r.managed = path, false
		r.location = filepath.Join(path, folder)
		r.suggested = r.location
	}
}
