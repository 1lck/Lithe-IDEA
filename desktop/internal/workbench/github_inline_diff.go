package workbench

import (
	"context"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// A nil entry has not entered the viewport yet. Keep each parsed snapshot
// across folds, tab switches and virtual list remounts.
type pullRequestInlineDiff struct {
	collapsed bool
	openAfter bool
	cancel    context.CancelFunc
	file      *core.GitDiffFile
	digits    int
	columns   int
}

func (pr *pullRequestTab) resetInlineDiffs() {
	for _, d := range pr.inlineDiffs {
		if d != nil && d.cancel != nil {
			d.cancel()
		}
	}
	pr.inlineDiffs = nil
	pr.diffCancel = nil
}

func (a *App) ensurePullRequestInlineDiff(p *project, pr *pullRequestTab, index int) *pullRequestInlineDiff {
	if d := pr.inlineDiffs[index]; d != nil {
		return d
	}
	d := &pullRequestInlineDiff{}
	pr.inlineDiffs[index] = d
	file := pr.files[index]
	kernel, ok := a.kernel.(pullRequestPatchParser)
	if !ok || !pullRequestHasPatch(file) {
		return d
	}
	root, gen := pr.root, pr.detailGen
	d.cancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		parsed, err := parsePullRequestPatch(ctx, kernel, root, file)
		a.githubOperationFailedIn(ctx, "github_pull_request_diff", err)
		var digits, columns int
		if parsed != nil {
			digits = diffNumberWidth(parsed.Lines)
			// Size the horizontal range off the UI thread. Byte length is a
			// conservative estimate for wide glyphs; tabs display as four spaces.
			for _, line := range parsed.Lines {
				columns = max(columns, len(line.Content)+3*strings.Count(line.Content, "\t"))
			}
		}
		return func(a *App) {
			if !pr.open || pr.detailGen != gen || index >= len(pr.inlineDiffs) || pr.inlineDiffs[index] != d {
				return
			}
			d.cancel, d.file, d.digits, d.columns = nil, parsed, digits, columns
			if d.openAfter && p.selectedPullRequestTab(p.docs.group) == pr && pr.tab == pullRequestFiles {
				d.openAfter = false
				if parsed == nil {
					pr.diffErr = i18n.Shared(a.language(), "desktop.github.diff.unavailable")
					return
				}
				a.openPullRequestDiff(p, pr, file, parsed)
			}
		}
	})
	return d
}

func (a *App) drawPullRequestInlineDiffs(p *project, pr *pullRequestTab) {
	if pr.inlineDiffs == nil {
		pr.inlineDiffs = make([]*pullRequestInlineDiff, len(pr.files))
		pr.diffCancel = pr.resetInlineDiffs
	}
	lang := a.language()
	ui.List(&pr.filesList, len(pr.files), func(row ui.ListRow) {
		file := pr.files[row.Index]
		d := a.ensurePullRequestInlineDiff(p, pr, row.Index)
		row.Element.FillWidth().PadSides(6, pullRequestEditorPad, 4, pullRequestEditorPad).Children(func() {
			ui.Key(file.Path)
			ui.Column().FillWidth().Radius(6).Stroke(1, a.colors.Line).Clip().Children(func() {
				ui.Row().FillWidth().Height(32).Items(ui.Center).Gap(6).PadX(8).Background(a.colors.Panel).Children(func() {
					icon, action := icons.ChevronDown, i18n.SharedFormat(lang, "desktop.github.inlineDiff.collapse", map[string]string{"path": file.Path})
					if d.collapsed {
						icon, action = icons.ChevronRight, i18n.SharedFormat(lang, "desktop.github.inlineDiff.expand", map[string]string{"path": file.Path})
					}
					ui.Part("toggle")
					_, arrow := a.toolIconButton(action, icon, false, false)
					ui.Part("path")
					if ui.Button(file.Path).Ghost().Shrink(1).MinWidth(0).Tooltip(file.Path).Clicked() || arrow {
						ui.After(func() { d.collapsed = !d.collapsed })
					}
					ui.Spacer()
					a.agentDiffCounts(int(file.Additions), int(file.Deletions))
					ui.Part("diff")
					if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.diff.open"), icons.Columns2, false, d.file == nil && d.cancel == nil); hit {
						ui.After(func() {
							pr.diffErr = ""
							if d.cancel != nil {
								d.openAfter = true
								return
							}
							a.openPullRequestDiff(p, pr, file, d.file)
						})
					}
				})
				if !d.collapsed {
					a.drawPullRequestPatch(d)
				}
			})
		})
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
}

func (a *App) drawPullRequestPatch(d *pullRequestInlineDiff) {
	if d.file == nil {
		message := i18n.Shared(a.language(), "desktop.github.diff.unavailable")
		if d.cancel != nil {
			message = i18n.Shared(a.language(), "desktop.github.loading")
		}
		ui.Paragraph(message, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Pad(8)
		return
	}
	cell := ui.Canvas().TextWidthStyle("0", gfx.TextStyle{Size: agentDiffLineSize, Mono: true})
	gutter, sign := float32(2*d.digits+1)*cell+12, cell+4
	width := gutter + sign + float32(d.columns)*cell + 24
	lines := d.file.Lines
	// Keep a single virtual List for the files. Within each scroll area,
	// fixed-height spacers stand in for the lines outside the viewport.
	const visible, height = 24, 18
	area := ui.Scroll().Sideways().MinContentWidth(width).Scrollbars().FillWidth().Height(float32(min(len(lines), visible)*height) + 8).Shrink(0)
	first := min(max(0, int(area.ScrollState().Offset/height)-2), max(0, len(lines)-visible))
	end := min(len(lines), first+visible+5)
	area.Children(func() {
		ui.Slot().Height(float32(first * height)).Shrink(0)
		for i := first; i < end; i++ {
			line := lines[i]
			ui.KeyInt(i)
			ui.Row().FillWidth().MinWidth(width).Height(height).Shrink(0).Children(func() {
				if line.LineType == "header" {
					t := a.agentTokens()
					ui.Row().Fill().PadX(8).Background(t.diffHunkBg).Items(ui.Center).Children(func() {
						ui.Text(agentDiffCode(line.Content)).Mono().FontSize(agentDiffLineSize).Color(t.textMuted).Shrink(0)
					})
					return
				}
				a.drawUnifiedDiffLine(line, diffUnifiedLabel(line.OldLine, line.NewLine, d.digits), gutter, sign)
			})
		}
		ui.Slot().Height(float32((len(lines) - end) * height)).Shrink(0)
	})
}
