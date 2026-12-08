package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Checks and review comments share one virtualized viewport. Each file, comment and
// reply is its own row, so a large review never declares all its controls in one paint.
func (a *App) drawPullRequestChecksAndReviews(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	checks := len(pr.checks)
	badgeSize := size - 1
	ui.List(c, &pr.reviewsList, 2+checks+len(pr.reviewRows), func(row ui.ListRow) {
		row.Element.FillWidth().PadSides(5, 14, 5, 14).Children(func() {
			ui.Column(row.C).FillWidth().Gap(4).Children(func() {
				switch {
				case row.Index == 0:
					ui.Text(row.C, i18n.Shared(lang, "desktop.github.checks")).Weight(gfx.WeightSemibold).FontSize(size)
					if pr.checksErr != "" {
						ui.Paragraph(row.C, pr.checksErr, 3).FontSize(size).Color(a.theme.Danger)
					}
					switch {
					case pr.detail.HeadSHA == nil || *pr.detail.HeadSHA == "":
						ui.Text(row.C, i18n.Shared(lang, "desktop.github.checksUnavailable")).FontSize(size).Color(a.colors.Subtle)
					case !pr.checksLoaded:
						ui.Text(row.C, i18n.Shared(lang, "desktop.github.loading")).FontSize(size).Color(a.colors.Subtle)
					case checks == 0:
						ui.Text(row.C, i18n.Shared(lang, "desktop.github.noChecks")).FontSize(size).Color(a.colors.Subtle)
					}
				case row.Index <= checks:
					check := pr.checks[row.Index-1]
					icon, color, label := a.checkLook(lang, check)
					ui.Row(row.C).FillWidth().Gap(8).Items(ui.Center).PadSides(6, 10, 6, 10).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
						ui.Icon(row.C, icon).Size(14, 14).Color(color).Shrink(0)
						if ui.Button(row.C, check.Name).Ghost().Disabled(check.DetailsURL == nil || *check.DetailsURL == "").Clicked() {
							url := *check.DetailsURL
							c.After(func() { a.openPullRequestInBrowser(url) })
						}
						ui.Spacer(row.C)
						ui.Row(row.C).Shrink(0).Height(18).Items(ui.Center).PadX(7).Radius(9).Background(color.WithAlpha(0.14)).Children(func() {
							ui.Text(row.C, label).FontSize(badgeSize).Weight(gfx.WeightMedium).Color(color)
						})
					})
				case row.Index == checks+1:
					ui.Row(row.C).Height(4).Shrink(0)
					ui.Text(row.C, i18n.Shared(lang, "desktop.github.reviewThreads")).Weight(gfx.WeightSemibold).FontSize(size)
					if pr.threadsErr != "" {
						ui.Paragraph(row.C, pr.threadsErr, 3).FontSize(size).Color(a.theme.Danger)
					}
					if len(pr.reviewRows) == 0 {
						ui.Text(row.C, i18n.Shared(lang, "desktop.github.noReviewThreads")).FontSize(size).Color(a.colors.Subtle)
					}
				default:
					entry := &pr.reviewRows[row.Index-checks-2]
					if entry.comment == nil {
						ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).PadSides(4, 2, 2, 2).Children(func() {
							ui.Icon(row.C, icons.File).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
							if ui.Button(row.C, entry.path).Ghost().Clicked() {
								c.After(func() { a.openReviewLine(p, pr, entry.path, nil) })
							}
						})
						return
					}
					comment := entry.comment
					leftPad := float32(0)
					if entry.reply {
						leftPad = 20
					}
					ui.Column(row.C).FillWidth().PadSides(0, 0, 0, leftPad).Children(func() {
						ui.Column(row.C).FillWidth().Gap(5).PadSides(8, 12, 8, 12).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
							ui.Row(row.C).FillWidth().Items(ui.Center).Gap(8).Children(func() {
								ui.Text(row.C, comment.Author.Login).FontSize(size).Weight(gfx.WeightSemibold)
								ui.Spacer(row.C)
								if !entry.reply {
									line := i18n.Shared(lang, "desktop.github.threadOutdated")
									if comment.Line != nil {
										line = i18n.SharedFormat(lang, "desktop.github.threadLine", map[string]string{"line": strconv.FormatUint(*comment.Line, 10)})
									}
									if ui.Button(row.C, line).Ghost().Clicked() {
										c.After(func() { a.openReviewLine(p, pr, comment.Path, comment.Line) })
									}
								}
							})
							a.drawPullRequestText(row.C, &entry.text, i18n.Shared(lang, "desktop.github.comment"), true)
						})
					})
				}
			})
		})
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
}

// checkLook is the icon, its color and the state text of one check.
func (a *App) checkLook(lang i18n.Language, check githubapi.CheckRun) (gfx.Icon, gfx.Color, string) {
	if !strings.EqualFold(check.Status, "completed") {
		return icons.LoaderCircle, a.colors.Subtle, i18n.Shared(lang, "desktop.github.checkRunning")
	}
	conclusion := ""
	if check.Conclusion != nil {
		conclusion = strings.ToLower(*check.Conclusion)
	}
	switch conclusion {
	case "success":
		return icons.CircleCheck, a.colors.Success, i18n.Shared(lang, "desktop.github.checkPassed")
	case "failure", "timed_out", "cancelled", "action_required", "startup_failure", "error":
		return icons.CircleX, a.theme.Danger, i18n.Shared(lang, "desktop.github.checkFailed")
	case "skipped", "neutral":
		return icons.Minus, a.colors.Subtle, i18n.Shared(lang, "desktop.github.checkSkipped")
	}
	return icons.CircleAlert, a.colors.Warning, i18n.Shared(lang, "desktop.github.checkUnknown")
}
