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
func (a *App) drawCreatePullRequestForm(p *project) {
	cr := &a.prCreate
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	ui.Part("create-pr")
	ui.Column().Fill().Gap(0).Children(func() {
		ui.Part("header")
		ui.Row().FillWidth().Shrink(0).Height(panelHeaderHeight).PadSides(0, 8, 0, 12).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.github.create.title")).Weight(gfx.WeightSemibold).Ellipsis().Shrink(1).MinWidth(0)
		})
		ui.Divider()
		ui.Scroll().Scrollbars().FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column().FillWidth().Gap(10).PadSides(10, 12, 12, 12).Children(func() {
				if cr.err != "" {
					ui.Paragraph(cr.err, 3).FontSize(size).Color(a.theme.Danger)
				}
				if cr.blocked != "" {
					ui.Column().FillWidth().Gap(8).PadSides(8, 10, 8, 10).Radius(6).Background(a.theme.Danger.WithAlpha(0.08)).Children(func() {
						ui.Paragraph(cr.blocked, 3).FontSize(size).Color(a.theme.Danger)
						if cr.publishable && ui.Button(i18n.Shared(lang, "desktop.github.publishBranch")).Outline().Disabled(cr.busy || cr.generating).Clicked() {
							ui.After(func() { a.publishCreateBranch(p) })
						}
					})
				}
				ui.Part("branches")
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(cr.head).Mono().FontSize(size).PadX(6).PadY(2).Radius(4).Background(a.colors.Hover).Ellipsis().Shrink(1).MinWidth(0)
					ui.Icon(icons.ArrowRight).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
					base := cr.base
					choices := cr.branches
					if len(choices) == 0 && base != "" {
						choices = []string{base}
					}
					if ui.Select(&base, choices, func(value string) string { return value }).
						Label(i18n.Shared(lang, "desktop.github.create.base")).Disabled(len(cr.branches) == 0 || cr.busy || cr.generating).Shrink(1).MinWidth(0).Changed() {
						if a.project == p && len(cr.branches) > 0 && !cr.busy && !cr.generating {
							a.setCreatePullRequestBase(base)
							ui.Canvas().RequestFrame()
						}
					}
				})
				ui.TextField(&cr.title, i18n.Shared(lang, "desktop.github.prTitle"), i18n.Shared(lang, "desktop.github.prTitle")).FillWidth().Disabled(cr.busy || cr.generating)
				ui.Column().FillWidth().Gap(4).Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
						ui.Text(i18n.Shared(lang, "desktop.github.prBody")).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
						ui.Spacer()
						ui.Part("mode")
						a.pullRequestMarkdownToggle(&cr.bodyMarkdown, func() bool { return cr.busy || cr.generating })
						ui.Part("generate")
						if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.generateDescription"), icons.Sparkles, cr.generating, cr.generating || cr.busy || cr.blocked != ""); hit {
							ui.After(func() { a.generatePullRequestDescription(p) })
						}
					})
					ui.Part("body")
					a.drawPullRequestMarkdownDraft(&cr.body, &cr.bodyMarkdown, i18n.Shared(lang, "desktop.github.prBody"), 180, cr.busy || cr.generating)
				})
				ui.Checkbox(&cr.draft, i18n.Shared(lang, "desktop.github.draftChoice")).Disabled(cr.busy || cr.generating)
			})
		})
		ui.Divider()
		ui.Part("actions")
		ui.Row().FillWidth().Shrink(0).Gap(8).PadSides(10, 12, 10, 12).Items(ui.Center).Children(func() {
			ui.Spacer()
			if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Shrink(0).Clicked() {
				ui.After(a.closeCreatePullRequest)
			}
			if ui.Button(i18n.Shared(lang, "desktop.github.createPullRequest")).Primary().Shrink(1).MinWidth(0).Disabled(cr.busy || cr.generating || cr.blocked != "" || cr.title.Text() == "").Clicked() {
				ui.After(func() { a.submitCreatePullRequest(p) })
			}
		})
	})
}
