package workbench

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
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

func (a *App) githubInboxAction(p *project) {
	pr := &a.pullRequests
	s := &pr.inbox
	ui.Part("inbox")
	if _, hit := a.toolIconButton(i18n.Shared(a.language(), "desktop.github.inbox.title"), icons.Bell, s.open, !pr.open || pr.restoring || a.prCreate.open || pr.repositoryForm != nil); hit {
		ui.After(func() {
			if s.open {
				s.close()
				return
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

func githubInboxIssueURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && strings.EqualFold(u.Host, "github.com")
}

func (a *App) openGitHubInboxRow(p *project, row githubInboxRow) {
	pr := &a.pullRequests
	if !pr.open || pr.owner != p || !pr.inbox.open {
		return
	}
	if row.Kind == "pullRequest" {
		a.openPullRequestTab(p, pr.root, row.repo, row.Number)
	} else {
		if !githubInboxIssueURL(row.URL) {
			a.notifyError(i18n.Shared(a.language(), "desktop.github.inbox.invalidURL"))
			return
		}
		if err := app.OpenURL(row.URL); err != nil {
			a.operationFailed("open_url", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.github.openFailed", map[string]string{"reason": err.Error()}))
			return
		}
	}
	pr.inbox.markRead(row)
}

func (a *App) drawGitHubInbox(p *project) {
	s, lang := &a.pullRequests.inbox, a.language()
	ui.Part("inbox-body")
	ui.Row().FillWidth().Shrink(0).Height(panelHeaderHeight).PadX(8).Gap(4).Items(ui.Center).Children(func() {
		ui.Text(i18n.Shared(lang, "desktop.github.inbox.title")).Weight(gfx.WeightMedium).Ellipsis().Shrink(1)
		ui.Spacer()
		if s.loading {
			ui.Text(i18n.Shared(lang, "desktop.github.inbox.loading")).Color(a.colors.Subtle).Ellipsis().Shrink(1)
		}
		ui.Part("mark-read")

		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.inbox.read"), icons.Check, false, s.unreadCount == 0); hit {
			ui.After(s.markAllRead)
		}
		ui.Part("close-inbox")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.inbox.back"), icons.X, false, false); hit {
			ui.After(s.close)
		}
	})
	ui.Divider()
	if a.githubToken() == "" {
		a.gitEmpty(i18n.Shared(lang, "desktop.github.signInFirst"))
		return
	}
	filter := s.filter
	if filter == "" {
		filter = "all"
	}
	ui.Part("inbox-filter")
	if ui.Select(&filter, githubInboxFilters, func(value string) string {
		return githubInboxLabel(lang, value) + " (" + strconv.Itoa(len(s.indices[value])) + ")"
	}).Label(i18n.Shared(lang, "desktop.github.filter.label")).FillWidth().Shrink(0).Changed() {
		s.filter, s.list = filter, ui.ListState{}
	}
	if len(s.partial) > 0 {
		ui.Paragraph(i18n.SharedFormat(lang, "desktop.github.inbox.partial", map[string]string{"repositories": strings.Join(s.partial, ", ")}), 3).Color(a.colors.Subtle).PadSides(6, 12, 6, 12).Shrink(0)
	}
	if len(s.failed) > 0 {
		ui.Paragraph(i18n.SharedFormat(lang, "desktop.github.inbox.failed", map[string]string{"repositories": strings.Join(s.failed, ", ")}), 3).Color(a.theme.Danger).PadSides(6, 12, 6, 12).Shrink(0)
	}
	indices := s.indices[filter]
	if len(indices) == 0 {
		if !s.loading && len(s.failed) == 0 {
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
		pull := item.Kind == "pullRequest"
		kind := i18n.Shared(lang, "desktop.github.inbox.issue")
		if pull {
			kind = i18n.Shared(lang, "desktop.github.inbox.pull")
		}
		row.Element.FillWidth().Height(pullRequestRowHeight).PadSides(5, 10, 5, 12).Items(ui.Center).Gap(6).Hover(ui.Look{}.Background(a.colors.Hover)).Children(func() {
			status := item.reviewStatus()
			githubInboxDot(status)
			ui.Column().Grow(1).MinWidth(0).Gap(3).Children(func() {
				weight := gfx.WeightRegular
				if s.unread(item) {
					weight = gfx.WeightBold
				}
				ui.Text(item.Title).Weight(weight).Ellipsis().MinWidth(0)
				meta := kind + " #" + strconv.FormatUint(item.Number, 10) + " · " + githubRepositoryName(item.repo)
				if status != "" {
					meta = githubInboxLabel(lang, status) + " · " + meta
				}
				if item.Author.Login != "" {
					meta += " · " + item.Author.Login
				}
				ui.Text(meta).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().MinWidth(0)
			})
		})
		if row.Element.Clicked() {
			ui.After(func() { a.openGitHubInboxRow(p, item) })
		}
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
}
