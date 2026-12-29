package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (a *App) drawPartialCherryPickDialog(p *project) {
	s, lang := &p.gitHistory.partialCherryPick, a.language()
	open := true
	description := i18n.SharedFormat(lang, "desktop.gitHistory.partialCherryPickDescription", map[string]string{
		"hash":    shortHash(s.revision),
		"subject": s.subject,
		"root":    s.root,
	})
	selected := s.selectedCount()
	closed := ui.Modal(&open, i18n.Shared(lang, "desktop.gitHistory.partialCherryPickTitle"),
		ui.ModalSpec{Description: description, Width: reviewDialogWidth, Height: reviewDialogHeight, NoClose: s.applying}, func() {
			ui.Column().Fill().Gap(10).Children(func() {
				// Options surface bar
				ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadSides(8, 12, 8, 12).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
					countText := i18n.SharedFormat(lang, "desktop.gitHistory.partialCherryPickCount", map[string]string{
						"selected": strconv.Itoa(selected),
						"total":    strconv.Itoa(len(s.files)),
					})
					ui.Text(countText).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
					ui.Part("selectAll")
					if ui.Button(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickSelectAll")).Small().Outline().Shrink(0).Disabled(s.loading || s.applying || selected == len(s.files)).Clicked() {
						ui.After(func() {
							a.performed("git.partialCherryPick.selectAll", surfaceButton)
							a.setAllPartialCherryPickFiles(p, true)
						})
					}
					ui.Part("deselectAll")
					if ui.Button(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickDeselectAll")).Small().Outline().Shrink(0).Disabled(s.loading || s.applying || selected == 0).Clicked() {
						ui.After(func() {
							a.performed("git.partialCherryPick.deselectAll", surfaceButton)
							a.setAllPartialCherryPickFiles(p, false)
						})
					}
					ui.Spacer()
					stage := s.stage
					ui.Part("stage")
					if ui.Checkbox(&stage, i18n.Shared(lang, "desktop.gitPatch.stage")).Shrink(0).Disabled(s.loading || s.applying).Changed() {
						a.performed("git.partialCherryPick.stage", surfaceButton)
						s.stage = stage
						a.checkPartialCherryPick(p)
						if canvas := ui.Canvas(); canvas != nil {
							canvas.RequestFrame()
						}
					}
					a.commitOptionHelp(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickInfo"))
				})
				if s.err != "" {
					ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadSides(8, 12, 8, 12).Radius(6).Background(a.theme.Danger.WithAlpha(0.08)).Stroke(1, a.theme.Danger.WithAlpha(0.32)).Children(func() {
						ui.Icon(icons.BannerWarning).Size(15, 15).Shrink(0).Color(a.theme.Danger)
						ui.Paragraph(s.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Grow(1)
					})
				}
				switch {
				case s.loading:
					ui.Column().Fill().Center().Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
						a.gitEmpty(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickLoading"))
					})
				case len(s.files) == 0 && s.err == "":
					ui.Column().Fill().Center().Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
						a.gitEmpty(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickEmptyCommit"))
					})
				case len(s.files) == 0:
					ui.Spacer()
				case s.applying:
					ui.Column().Fill().Center().Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
						a.gitEmpty(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickApplying"))
					})
				default:
					a.drawPartialCherryPickStatus(p, selected)
					a.drawPartialCherryPickFiles(p)
				}
			})
		}, func() {
			ui.Part("cancel")
			if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Disabled(s.applying).Clicked() {
				open = false
			}
			ui.Part("check")
			if ui.Button(i18n.Shared(lang, "desktop.gitPatch.check")).Outline().Disabled(s.loading || s.checking || s.applying || selected == 0).Clicked() {
				ui.After(func() {
					a.performed("git.partialCherryPick.check", surfaceButton)
					a.checkPartialCherryPick(p)
				})
			}
			ready := !s.loading && !s.checking && !s.applying && a.gitPatchAvailable(p) && selected > 0 && s.previewReady()
			ui.Part("apply")
			if ui.Button(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickApply")).Primary().Disabled(!ready).Clicked() {
				ui.After(func() { a.applyPartialCherryPick(p) })
			}
		})
	if (closed || !open) && !s.applying {
		ui.After(func() { a.closePartialCherryPick(p) })
	}
}

func (a *App) drawPartialCherryPickStatus(p *project, selected int) {
	s, lang := &p.gitHistory.partialCherryPick, a.language()
	switch {
	case selected == 0:
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadSides(9, 12, 9, 12).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickSelectPrompt")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Grow(1).Ellipsis()
		})
	case s.checking:
		ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadSides(9, 12, 9, 12).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.gitHistory.partialCherryPickChecking")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Grow(1).Ellipsis()
		})
	case s.err != "" && s.preview.ExpectedState == nil && !s.preview.Applicable && s.preview.Diagnostic == "" && s.preview.ByteLength == 0:
		// Error banner above already explains the failure.
		return
	default:
		ready := s.previewReady()
		status, tint, statusIcon := i18n.Shared(lang, "desktop.gitPatch.blocked"), a.theme.Danger, icons.BannerWarning
		if ready {
			status, tint, statusIcon = i18n.Shared(lang, "desktop.gitPatch.ready"), a.colors.Success, icons.CircleCheck
		}
		summary := i18n.SharedFormat(lang, "desktop.gitPatch.summary", map[string]string{
			"count": strconv.Itoa(len(s.preview.Files)),
			"bytes": strconv.FormatUint(s.preview.ByteLength, 10),
		})
		ui.Column().FillWidth().Shrink(0).Gap(6).PadSides(9, 12, 9, 12).Radius(6).Background(tint.WithAlpha(0.08)).Stroke(1, tint.WithAlpha(0.30)).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Icon(statusIcon).Size(15, 15).Shrink(0).Color(tint)
				ui.Text(status).Color(tint).Weight(gfx.WeightSemibold).Grow(1).Ellipsis()
				ui.Text(summary).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
			})
			if s.preview.Diagnostic != "" {
				ui.Column().FillWidth().PadSides(6, 8, 6, 8).Radius(4).Background(a.colors.Ground.WithAlpha(0.55)).Children(func() {
					ui.Paragraph(s.preview.Diagnostic, 4).Mono().FontSize(a.theme.Metrics.FontSizeS - 1).Color(a.theme.Danger)
				})
			}
		})
	}
}

func partialCherryPickDisplayPath(lang i18n.Language, file core.GitPatchFile) string {
	if file.OriginalPath != nil {
		return i18n.SharedFormat(lang, "desktop.gitPatch.rename", map[string]string{
			"from": *file.OriginalPath,
			"to":   file.Path,
		})
	}
	return file.Path
}

func (a *App) drawPartialCherryPickFiles(p *project) {
	s, lang := &p.gitHistory.partialCherryPick, a.language()
	size := a.theme.Metrics.FontSizeS
	statSize := a.theme.Metrics.FontSizeS - 1
	ui.Column().FillWidth().Grow(1).MinHeight(0).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
		ui.List(&s.list, len(s.files), func(row ui.ListRow) {
			file := s.files[row.Index]
			key := partialCherryPickFileKey(file)
			displayPath := partialCherryPickDisplayPath(lang, file)
			pathColor, iconColor := a.colors.Text, a.colors.Subtle
			if file.OriginalPath != nil {
				pathColor, iconColor = a.colors.GitRenamed, a.colors.GitRenamed
			}
			checked := s.selected[key]
			row.Element.FillWidth().Height(reviewRowHeight + 8).Items(ui.Center).Gap(8).PadX(10).Tooltip(displayPath).Children(func() {
				ui.Part("check")
				if a.treeCheckbox(&checked, displayPath).Disabled(s.applying).Changed() {
					a.performed("git.partialCherryPick.selectFile", surfaceButton)
					a.setPartialCherryPickFile(p, key, checked)
				}
				ui.Icon(icons.File).Size(14, 14).Shrink(0).Color(iconColor)
				ui.Text(displayPath).FontSize(size).Color(pathColor).Ellipsis().Grow(1).MinWidth(0)
				if file.Additions == nil || file.Deletions == nil {
					ui.Row().Shrink(0).Height(18).Items(ui.Center).PadX(6).Radius(9).Background(a.colors.Subtle.WithAlpha(0.14)).Children(func() {
						ui.Text(i18n.Shared(lang, "desktop.gitPatch.binary")).FontSize(statSize).Color(a.colors.Subtle).Weight(gfx.WeightMedium).Shrink(0)
					})
					return
				}
				ui.Row().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
					ui.Row().Shrink(0).Height(18).Items(ui.Center).PadX(6).Radius(9).Background(a.colors.Success.WithAlpha(0.12)).Children(func() {
						ui.Text(i18n.SharedFormat(lang, "desktop.gitPatch.additions", map[string]string{"count": strconv.FormatUint(*file.Additions, 10)})).Mono().FontSize(statSize).Color(a.colors.Success).Weight(gfx.WeightMedium).Shrink(0)
					})
					ui.Row().Shrink(0).Height(18).Items(ui.Center).PadX(6).Radius(9).Background(a.theme.Danger.WithAlpha(0.12)).Children(func() {
						ui.Text(i18n.SharedFormat(lang, "desktop.gitPatch.deletions", map[string]string{"count": strconv.FormatUint(*file.Deletions, 10)})).Mono().FontSize(statSize).Color(a.theme.Danger).Weight(gfx.WeightMedium).Shrink(0)
					})
				})
			})
		}).Scrollbars().Grow(1).FillWidth()
	})
}
