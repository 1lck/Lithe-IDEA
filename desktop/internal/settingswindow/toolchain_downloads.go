package settingswindow

import (
	"errors"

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

type toolDownloadReview struct {
	open     bool
	scope    *toolchainScope
	revision int
	tool     toolchain.Tool
	choice   toolchain.Download
}

func (w *window) toolDownloadChoices(language i18n.Language, scope *toolchainScope, tool *toolchain.Tool) {
	t := w.toolchains
	w.section(i18n.Shared(language, "desktop.toolDownloads.title"), i18n.Shared(language, "desktop.toolDownloads.help"), nil, func() {
		for _, choice := range tool.Downloads {
			ui.Key(choice.Approval)
			ui.Row().FillWidth().MinWidth(0).PadSides(2, 12, 8, 12).Items(ui.Center).Gap(8).Children(func() {
				ui.Text(choice.ID).FontSize(buildFont).Color(w.bp.text).Shrink(1).Ellipsis()
				ui.Text(choice.Version).FontSize(buildMono).Mono().Color(w.bp.sub).Shrink(1).Ellipsis()
				ui.Spacer()
				label := i18n.Shared(language, "desktop.toolDownloads.download")
				if choice.InstalledHome != "" {
					label = i18n.Shared(language, "desktop.toolchains.verifyRuntime")
				}
				if w.button(buttonSmall, label, t.busy()) {
					ui.After(func() {
						t.review = &toolDownloadReview{open: true, scope: scope, revision: scope.revision, tool: *tool, choice: choice}
					})
				}
			})
		}
	})
}

func (w *window) toolDownloadModal() {
	t := w.toolchains
	if t == nil || t.review == nil {
		return
	}
	r := t.review
	language := w.marketLanguage()
	choice := r.choice
	var cancelled, confirmed bool
	title := i18n.SharedFormat(language, "desktop.toolDownloads.confirm", map[string]string{"tool": toolchainName(&r.tool), "version": choice.Version})
	closed := ui.Modal(&r.open, title, ui.ModalSpec{Width: 620, Description: choice.PluginID}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			w.downloadReview(language, choice.ID, &CommandInstallDownload{Version: choice.Version, URL: choice.URL, Mirrors: choice.Mirrors, SHA256: choice.SHA256})
			ui.Wrap(i18n.Shared(language, "desktop.toolDownloads.help")).FontSize(12).Color(w.pal.muted)
		})
	}, func() {
		cancelled = ui.Button(i18n.Shared(language, "ui.cancel")).Outline().Clicked()
		confirmed = ui.Button(i18n.Shared(language, "desktop.marketplace.install")).Primary().Disabled(t.busy()).Clicked()
	})
	if closed || cancelled || confirmed {
		ui.After(func() {
			t.review = nil
			if confirmed && r.scope == t.current() && r.scope.revision == r.revision {
				t.beginPrepareRuntime(r.tool, &r.choice)
			}
		})
	}
}
