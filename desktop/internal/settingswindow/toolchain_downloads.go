package settingswindow

import (
	"errors"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/ui"
)

// Keep download-specific recovery advice out of server dependency repairs.
type toolDownloadError struct{ error }

func (e *toolDownloadError) Unwrap() error { return e.error }

func (e *toolDownloadError) message(language i18n.Language) string {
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
				if ui.Select(&r.release, lines, func(index int) string { return r.releases[index].label }).Width(140).Label(versionLabel).Changed() {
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
				}).FillWidth().Label(vendorLabel)
			})
			field(i18n.Shared(language, "desktop.toolDownloads.location"), func() {
				location := i18n.Shared(language, "desktop.toolDownloads.locationManaged")
				if choice.InstalledHome != "" {
					location = choice.InstalledHome
				}
				ui.Text(location).FontSize(13).Color(w.pal.text).Shrink(1).Ellipsis()
			})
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
		confirmed = ui.Button(label).Primary().Disabled(t.busy()).Clicked()
	})
	if closed || cancelled || confirmed {
		ui.After(func() {
			t.review = nil
			if confirmed && r.scope == t.current() && r.scope.revision == r.revision {
				t.beginPrepareRuntime(r.tool, &choice)
			}
		})
	}
}
