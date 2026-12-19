package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (a *App) issueEditorTitle(tab *pullRequestTab) string {
	return i18n.SharedFormat(a.language(), "desktop.github.issue.tab", map[string]string{
		"repository": githubRepositoryName(*tab.repo), "number": strconv.FormatUint(tab.selected, 10), "title": tab.issue.detail.Title,
	})
}

func (a *App) drawIssueDetail(p *project, tab *pullRequestTab) {
	lang, s := a.language(), tab.issue
	d := &s.detail
	loading := tab.detailCancel != nil
	busy := loading || tab.replyPending
	ui.Part("issue-header")
	ui.Column().FillWidth().Shrink(0).PadSides(10, pullRequestEditorPad, 6, pullRequestEditorPad).Gap(6).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Text(githubRepositoryName(*tab.repo)).Mono().Ellipsis().Shrink(1).MinWidth(0)
			ui.Text("#" + strconv.FormatUint(tab.selected, 10)).Color(a.colors.Subtle)
			ui.Spacer()
			if loading {
				ui.Text(i18n.Shared(lang, "desktop.github.loading")).Color(a.colors.Subtle)
			}
			ui.Part("browser")
			if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.openInBrowser"), icons.ExternalLink, false, !githubInboxIssueURL(d.URL)); hit {
				url := d.URL
				ui.After(func() {
					if tab.open && tab.issue == s && githubInboxIssueURL(url) {
						if err := app.OpenURL(url); err != nil {
							a.notifyError(i18n.SharedFormat(lang, "desktop.github.openFailed", map[string]string{"reason": err.Error()}))
						}
					}
				})
			}
			ui.Part("refresh")
			if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.refresh"), icons.RefreshCw, false, busy); hit {
				ui.After(func() { a.loadIssuePage(p, tab, 1) })
			}
		})
		ui.Text(d.Title).FontSize(a.theme.Metrics.FontSizeL).Weight(gfx.WeightSemibold).Ellipsis()
		if s.page != 0 {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				state := i18n.Shared(lang, "desktop.github.filter.open")
				if strings.EqualFold(d.State, "closed") {
					state = i18n.Shared(lang, "desktop.github.filter.closed")
				}
				ui.Text(state).PadX(6).PadY(2).Radius(4).Background(a.colors.Hover)
				ui.Text(d.Author.Login).Weight(gfx.WeightMedium).Ellipsis().Shrink(1).MinWidth(0)
				ui.Spacer()
				ui.Text(i18n.SharedFormat(lang, "desktop.github.issue.discussion", map[string]string{"count": strconv.Itoa(d.CommentsCount)})).Color(a.colors.Subtle)
				if s.more {
					page := s.page + 1
					if ui.Button(i18n.Shared(lang, "desktop.github.issue.more")).Outline().Disabled(busy).Clicked() {
						ui.After(func() { a.loadIssuePage(p, tab, page) })
					}
				}
			})
		}
		if len(d.Labels) > 0 {
			ui.Part("labels")
			ui.Flow().FillWidth().Gap(6).LineGap(6).Children(func() {
				for i, label := range d.Labels {
					if label == "" {
						continue
					}
					ui.KeyInt(i)
					a.githubLabelChip(label)
				}
			})
		}
		if tab.detailErr != "" {
			ui.Paragraph(tab.detailErr, 3).Color(a.theme.Danger)
		}
	})
	if s.page == 0 {
		return
	}
	ui.Part("issue-discussion")
	ui.List(&tab.conversationList, 1+len(tab.comments), func(row ui.ListRow) {
		row.Element.FillWidth().PadSides(4, pullRequestEditorPad, 4, pullRequestEditorPad).Children(func() {
			if row.Index == 0 {
				a.pullRequestCard(d.Author.Login, func() {
					if d.Body == "" {
						ui.Text(i18n.Shared(lang, "desktop.github.issue.empty")).Color(a.colors.Subtle)
					} else {
						a.drawPullRequestMarkdown(tab.descriptionText, i18n.Shared(lang, "desktop.github.issue.body"))
					}
				})
				return
			}
			i := row.Index - 1
			a.pullRequestCard(tab.comments[i].Author.Login, func() {
				a.drawPullRequestMarkdown(tab.commentTexts[i], i18n.Shared(lang, "desktop.github.comment"))
			})
		})
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
	ui.Part("issue-reply")
	ui.Column().FillWidth().Shrink(0).Gap(8).PadSides(8, pullRequestEditorPad, 10, pullRequestEditorPad).Children(func() {
		label := i18n.Shared(lang, "desktop.github.reply")
		ui.Row().FillWidth().Items(ui.Center).Children(func() {
			ui.Text(label).Color(a.colors.Subtle)
			ui.Spacer()
			a.pullRequestMarkdownToggle(&tab.replyMarkdown, func() bool { return tab.replyPending })
		})
		ui.Part("body")
		a.drawPullRequestMarkdownDraft(&tab.replyField, &tab.replyMarkdown, label, 96, tab.replyPending)
		ui.Part("send")
		if ui.Button(i18n.Shared(lang, "desktop.github.issue.send")).Outline().Disabled(busy || strings.TrimSpace(tab.replyField.Text()) == "").Clicked() {
			ui.After(func() { a.postIssueComment(p, tab) })
		}
	})
}
