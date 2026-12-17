package workbench

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func githubInboxLabel(lang i18n.Language, status string) string {
	switch status {
	case "all":
		return i18n.Shared(lang, "desktop.github.inbox.all")
	case "pullRequest":
		return i18n.Shared(lang, "desktop.github.inbox.pullRequest")
	case "issue":
		return i18n.Shared(lang, "desktop.github.inbox.issue")
	case "reviewRequested":
		return i18n.Shared(lang, "desktop.github.inbox.reviewRequested")
	case "reReviewRequested":
		return i18n.Shared(lang, "desktop.github.inbox.reReviewRequested")
	case "waitingForAuthor":
		return i18n.Shared(lang, "desktop.github.inbox.waitingForAuthor")
	case "updatedSinceReview":
		return i18n.Shared(lang, "desktop.github.inbox.updatedSinceReview")
	case "reviewed":
		return i18n.Shared(lang, "desktop.github.inbox.reviewed")
	case "draft":
		return i18n.Shared(lang, "desktop.github.inbox.draft")
	default:
		return i18n.Shared(lang, "desktop.github.inbox.unknown")
	}
}

func githubInboxColor(status string) gfx.Color {
	switch status {
	case "reviewRequested", "reReviewRequested":
		return gfx.RGB24(0xE5484D)
	case "waitingForAuthor":
		return gfx.RGB24(0x3485F6)
	case "updatedSinceReview":
		return gfx.RGB24(0xEAB308)
	default:
		return gfx.Color{}
	}
}

func githubInboxDot(status string) {
	color := githubInboxColor(status)
	if color.Alpha == 0 {
		return
	}
	ui.Row().Size(7, 7).Radius(4).Shrink(0).Background(color).Children(func() {})
}

const (
	githubInboxChipHeight float32 = 18
	githubInboxChipPad    float32 = 6
)

// inboxStatusColor is the row's status color: draft is neutral gray, reviewed
// is the accent blue, and ready or any other review state is green.
func (a *App) inboxStatusColor(status string) gfx.Color {
	switch status {
	case "draft":
		return a.colors.Subtle
	case "reviewed":
		return a.colors.Accent
	default:
		return a.colors.Success
	}
}

// githubInboxStatusText is the visible status of an inbox row. Issues and ready
// pull requests have no review state, so they show their GitHub state instead.
func githubInboxStatusText(lang i18n.Language, kind, status string) string {
	switch status {
	case "reviewRequested":
		return i18n.Shared(lang, "desktop.github.inbox.shortReview")
	case "reReviewRequested":
		return i18n.Shared(lang, "desktop.github.inbox.shortReReview")
	case "":
		if kind == "issue" {
			return i18n.Shared(lang, "desktop.github.filter.open")
		}
		return i18n.Shared(lang, "desktop.languageStatus.ready")
	default:
		return githubInboxLabel(lang, status)
	}
}

// githubInboxChip draws one rounded capsule of an inbox row. Its width is its
// text and padding, so a narrow row clips it instead of squeezing its label.
func (a *App) githubInboxChip(text string, size float32, color, background gfx.Color) {
	ui.Row().Height(githubInboxChipHeight).Items(ui.Center).PadX(githubInboxChipPad).Radius(githubInboxChipHeight / 2).
		Background(background).Shrink(0).Children(func() {
		ui.Text(text).FontSize(size).Weight(gfx.WeightMedium).Color(color).Shrink(0)
	})
}

func (a *App) githubInboxAction(p *project) {
	pr := &a.pullRequests
	s := &pr.inbox
	ui.Part("inbox")
	if _, hit := a.toolIconButton(i18n.Shared(a.language(), "desktop.github.inbox.title"), icons.Bell, s.open, !pr.open || pr.restoring || a.prCreate.open || pr.repositoryForm != nil); hit {
		ui.After(func() {
			if s.open {
				a.closeGitHubInbox(p)
				return
			}
			// Keep origin resolution alive; only interrupt a pending list read.
			if pr.repo != nil && pr.listCancel != nil {
				pr.cancelList()
			}
			s.open = true
			a.refreshGitHubInbox(p)
		})
	}
	if len(s.indices["reviewRequested"])+len(s.indices["reReviewRequested"]) > 0 {
		githubInboxDot("reviewRequested")
	}
	for _, status := range []string{"waitingForAuthor", "updatedSinceReview"} {
		if len(s.indices[status]) > 0 {
			githubInboxDot(status)
		}
	}
}

func (a *App) closeGitHubInbox(p *project) {
	pr := &a.pullRequests
	pr.inbox.close()
	if !pr.loaded {
		a.loadPullRequests(p)
	}
}

func githubInboxIssueURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && strings.EqualFold(u.Host, "github.com")
}

func (a *App) openGitHubInboxRow(p *project, row githubInboxRow) {
	pr := &a.pullRequests
	if !pr.open || pr.owner != p || a.githubToken() == "" {
		return
	}
	if !pr.inbox.open && (pr.filter != "open" || pr.repo == nil || !sameGitHubRepository(*pr.repo, row.repo)) {
		return
	}
	if row.Kind == "pullRequest" {
		a.openPullRequestTab(p, pr.root, row.repo, row.Number)
	} else if row.Kind != "issue" || !a.openIssueTab(p, pr.root, row) {
		return
	}
	if pr.inbox.open {
		pr.inbox.markRead(row)
	}
}

var githubInboxPRIcon = func() gfx.Icon {
	icon := gfx.Icon{ViewBox: 20, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound}
	for _, p := range [][2]float32{{5, 4}, {5, 16}, {15, 16}} {
		x, y := p[0], p[1]
		icon.Commands = append(icon.Commands, gfx.MoveTo(x+2, y),
			gfx.CubicTo(x+2, y+1.1, x+1.1, y+2, x, y+2), gfx.CubicTo(x-1.1, y+2, x-2, y+1.1, x-2, y),
			gfx.CubicTo(x-2, y-1.1, x-1.1, y-2, x, y-2), gfx.CubicTo(x+1.1, y-2, x+2, y-1.1, x+2, y), gfx.ClosePath())
	}
	icon.Commands = append(icon.Commands, gfx.MoveTo(5, 6), gfx.LineTo(5, 14), gfx.MoveTo(15, 14), gfx.LineTo(15, 8),
		gfx.QuadTo(15, 4, 10, 4), gfx.MoveTo(12, 2), gfx.LineTo(10, 4), gfx.LineTo(12, 6))
	return icon
}()

func (a *App) inboxMetadata(s *githubInboxState, item githubInboxRow, lang i18n.Language) bool {
	f := s.filter
	size := a.theme.Metrics.FontSizeS - 1
	status := item.reviewStatus()
	ui.Row().FillWidth().Height(20).Gap(6).Items(ui.Center).Clip().Children(func() {
		ui.Part("number")
		a.githubInboxChip("#"+strconv.FormatUint(item.Number, 10), size, a.colors.Subtle, a.colors.Hover)
		// Author and status chips keep the row's filter toggle; a selected chip takes the accent tint.
		// The author chip shows the complete login and only shortens when the row truly cannot fit it.
		link := func(field *string, value, label, text string, color, background gfx.Color, flexible bool) {
			id := ui.ID()
			on := strings.EqualFold(*field, value)
			if on {
				color, background = a.colors.Accent, a.colors.Accent.WithAlpha(0.14)
			}
			button := ui.Row().Height(githubInboxChipHeight).Items(ui.Center).PadX(githubInboxChipPad).Radius(githubInboxChipHeight/2).
				Background(background).Shrink(0).
				HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Selected: on}).Tooltip(text)
			if flexible {
				button = button.Shrink(1).MinWidth(0)
			}
			button.Children(func() {
				labelText := ui.Text(text).FontSize(size).Weight(gfx.WeightMedium).Color(color).Shrink(0)
				if flexible {
					labelText.Ellipsis().MinWidth(0).Shrink(1)
				}
			})
			if button.Clicked() {
				*field = value
				if on {
					*field = ""
				}
			}
		}
		if login := item.Author.Login; login != "" {
			ui.Part("author")
			link(&f.author, login, "@"+login, "@"+login, a.colors.Subtle, a.colors.Hover, true)
		}
		ui.Part("status")
		text, color := githubInboxStatusText(lang, item.Kind, status), a.inboxStatusColor(status)
		if status == "" {
			// Issues and ready pull requests have no review filter; the status is informational.
			a.githubInboxChip(text, size, color, color.WithAlpha(0.14))
			return
		}
		link(&f.review, status, githubInboxLabel(lang, status), text, color, color.WithAlpha(0.14), false)
	})
	if f == s.filter {
		return false
	}
	// Don't replace the list state while Viva is enumerating the old rows.
	ui.After(func() { s.setFilter(f) })
	return true
}

func (a *App) drawGitHubInbox(p *project) {
	s, lang := &a.pullRequests.inbox, a.language()
	parts := s.filter.summary(lang)
	ui.Part("inbox-body")
	ui.Row().FillWidth().Shrink(0).Height(35).PadX(8).Gap(4).Items(ui.Center).Children(func() {
		ui.Text(i18n.Shared(lang, "desktop.github.inbox.title")).Weight(gfx.WeightMedium).Shrink(0)
		if len(parts) > 0 {
			ui.Part("summary")
			summary := strings.Join(parts, " · ")
			ui.Text(summary).HitWith(ui.ID(), summary, gfx.HitOptions{SkipFocus: true}).Tooltip(summary).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Grow(1).MinWidth(0)
		} else {
			ui.Spacer()
		}
		if len(parts) > 0 || s.filter.kind != "" {
			ui.Part("clear")
			clear := i18n.Shared(lang, "desktop.github.inbox.clear")
			button := ui.Row().Height(24).PadX(6).Gap(3).Items(ui.Center).Radius(4).Shrink(0).Hover(ui.Look{}.Background(a.colors.Hover)).
				HitWith(ui.ID(), clear, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand})
			button.Children(func() {
				ui.Text(clear).FontSize(a.theme.Metrics.FontSizeS)
				ui.Icon(icons.X).Size(12, 12)
			})
			if button.Clicked() {
				s.setFilter(githubInboxFilter{})
				s.searching = false
			}
		}
		if s.loading {
			ui.Text(i18n.Shared(lang, "desktop.github.inbox.loading")).Color(a.colors.Subtle).Ellipsis().Shrink(1)
		}
		ui.Part("mark-read")

		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.inbox.read"), icons.Check, false, s.unreadCount == 0); hit {
			ui.After(s.markAllRead)
		}
		ui.Part("close-inbox")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.inbox.back"), icons.X, false, false); hit {
			ui.After(func() { a.closeGitHubInbox(p) })
		}
	})
	ui.Divider()
	if a.githubToken() == "" {
		a.gitEmpty(i18n.Shared(lang, "desktop.github.signInFirst"))
		return
	}
	a.drawGitHubItems(p, s, s.loading, len(parts))
}

func (a *App) drawGitHubItems(p *project, s *githubInboxState, loading bool, filterCount int) {
	lang := a.language()
	a.drawInboxFilters(s, lang, filterCount)
	if len(s.partial) > 0 {
		ui.Paragraph(i18n.SharedFormat(lang, "desktop.github.inbox.partial", map[string]string{"repositories": strings.Join(s.partial, ", ")}), 3).Color(a.colors.Subtle).PadSides(6, 12, 6, 12).Shrink(0)
	}
	if len(s.failed) > 0 {
		ui.Paragraph(i18n.SharedFormat(lang, "desktop.github.inbox.failed", map[string]string{"repositories": strings.Join(s.failed, ", ")}), 3).Color(a.theme.Danger).PadSides(6, 12, 6, 12).Shrink(0)
	}
	indices := s.visible
	if len(indices) == 0 {
		if loading && !s.open {
			a.gitEmpty(i18n.Shared(lang, "desktop.github.loading"))
		} else if !loading && len(s.failed) == 0 {
			a.gitEmpty(i18n.Shared(lang, "desktop.github.inbox.empty"))
		}
		return
	}
	s.list.Key = func(i int) int { return s.rows[indices[i]].id }
	s.list.Label = func(i int) string {
		return githubRepositoryName(s.rows[indices[i]].repo) + " " + s.rows[indices[i]].Title
	}
	ui.Part("inbox-list")
	ui.List(&s.list, len(indices), func(row ui.ListRow) {
		item := s.rows[indices[row.Index]]
		filtered := false
		row.Element.FillWidth().Height(54).Hover(ui.Look{}.Background(a.colors.Hover)).Children(func() {
			ui.Column().Fill().Children(func() {
				ui.Row().FillWidth().Grow(1).PadX(12).Gap(8).Items(ui.Center).Children(func() {
					icon, iconColor := icons.CircleDot, a.colors.Success
					if item.Kind == "pullRequest" {
						icon, iconColor = githubInboxPRIcon, a.inboxStatusColor(item.reviewStatus())
					}
					ui.Icon(icon).Size(16, 16).Color(iconColor).Shrink(0)
					ui.Column().Grow(1).MinWidth(0).Gap(2).Children(func() {
						weight := gfx.WeightRegular
						if s.open && s.unread(item) {
							weight = gfx.WeightBold
						}
						ui.Text(item.Title).Weight(weight).Ellipsis().MinWidth(0)
						filtered = a.inboxMetadata(s, item, lang)
					})
				})
				ui.Divider()
			})
		})
		if !filtered && row.Element.Clicked() {
			ui.After(func() { a.openGitHubInboxRow(p, item) })
		}
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
}
