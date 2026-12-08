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

// githubPanel belongs directly to the shell's tool body, alongside Git. Project
// and dock lifecycle callbacks initialize its data before painting.
func (a *App) githubPanel(c ui.C, p *project) {
	pr := &a.pullRequests
	lang := a.language()
	ui.Column(c.Part("github-workspace")).Fill().MinHeight(0).Gap(0).Children(func() {
		ui.Column(c.Part("toolbar")).FillWidth().Shrink(0).Gap(8).Pad(8).Children(func() {
			if pr.repo != nil {
				ui.Text(c, pr.repo.Owner+"/"+pr.repo.Name).Mono().FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().FillWidth().
					PadX(8).PadY(3).Radius(4).Background(a.colors.Hover)
			}
			if !a.prCreate.open {
				ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
					filter := pr.filter
					if ui.Select(c, &filter, pullRequestFilters, func(value string) string { return pullRequestFilterText(lang, value) }).
						Label(i18n.Shared(lang, "desktop.github.filter.label")).Disabled(pr.repo == nil).Grow(1).Changed() {
						c.After(func() { a.setPullRequestFilter(p, filter) })
					}
					if ui.Button(c, i18n.Shared(lang, "desktop.github.refresh")).Icon(icons.RefreshCw).IconOnly().Outline().Clicked() {
						c.After(func() { a.performed("github.pullRequests.refresh", surfaceButton); a.refreshPullRequests(p) })
					}
				})
				if ui.Button(c, i18n.Shared(lang, "desktop.github.newPullRequest")).Icon(icons.Plus).Outline().FillWidth().Disabled(pr.repo == nil).Clicked() {
					c.After(func() { a.openCreatePullRequest(p) })
				}
			}
		})
		if pr.err != "" {
			ui.Paragraph(c, pr.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).PadX(8).Shrink(0)
		}
		if a.prCreate.open {
			a.drawCreatePullRequestForm(c.Part("create"), p)
		} else {
			a.drawPullRequestList(c.Part("list"), p)
		}
	})
}

func (a *App) pullRequestStateColor(pr *githubapi.PullRequest) gfx.Color {
	if pr == nil {
		return a.colors.Subtle
	}
	if pr.IsMerged || strings.EqualFold(pr.State, "merged") {
		return a.colors.Accent
	}
	if pr.IsDraft {
		return a.colors.Subtle
	}
	if strings.EqualFold(pr.State, "closed") {
		return a.theme.Danger
	}
	return a.colors.Success
}

func (a *App) drawPullRequestList(c ui.C, p *project) {
	pr, lang := &a.pullRequests, a.language()
	if !pr.loaded && pr.repo != nil && len(pr.items) == 0 {
		a.gitEmpty(c, i18n.Shared(lang, "desktop.github.loading"))
		return
	}
	if len(pr.items) == 0 {
		a.gitEmpty(c, i18n.Shared(lang, "desktop.github.noPullRequests"))
		return
	}
	size := a.theme.Metrics.FontSizeS
	badgeSize := size - 1
	clicked := false
	if pr.list.Key == nil {
		pr.list.Key = pr.pullRequestRowID
		pr.list.Label = func(i int) string { return pr.items[i].Title }
	}
	ui.List(c.Part("pull-request-list"), &pr.list, len(pr.items), func(row ui.ListRow) {
		item := pr.items[row.Index]
		stateColor := a.pullRequestStateColor(&item)
		look := row.Element.FillWidth().Height(64).PadX(10).PadY(7).Gap(4).
			Hover(ui.Look{}.Background(a.colors.Hover))
		if pr.selected == item.Number {
			look = look.Background(a.colors.Active)
		}
		look.Children(func() {
			ui.Column(row.C).FillWidth().Gap(5).Children(func() {
				ui.Text(row.C, item.Title).FontSize(size).Weight(gfx.WeightMedium).Ellipsis().FillWidth()
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(row.C, "#"+strconv.FormatUint(item.Number, 10)).Mono().FontSize(size).Color(a.colors.Accent).Shrink(0)
					ui.Text(row.C, item.Author.Login).FontSize(size).Color(a.colors.Subtle).Ellipsis().Grow(1)
					ui.Row(row.C).Shrink(0).Height(18).Items(ui.Center).PadX(6).Radius(9).Background(stateColor.WithAlpha(0.14)).Children(func() {
						ui.Text(row.C, pullRequestStateText(lang, &item)).FontSize(badgeSize).Weight(gfx.WeightMedium).Color(stateColor)
					})
				})
			})
		})
		if row.Element.Clicked() {
			clicked = true
			c.After(func() { a.selectPullRequest(p, item.Number) })
		}
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
	if pr.list.Changed() && !clicked {
		if index := pr.list.Selected(); index >= 0 && index < len(pr.items) {
			number := pr.items[index].Number
			c.After(func() { a.selectPullRequest(p, number) })
		}
	} else if pr.listSelectionPending {
		pr.listSelectionPending = false
		selected := -1
		if index, found := pr.listIndices[pr.selected]; found {
			selected = index
		}
		pr.list.Select(selected)
	}
}

func (a *App) drawPullRequestDetail(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	if pr.detail == nil {
		ui.Column(c).FillWidth().Shrink(0).PadSides(10, 14, 6, 14).Children(func() {
			a.drawPullRequestActions(c.Part("actions"), p, pr)
		})
		switch {
		case pr.detailErr != "":
			ui.Paragraph(c, pr.detailErr, 4).Color(a.theme.Danger).Pad(12)
		case pr.selected != 0:
			a.gitEmpty(c, i18n.Shared(lang, "desktop.github.loading"))
		default:
			a.gitEmpty(c, i18n.Shared(lang, "desktop.github.selectPullRequest"))
		}
		return
	}
	d, size := pr.detail, a.theme.Metrics.FontSizeS
	stateColor := a.pullRequestStateColor(d)
	ui.Column(c.Part("summary")).FillWidth().Shrink(0).PadSides(12, 14, 8, 14).Children(func() {
		ui.Column(c).FillWidth().Gap(8).PadSides(12, 14, 12, 14).Radius(8).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "#"+strconv.FormatUint(d.Number, 10)+" "+d.Title).FontSize(a.theme.Metrics.FontSizeL).Weight(gfx.WeightSemibold).Ellipsis().Grow(1).MinWidth(0)
				ui.Text(c, pr.repo.Owner+"/"+pr.repo.Name).Mono().FontSize(size - 1).Color(a.colors.Subtle).
					PadX(7).PadY(2).Radius(4).Background(a.colors.Hover).Shrink(0)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Row(c).Shrink(0).Height(20).Items(ui.Center).PadX(8).Radius(10).Background(stateColor.WithAlpha(0.14)).Children(func() {
					ui.Text(c, pullRequestStateText(lang, d)).FontSize(size - 1).Weight(gfx.WeightSemibold).Color(stateColor)
				})
				ui.Text(c, i18n.SharedFormat(lang, "desktop.github.prBranches", map[string]string{"head": d.HeadRef, "base": d.BaseRef})).
					FontSize(size).Mono().Color(a.colors.Subtle).PadX(7).PadY(2).Radius(4).Background(a.colors.Ground.WithAlpha(0.6)).Ellipsis().Grow(1)
			})
			ui.Divider(c)
			a.drawPullRequestActions(c.Part("actions"), p, pr)
			a.drawPullRequestMerge(c.Part("merge"), p, pr)
			if pr.detailErr != "" {
				ui.Row(c).FillWidth().PadSides(8, 10, 8, 10).Radius(6).Background(a.theme.Danger.WithAlpha(0.08)).Stroke(1, a.theme.Danger.WithAlpha(0.30)).Children(func() {
					ui.Paragraph(c, pr.detailErr, 3).FontSize(size).Color(a.theme.Danger).Grow(1)
				})
			}
		})
	})
	ui.Flow(c.Part("detail-tabs")).FillWidth().Shrink(0).Gap(4).LineGap(4).PadSides(2, 14, 6, 14).Children(func() {
		for _, tab := range []string{pullRequestOverview, pullRequestFiles, pullRequestChecks} {
			button := ui.Button(c.Key(tab), pullRequestTabText(lang, tab)).Ghost()
			if pr.tab == tab {
				button = button.Background(a.colors.Active)
			}
			if button.Clicked() {
				c.After(func() { a.showPullRequestTab(p, pr, tab) })
			}
		}
	})
	ui.Divider(c)
	switch pr.tab {
	case pullRequestFiles:
		a.drawPullRequestFiles(c.Part("files"), p, pr)
	case pullRequestChecks:
		a.drawPullRequestChecksAndReviews(c.Part("checks-reviews"), p, pr)
	default:
		a.drawPullRequestOverview(c.Part("overview"), p, pr)
	}
}

// Refresh and the sidebar entry remain available when a detail read fails.
// Wrapping keeps every action reachable when the editor group is split narrowly.
func (a *App) drawPullRequestActions(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	ui.Flow(c).FillWidth().Shrink(0).Gap(6).LineGap(6).Items(ui.Center).Children(func() {
		if ui.Button(c, i18n.Shared(lang, "desktop.github.refresh")).Icon(icons.RefreshCw).IconOnly().Outline().Disabled(pr.mergePending || pr.busy || pr.replyPending).Clicked() {
			c.After(func() { a.loadPullRequestDetail(p, pr) })
		}
		if ui.Button(c, i18n.Shared(lang, "desktop.github.toolWindow.title")).Icon(icons.Github).IconOnly().Outline().Clicked() {
			c.After(func() { a.openPullRequests(p) })
		}
		if pr.detail == nil {
			return
		}
		if ui.Button(c, i18n.Shared(lang, "desktop.github.openInBrowser")).Outline().Clicked() {
			url := pr.detail.URL
			c.After(func() { a.openPullRequestInBrowser(url) })
		}
		if ui.Button(c, i18n.Shared(lang, "desktop.github.reviewCheckout")).Outline().Disabled(pr.busy || pr.mergePending).Clicked() {
			c.After(func() { a.previewPullRequestCheckout(p, pr) })
		}
	})
}

// The conversation creates only visible comment rows; the composer remains reachable
// without scrolling through a long discussion.
func (a *App) drawPullRequestOverview(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	ui.List(c.Part("conversation"), &pr.conversationList, 1+len(pr.comments), func(row ui.ListRow) {
		row.Element.FillWidth().PadSides(6, 14, 6, 14).Children(func() {
			ui.Column(row.C).FillWidth().Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
				if row.Index == 0 {
					ui.Row(row.C).FillWidth().Items(ui.Center).PadSides(7, 12, 7, 12).Children(func() {
						ui.Text(row.C, pr.detail.Author.Login).FontSize(size).Weight(gfx.WeightSemibold)
					})
					ui.Divider(row.C)
					ui.Column(row.C).FillWidth().Gap(8).PadSides(10, 12, 10, 12).Children(func() {
						if pr.detail.Body != "" {
							a.drawPullRequestText(row.C, &pr.descriptionText, i18n.Shared(lang, "desktop.github.prBody"), true)
						}
						a.drawPullRequestCheckout(row.C, p, pr)
					})
					return
				}
				comment := pr.comments[row.Index-1]
				ui.Row(row.C).FillWidth().Items(ui.Center).PadSides(7, 12, 7, 12).Children(func() {
					ui.Text(row.C, comment.Author.Login).FontSize(size).Weight(gfx.WeightSemibold)
				})
				ui.Divider(row.C)
				ui.Column(row.C).FillWidth().PadSides(10, 12, 10, 12).Children(func() {
					a.drawPullRequestText(row.C, &pr.commentTexts[row.Index-1], i18n.Shared(lang, "desktop.github.comment"), true)
				})
			})
		})
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
	ui.Divider(c)
	ui.Column(c.Part("reply")).FillWidth().Shrink(0).Gap(8).PadSides(10, 14, 10, 14).Background(a.colors.Panel).Children(func() {
		ui.TextField(c, &pr.replyField, i18n.Shared(lang, "desktop.github.reply"), i18n.Shared(lang, "desktop.github.reply")).FillWidth()
		ui.Flow(c).FillWidth().Gap(6).LineGap(6).Children(func() {
			if ui.Button(c, i18n.Shared(lang, "desktop.github.comment")).Outline().Disabled(pr.replyPending || strings.TrimSpace(pr.replyField.Text()) == "").Clicked() {
				c.After(func() { a.postPullRequestComment(p, pr) })
			}
			if ui.Button(c, i18n.Shared(lang, "desktop.github.approve")).Outline().Disabled(pr.replyPending).Clicked() {
				c.After(func() { a.submitPullRequestReview(p, pr, "APPROVE") })
			}
			if ui.Button(c, i18n.Shared(lang, "desktop.github.requestChanges")).Outline().Disabled(pr.replyPending).Clicked() {
				c.After(func() { a.submitPullRequestReview(p, pr, "REQUEST_CHANGES") })
			}
		})
	})
}

func (a *App) drawPullRequestFiles(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	if pr.filesErr != "" {
		ui.Paragraph(c, pr.filesErr, 3).Color(a.theme.Danger).Pad(12)
		return
	}
	if !pr.filesLoaded {
		a.gitEmpty(c, i18n.Shared(lang, "desktop.github.loading"))
		return
	}
	if len(pr.files) == 0 {
		a.gitEmpty(c, i18n.Shared(lang, "desktop.github.noFiles"))
		return
	}
	statSize := a.theme.Metrics.FontSizeS - 1
	ui.List(c, &pr.filesList, len(pr.files), func(row ui.ListRow) {
		file := pr.files[row.Index]
		row.Element.FillWidth().PadSides(6, 14, 6, 14).Children(func() {
			ui.Column(row.C.Key(file.Path)).FillWidth().Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(8).PadSides(6, 10, 6, 10).Children(func() {
					ui.Icon(row.C, icons.File).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
					if ui.Button(row.C, file.Path).Ghost().Clicked() {
						c.After(func() { a.openReviewLine(p, pr, file.Path, nil) })
					}
					ui.Spacer(row.C)
					ui.Text(row.C, i18n.SharedFormat(lang, "desktop.github.fileStats", map[string]string{"additions": strconv.FormatUint(file.Additions, 10), "deletions": strconv.FormatUint(file.Deletions, 10)})).Mono().FontSize(statSize).Color(a.colors.Subtle).PadX(6).PadY(2).Radius(4).Background(a.colors.Hover).Shrink(0)
				})
				if file.Patch != nil {
					ui.Divider(row.C)
					ui.Column(row.C).FillWidth().PadSides(8, 12, 8, 12).Children(func() {
						a.drawPullRequestText(row.C, &pr.fileTexts[row.Index], file.Path, false)
					})
				}
			})
		})
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
}

func (a *App) drawPullRequestMerge(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Flow(c).FillWidth().Gap(6).LineGap(6).Items(ui.Center).Children(func() {
			method := pr.mergeMethod
			if ui.Select(c, &method, []string{"merge", "squash", "rebase"}, func(value string) string { return pullRequestMergeMethodText(lang, value) }).
				Label(i18n.Shared(lang, "desktop.github.merge.method")).Disabled(pr.mergePending).Changed() {
				c.After(func() { a.setPullRequestMergeMethod(pr, method) })
			}
			ui.Button(c, i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
				Tooltip(i18n.Shared(lang, "desktop.github.merge.help"))
			label := i18n.Shared(lang, "desktop.github.merge.action")
			if pr.mergePending {
				label = i18n.Shared(lang, "desktop.github.merge.busy")
			}
			if ui.Button(c, label).Disabled(!pr.pullRequestMergeReady() || a.githubToken() == "").Clicked() {
				c.After(func() { a.confirmPullRequestMerge(pr) })
			}
		})
		if !pr.mergePending && !pr.pullRequestMergeReady() {
			ui.Text(c, i18n.Shared(lang, "desktop.github.merge.unavailable")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().FillWidth()
		}
		if confirm := pr.mergeConfirm; confirm != nil {
			ui.Column(c).FillWidth().Gap(8).PadSides(10, 12, 10, 12).Radius(6).Background(a.colors.Accent.WithAlpha(0.08)).Stroke(1, a.colors.Accent.WithAlpha(0.32)).Children(func() {
				ui.Paragraph(c, i18n.SharedFormat(lang, "desktop.github.merge.confirmBody", map[string]string{
					"number": strconv.FormatUint(confirm.number, 10), "method": pullRequestMergeMethodText(lang, confirm.method), "base": pr.detail.BaseRef,
				}), 3).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium)
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					if ui.Button(c, i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
						c.After(func() { pr.mergeConfirm = nil })
					}
					if ui.Button(c, i18n.Shared(lang, "desktop.github.merge.confirm")).Disabled(!pr.pullRequestMergeReady()).Clicked() {
						c.After(func() { a.mergePullRequest(p, pr) })
					}
				})
			})
		}
	})
}

func (a *App) drawPullRequestCheckout(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	if pr.preview == nil {
		if pr.checkoutOK {
			ui.Text(c, i18n.Shared(lang, "desktop.github.checkedOutHint")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		}
		return
	}
	plan := pr.preview.Plan
	ui.Text(c, i18n.SharedFormat(lang, "desktop.github.checkoutBranch", map[string]string{"branch": plan.Branch})).FontSize(a.theme.Metrics.FontSizeS)
	if !plan.Allowed {
		ui.Paragraph(c, i18n.Shared(lang, "desktop.github.branchExists"), 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
		return
	}
	if ui.Button(c, i18n.Shared(lang, "desktop.github.confirmCheckout")).Disabled(pr.busy).Clicked() {
		c.After(func() { a.checkoutPullRequest(p, pr) })
	}
}

func pullRequestFilterText(lang i18n.Language, filter string) string {
	switch filter {
	case "closed":
		return i18n.Shared(lang, "desktop.github.filter.closed")
	case "all":
		return i18n.Shared(lang, "desktop.github.filter.all")
	default:
		return i18n.Shared(lang, "desktop.github.filter.open")
	}
}

func pullRequestTabText(lang i18n.Language, tab string) string {
	switch tab {
	case pullRequestFiles:
		return i18n.Shared(lang, "desktop.github.tab.files")
	case pullRequestChecks:
		return i18n.Shared(lang, "desktop.github.tab.checks")
	default:
		return i18n.Shared(lang, "desktop.github.tab.overview")
	}
}

func pullRequestMergeMethodText(lang i18n.Language, method string) string {
	switch method {
	case "merge":
		return i18n.Shared(lang, "desktop.github.merge.method.merge")
	case "rebase":
		return i18n.Shared(lang, "desktop.github.merge.method.rebase")
	default:
		return i18n.Shared(lang, "desktop.github.merge.method.squash")
	}
}

func pullRequestStateText(lang i18n.Language, pr *githubapi.PullRequest) string {
	switch {
	case pr.IsMerged:
		return i18n.Shared(lang, "desktop.github.state.merged")
	case pr.IsDraft:
		return i18n.Shared(lang, "desktop.github.draft")
	case strings.EqualFold(pr.State, "closed"):
		return i18n.Shared(lang, "desktop.github.filter.closed")
	default:
		return i18n.Shared(lang, "desktop.github.filter.open")
	}
}
