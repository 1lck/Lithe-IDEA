package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// drawCreatePullRequestForm declares the GitHub sidebar's create form in the order of
// IDEA's new pull request view: the branches (head into a base picked from the
// repository's branches), the title, and the Markdown description with its AI draft
// action, then the draft choice. Cancel and Create stay pinned under the scrolling
// fields, and the reason creation is blocked shows first when it is.
func (a *App) drawCreatePullRequestForm(c ui.C, p *project) {
	cr := &a.prCreate
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	ui.Column(c.Part("create-pr")).Fill().Gap(0).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Shrink(0).Height(panelHeaderHeight).PadSides(0, 8, 0, 12).Items(ui.Center).Children(func() {
			ui.Text(c, i18n.Shared(lang, "desktop.github.create.title")).Weight(gfx.WeightSemibold).Ellipsis().Shrink(1).MinWidth(0)
		})
		ui.Divider(c)
		ui.Scroll(c).Scrollbars().FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(10).PadSides(10, 12, 12, 12).Children(func() {
				if cr.err != "" {
					ui.Paragraph(c, cr.err, 3).FontSize(size).Color(a.theme.Danger)
				}
				if cr.blocked != "" {
					ui.Column(c).FillWidth().Gap(8).PadSides(8, 10, 8, 10).Radius(6).Background(a.theme.Danger.WithAlpha(0.08)).Children(func() {
						ui.Paragraph(c, cr.blocked, 3).FontSize(size).Color(a.theme.Danger)
						if cr.publishable && ui.Button(c, i18n.Shared(lang, "desktop.github.publishBranch")).Outline().Disabled(cr.busy || cr.generating).Clicked() {
							c.After(func() { a.publishCreateBranch(p) })
						}
					})
				}
				ui.Row(c.Part("branches")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(c, cr.head).Mono().FontSize(size).PadX(6).PadY(2).Radius(4).Background(a.colors.Hover).Ellipsis().Shrink(1).MinWidth(0)
					ui.Icon(c, icons.ArrowRight).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
					base := cr.base
					choices := cr.branches
					if len(choices) == 0 && base != "" {
						choices = []string{base}
					}
					if ui.Select(c, &base, choices, func(value string) string { return value }).
						Label(i18n.Shared(lang, "desktop.github.create.base")).Disabled(len(cr.branches) == 0 || cr.busy || cr.generating).Shrink(1).MinWidth(0).Changed() {
						c.After(func() { a.setCreatePullRequestBase(base) })
					}
				})
				ui.TextField(c, &cr.title, i18n.Shared(lang, "desktop.github.prTitle"), i18n.Shared(lang, "desktop.github.prTitle")).FillWidth().Disabled(cr.busy || cr.generating)
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Row(c).FillWidth().Items(ui.Center).Gap(4).Children(func() {
						ui.Text(c, i18n.Shared(lang, "desktop.github.prBody")).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
						ui.Spacer(c)
						a.pullRequestMarkdownToggle(c.Part("mode"), &cr.bodyMarkdown, cr.busy || cr.generating)
						if _, hit := a.toolIconButton(c.Part("generate"), i18n.Shared(lang, "desktop.github.generateDescription"), icons.Sparkles, cr.generating, cr.generating || cr.busy || cr.blocked != ""); hit {
							c.After(func() { a.generatePullRequestDescription(p) })
						}
					})
					a.drawPullRequestMarkdownDraft(c.Part("body"), &cr.body, &cr.bodyMarkdown, i18n.Shared(lang, "desktop.github.prBody"), 180, cr.busy || cr.generating)
				})
				ui.Checkbox(c, &cr.draft, i18n.Shared(lang, "desktop.github.draftChoice")).Disabled(cr.busy)
			})
		})
		ui.Divider(c)
		ui.Row(c.Part("actions")).FillWidth().Shrink(0).Gap(8).PadSides(10, 12, 10, 12).Items(ui.Center).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Shrink(0).Clicked() {
				c.After(a.closeCreatePullRequest)
			}
			if ui.Button(c, i18n.Shared(lang, "desktop.github.createPullRequest")).Shrink(1).MinWidth(0).Disabled(cr.busy || cr.generating || cr.blocked != "" || cr.title.Text() == "").Clicked() {
				c.After(func() { a.submitCreatePullRequest(p) })
			}
		})
	})
}
