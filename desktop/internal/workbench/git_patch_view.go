package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (a *App) drawGitPatchDialog(c ui.C, p *project) {
	s, lang := &p.patch, a.language()
	open := true
	description := i18n.SharedFormat(lang, "desktop.gitPatch.description", map[string]string{"name": s.name, "root": s.root})
	closed := ui.Modal(c, &open, i18n.Shared(lang, "desktop.gitPatch.applyTitle"),
		ui.ModalSpec{Description: description, Width: reviewDialogWidth, Height: reviewDialogHeight, NoClose: s.applying}, func() {
			ui.Column(c).Fill().Gap(10).Children(func() {
				// Options surface bar
				ui.Row(c).FillWidth().Shrink(0).Items(ui.Center).Gap(16).PadSides(8, 12, 8, 12).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
					stage, reverse := s.stage, s.reverse
					if ui.Checkbox(c, &stage, i18n.Shared(lang, "desktop.gitPatch.stage")).Disabled(s.applying).Clicked() {
						c.After(func() {
							a.performed("git.patch.stage", surfaceButton)
							s.stage = stage
							a.checkGitPatch(p)
						})
					}
					if ui.Checkbox(c, &reverse, i18n.Shared(lang, "desktop.gitPatch.reverse")).Disabled(s.applying).Clicked() {
						c.After(func() {
							a.performed("git.patch.reverse", surfaceButton)
							s.reverse = reverse
							a.checkGitPatch(p)
						})
					}
					ui.Row(c).Grow(1)
					a.commitOptionHelp(c, i18n.Shared(lang, "desktop.gitPatch.optionsInfo"))
				})
				if s.err != "" {
					ui.Row(c).FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadSides(8, 12, 8, 12).Radius(6).Background(a.theme.Danger.WithAlpha(0.08)).Stroke(1, a.theme.Danger.WithAlpha(0.32)).Children(func() {
						ui.Icon(c, icons.BannerWarning).Size(15, 15).Shrink(0).Color(a.theme.Danger)
						ui.Paragraph(c, s.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Grow(1)
					})
				}
				switch {
				case s.applying:
					ui.Column(c).Fill().Center().Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
						a.gitEmpty(c, i18n.Shared(lang, "desktop.gitPatch.applying"))
					})
				case s.checking:
					ui.Column(c).Fill().Center().Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
						a.gitEmpty(c, i18n.Shared(lang, "desktop.gitPatch.checking"))
					})
				default:
					ready := s.preview.Applicable && s.preview.ExpectedState != nil && *s.preview.ExpectedState != ""
					status, tint, statusIcon := i18n.Shared(lang, "desktop.gitPatch.blocked"), a.theme.Danger, icons.BannerWarning
					if ready {
						status, tint, statusIcon = i18n.Shared(lang, "desktop.gitPatch.ready"), a.colors.Success, icons.CircleCheck
					}
					summary := i18n.SharedFormat(lang, "desktop.gitPatch.summary", map[string]string{
						"count": strconv.Itoa(len(s.preview.Files)), "bytes": strconv.FormatUint(s.preview.ByteLength, 10),
					})
					ui.Column(c).FillWidth().Shrink(0).Gap(6).PadSides(9, 12, 9, 12).Radius(6).Background(tint.WithAlpha(0.08)).Stroke(1, tint.WithAlpha(0.30)).Children(func() {
						ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
							ui.Icon(c, statusIcon).Size(15, 15).Shrink(0).Color(tint)
							ui.Text(c, status).Color(tint).Weight(gfx.WeightSemibold).Grow(1).Ellipsis()
							ui.Text(c, summary).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
						})
						if s.preview.Diagnostic != "" {
							ui.Column(c).FillWidth().PadSides(6, 8, 6, 8).Radius(4).Background(a.colors.Ground.WithAlpha(0.55)).Children(func() {
								ui.Paragraph(c, s.preview.Diagnostic, 4).Mono().FontSize(a.theme.Metrics.FontSizeS - 1).Color(a.theme.Danger)
							})
						}
					})
					a.drawGitPatchFiles(c, p)
				}
			})
		}, func() {
			if ui.Button(c, i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Disabled(s.applying).Clicked() {
				open = false
			}
			if ui.Button(c, i18n.Shared(lang, "desktop.gitPatch.check")).Outline().Disabled(s.checking || s.applying).Clicked() {
				c.After(func() { a.performed("git.patch.check", surfaceButton); a.checkGitPatch(p) })
			}
			ready := !s.checking && a.gitPatchAvailable(p) && s.preview.Applicable && s.preview.ExpectedState != nil && *s.preview.ExpectedState != ""
			if ui.Button(c, i18n.Shared(lang, "desktop.gitPatch.apply")).Disabled(!ready).Clicked() {
				c.After(func() { a.applyGitPatch(p) })
			}
		})
	if (closed || !open) && !s.applying {
		c.After(func() { a.closeGitPatch(p) })
	}
}

func (a *App) drawGitPatchFiles(c ui.C, p *project) {
	s, lang := &p.patch, a.language()
	size := a.theme.Metrics.FontSizeS
	statSize := a.theme.Metrics.FontSizeS - 1
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
		ui.List(c, &s.list, len(s.preview.Files), func(row ui.ListRow) {
			file := s.preview.Files[row.Index]
			path := file.Path
			pathColor := a.colors.Text
			iconColor := a.colors.Subtle
			if file.OriginalPath != nil {
				path = i18n.SharedFormat(lang, "desktop.gitPatch.rename", map[string]string{"from": *file.OriginalPath, "to": file.Path})
				pathColor = a.colors.GitRenamed
				iconColor = a.colors.GitRenamed
			}
			row.Element.FillWidth().Height(reviewRowHeight + 8).Items(ui.Center).Gap(8).PadX(10).Tooltip(path).Children(func() {
				ui.Icon(row.C, icons.File).Size(14, 14).Shrink(0).Color(iconColor)
				ui.Text(row.C, path).FontSize(size).Color(pathColor).Ellipsis().Grow(1)
				if file.Additions == nil || file.Deletions == nil {
					ui.Row(row.C).Shrink(0).Height(18).Items(ui.Center).PadX(6).Radius(9).Background(a.colors.Subtle.WithAlpha(0.14)).Children(func() {
						ui.Text(row.C, i18n.Shared(lang, "desktop.gitPatch.binary")).FontSize(statSize).Color(a.colors.Subtle).Weight(gfx.WeightMedium)
					})
					return
				}
				ui.Row(row.C).Shrink(0).Items(ui.Center).Gap(6).Children(func() {
					ui.Row(row.C).Shrink(0).Height(18).Items(ui.Center).PadX(6).Radius(9).Background(a.colors.Success.WithAlpha(0.12)).Children(func() {
						ui.Text(row.C, i18n.SharedFormat(lang, "desktop.gitPatch.additions", map[string]string{"count": strconv.FormatUint(*file.Additions, 10)})).Mono().FontSize(statSize).Color(a.colors.Success).Weight(gfx.WeightMedium)
					})
					ui.Row(row.C).Shrink(0).Height(18).Items(ui.Center).PadX(6).Radius(9).Background(a.theme.Danger.WithAlpha(0.12)).Children(func() {
						ui.Text(row.C, i18n.SharedFormat(lang, "desktop.gitPatch.deletions", map[string]string{"count": strconv.FormatUint(*file.Deletions, 10)})).Mono().FontSize(statSize).Color(a.theme.Danger).Weight(gfx.WeightMedium)
					})
				})
			})
		}).Scrollbars().Grow(1).FillWidth()
	})
}
