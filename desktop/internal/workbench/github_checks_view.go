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
// The page reads as IDEA's grouped details: a section header with a count, flat check
// rows that open their details on click, then review threads grouped under their file.
func (a *App) drawPullRequestChecksAndReviews(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	checks := len(pr.checks)
	ui.List(c, &pr.reviewsList, 2+checks+len(pr.reviewRows), func(row ui.ListRow) {
		switch {
		case row.Index == 0:
			row.Element.FillWidth().PadSides(12, pullRequestEditorPad, 4, pullRequestEditorPad).Children(func() {
				ui.Column(row.C).FillWidth().Gap(4).Children(func() {
					a.pullRequestSectionHeader(row.C, i18n.Shared(lang, "desktop.github.checks"), checks)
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
				})
			})
		case row.Index <= checks:
			check := pr.checks[row.Index-1]
			icon, color, label := a.checkLook(lang, check)
			url := ""
			if check.DetailsURL != nil {
				url = *check.DetailsURL
			}
			line := row.Element.FillWidth().Height(rowHeight + 4).PadX(pullRequestEditorPad).Items(ui.Center).Gap(8)
			if url != "" {
				line = line.Hover(ui.Look{}.Background(a.colors.Hover))
			}
			line.Children(func() {
				ui.Icon(row.C, icon).Size(14, 14).Color(color).Shrink(0)
				name := ui.Text(row.C, check.Name).FontSize(size).Ellipsis().Shrink(1).MinWidth(0)
				if url == "" {
					name.Color(a.colors.Subtle)
				}
				ui.Spacer(row.C)
				ui.Text(row.C, label).FontSize(size).Color(color).Shrink(0)
			})
			if url != "" && row.Element.Clicked() {
				c.After(func() { a.openPullRequestInBrowser(url) })
			}
		case row.Index == checks+1:
			row.Element.FillWidth().PadSides(16, pullRequestEditorPad, 4, pullRequestEditorPad).Children(func() {
				ui.Column(row.C).FillWidth().Gap(4).Children(func() {
					a.pullRequestSectionHeader(row.C, i18n.Shared(lang, "desktop.github.reviewThreads"), pullRequestThreadCount(pr.reviewRows))
					if pr.threadsErr != "" {
						ui.Paragraph(row.C, pr.threadsErr, 3).FontSize(size).Color(a.theme.Danger)
					}
					if len(pr.reviewRows) == 0 {
						ui.Text(row.C, i18n.Shared(lang, "desktop.github.noReviewThreads")).FontSize(size).Color(a.colors.Subtle)
					}
				})
			})
		default:
			entry := &pr.reviewRows[row.Index-checks-2]
			if entry.comment == nil {
				row.Element.FillWidth().PadSides(8, pullRequestEditorPad, 2, pullRequestEditorPad).Children(func() {
					ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
						ui.Icon(row.C, icons.File).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
						if ui.Button(row.C, entry.path).Ghost().Shrink(1).MinWidth(0).Clicked() {
							c.After(func() { a.openReviewLine(p, pr, entry.path, nil) })
						}
					})
				})
				return
			}
			comment := entry.comment
			// A thread is indented under its file; its replies hang one step further in.
			left := float32(pullRequestEditorPad + 20)
			if entry.reply {
				left += 20
			}
			row.Element.FillWidth().PadSides(3, pullRequestEditorPad, 3, left).Children(func() {
				ui.Column(row.C).FillWidth().Gap(4).PadSides(8, 12, 10, 12).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
					ui.Row(row.C).FillWidth().Items(ui.Center).Gap(8).Children(func() {
						ui.Text(row.C, comment.Author.Login).FontSize(size).Weight(gfx.WeightSemibold).Ellipsis().Shrink(1).MinWidth(0)
						ui.Spacer(row.C)
						if !entry.reply {
							line := i18n.Shared(lang, "desktop.github.threadOutdated")
							if comment.Line != nil {
								line = i18n.SharedFormat(lang, "desktop.github.threadLine", map[string]string{"line": strconv.FormatUint(*comment.Line, 10)})
							}
							if ui.Button(row.C, line).Ghost().Shrink(0).Clicked() {
								c.After(func() { a.openReviewLine(p, pr, comment.Path, comment.Line) })
							}
						}
					})
					a.drawPullRequestText(row.C, &entry.text, i18n.Shared(lang, "desktop.github.comment"), true)
				})
			})
		}
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
}

// pullRequestSectionHeader is a group title with its item count in secondary text.
func (a *App) pullRequestSectionHeader(c ui.C, title string, count int) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(6).Children(func() {
		ui.Text(c, title).Weight(gfx.WeightSemibold)
		if count > 0 {
			ui.Text(c, strconv.Itoa(count)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		}
	})
}

// pullRequestThreadCount counts thread roots; files and replies are their own rows.
func pullRequestThreadCount(rows []pullRequestReviewRow) int {
	count := 0
	for _, row := range rows {
		if row.comment != nil && !row.reply {
			count++
		}
	}
	return count
}

// The states a check run is presented in.
const (
	checkStateRunning = iota
	checkStatePassed
	checkStateFailed
	checkStateSkipped
	checkStateUnknown
)

// checkState classifies a check run by its status and conclusion.
func checkState(check githubapi.CheckRun) int {
	if !strings.EqualFold(check.Status, "completed") {
		return checkStateRunning
	}
	conclusion := ""
	if check.Conclusion != nil {
		conclusion = strings.ToLower(*check.Conclusion)
	}
	switch conclusion {
	case "success":
		return checkStatePassed
	case "failure", "timed_out", "cancelled", "action_required", "startup_failure", "error":
		return checkStateFailed
	case "skipped", "neutral":
		return checkStateSkipped
	}
	return checkStateUnknown
}

// checkLook is the icon, its color and the state text of one check.
func (a *App) checkLook(lang i18n.Language, check githubapi.CheckRun) (gfx.Icon, gfx.Color, string) {
	switch checkState(check) {
	case checkStateRunning:
		return icons.LoaderCircle, a.colors.Subtle, i18n.Shared(lang, "desktop.github.checkRunning")
	case checkStatePassed:
		return icons.CircleCheck, a.colors.Success, i18n.Shared(lang, "desktop.github.checkPassed")
	case checkStateFailed:
		return icons.CircleX, a.theme.Danger, i18n.Shared(lang, "desktop.github.checkFailed")
	case checkStateSkipped:
		return icons.Minus, a.colors.Subtle, i18n.Shared(lang, "desktop.github.checkSkipped")
	}
	return icons.CircleAlert, a.colors.Warning, i18n.Shared(lang, "desktop.github.checkUnknown")
}
