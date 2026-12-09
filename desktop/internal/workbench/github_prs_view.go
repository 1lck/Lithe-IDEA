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

// The GitHub sidebar follows IDEA's pull request tool window: actions sit on the
// tool window title bar, a single compact row names the repository and the state
// filter, and the list below shows two-line rows whose title is the primary fact.
const (
	pullRequestRowHeight = 46
	pullRequestEditorPad = 16
)

// githubToolActions declares the GitHub tool window's title-bar actions, beside
// its hide button, as the Project and Git tool windows declare theirs.
func (a *App) githubToolActions(c ui.C, p *project) {
	pr, lang := &a.pullRequests, a.language()
	ui.Row(c).Shrink(0).Items(ui.Center).Gap(2).Children(func() {
		if _, hit := a.toolIconButton(c.Part("new"), i18n.Shared(lang, "desktop.github.newPullRequest"), icons.Plus, a.prCreate.open, pr.repo == nil || a.prCreate.open); hit {
			c.After(func() { a.openCreatePullRequest(p) })
		}
		if _, hit := a.toolIconButton(c.Part("refresh"), i18n.Shared(lang, "desktop.github.refresh"), icons.RefreshCw, false, pr.repo == nil || a.prCreate.open); hit {
			c.After(func() { a.performed("github.pullRequests.refresh", surfaceButton); a.refreshPullRequests(p) })
		}
	})
}

// githubPanel belongs directly to the shell's tool body, alongside Git. Project
// and dock lifecycle callbacks initialize its data before painting.
func (a *App) githubPanel(c ui.C, p *project) {
	pr := &a.pullRequests
	lang := a.language()
	ui.Column(c.Part("github-workspace")).Fill().MinHeight(0).Gap(0).Children(func() {
		if !a.prCreate.open {
			ui.Row(c.Part("toolbar")).FillWidth().Shrink(0).Height(panelHeaderHeight).PadSides(0, 8, 0, 12).Gap(8).Items(ui.Center).Children(func() {
				if pr.repo != nil {
					ui.Text(c, pr.repo.Owner+"/"+pr.repo.Name).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
				}
				ui.Spacer(c)
				filter := pr.filter
				if ui.Select(c, &filter, pullRequestFilters, func(value string) string { return pullRequestFilterText(lang, value) }).
					Label(i18n.Shared(lang, "desktop.github.filter.label")).Disabled(pr.repo == nil).Shrink(0).Changed() {
					c.After(func() { a.setPullRequestFilter(p, filter) })
				}
			})
			ui.Divider(c)
		}
		if pr.err != "" {
			ui.Paragraph(c, pr.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).PadSides(6, 12, 6, 12).Shrink(0)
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

// pullRequestStateBadge is the small rounded state label IDEA shows beside a
// pull request: tinted with the state color, never a full-width banner.
func (a *App) pullRequestStateBadge(c ui.C, pr *githubapi.PullRequest, height float32) {
	color := a.pullRequestStateColor(pr)
	ui.Row(c).Shrink(0).Height(height).Items(ui.Center).PadX(6).Radius(4).Background(color.WithAlpha(0.14)).Children(func() {
		ui.Text(c, pullRequestStateText(a.language(), pr)).FontSize(a.theme.Metrics.FontSizeS - 1).Weight(gfx.WeightMedium).Color(color)
	})
}

func pullRequestIsOpen(pr *githubapi.PullRequest) bool {
	return pr != nil && !pr.IsMerged && !pr.IsDraft && !strings.EqualFold(pr.State, "closed") && !strings.EqualFold(pr.State, "merged")
}

// Each row keeps IDEA's hierarchy: the title on the first line, then the number,
// author and branches in secondary text. Open is the expected state, so only a
// draft, closed or merged pull request carries a badge.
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
	clicked := false
	if pr.list.Key == nil {
		pr.list.Key = pr.pullRequestRowID
		pr.list.Label = func(i int) string { return pr.items[i].Title }
	}
	ui.List(c.Part("pull-request-list"), &pr.list, len(pr.items), func(row ui.ListRow) {
		item := pr.items[row.Index]
		look := row.Element.FillWidth().Height(pullRequestRowHeight).PadSides(5, 10, 5, 12).Items(ui.Center).
			Hover(ui.Look{}.Background(a.colors.Hover))
		if pr.selected == item.Number {
			look = look.Background(a.colors.Active)
		}
		look.Children(func() {
			ui.Column(row.C).FillWidth().MinWidth(0).Gap(3).Children(func() {
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(row.C, item.Title).Weight(gfx.WeightMedium).Ellipsis().Shrink(1).MinWidth(0)
					ui.Spacer(row.C)
					if !pullRequestIsOpen(&item) {
						a.pullRequestStateBadge(row.C, &item, 16)
					}
				})
				ui.Row(row.C).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(row.C, "#"+strconv.FormatUint(item.Number, 10)).FontSize(size).Color(a.colors.Subtle).Shrink(0)
					if item.Author.Login != "" {
						ui.Text(row.C, item.Author.Login).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					}
					if item.HeadRef != "" && item.BaseRef != "" {
						ui.Text(row.C, i18n.SharedFormat(lang, "desktop.github.prBranches", map[string]string{"head": item.HeadRef, "base": item.BaseRef})).
							FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(2).MinWidth(0)
					}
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

var pullRequestDetailTabs = []string{pullRequestOverview, pullRequestFiles, pullRequestChecks}

// drawPullRequestDetail lays a PR editor tab out as IDEA's pull request details:
// a flat header with the title, number, state and branches and an icon toolbar;
// the shared tool tabs for Conversation, Files and Checks; the selected page; and
// a status panel pinned to the bottom with mergeability, checks and the merge action.
func (a *App) drawPullRequestDetail(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	if pr.detail == nil {
		ui.Row(c.Part("toolbar")).FillWidth().Shrink(0).Height(panelHeaderHeight).PadX(10).Items(ui.Center).Children(func() {
			ui.Spacer(c)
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
	ui.Column(c.Part("summary")).FillWidth().Shrink(0).Gap(6).PadSides(12, 10, 6, pullRequestEditorPad).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text(c, d.Title).FontSize(a.theme.Metrics.FontSizeL).Weight(gfx.WeightSemibold).Ellipsis().Shrink(1).MinWidth(0)
			ui.Text(c, "#"+strconv.FormatUint(d.Number, 10)).FontSize(a.theme.Metrics.FontSizeL).Color(a.colors.Subtle).Shrink(0)
			ui.Spacer(c)
			a.drawPullRequestActions(c.Part("actions"), p, pr)
		})
		ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
			a.pullRequestStateBadge(c, d, 18)
			if d.Author.Login != "" {
				ui.Text(c, d.Author.Login).FontSize(size).Weight(gfx.WeightMedium).Ellipsis().Shrink(1).MinWidth(0)
			}
			ui.Text(c, i18n.SharedFormat(lang, "desktop.github.prBranches", map[string]string{"head": d.HeadRef, "base": d.BaseRef})).
				FontSize(size).Mono().Color(a.colors.Subtle).PadX(6).PadY(1).Radius(4).Background(a.colors.Hover).Ellipsis().Shrink(2).MinWidth(0)
			ui.Spacer(c)
			ui.Text(c, pr.repo.Owner+"/"+pr.repo.Name).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(3).MinWidth(0)
		})
		if pr.detailErr != "" {
			ui.Row(c).FillWidth().PadSides(6, 10, 6, 10).Radius(6).Background(a.theme.Danger.WithAlpha(0.08)).Children(func() {
				ui.Paragraph(c, pr.detailErr, 3).FontSize(size).Color(a.theme.Danger).Grow(1)
			})
		}
	})
	selected := 0
	for i, tab := range pullRequestDetailTabs {
		if pr.tab == tab {
			selected = i
		}
	}
	labels := make([]string, len(pullRequestDetailTabs))
	for i, tab := range pullRequestDetailTabs {
		labels[i] = pullRequestTabText(lang, tab)
	}
	ui.Row(c.Part("detail-tabs")).FillWidth().Shrink(0).PadSides(0, 10, 0, pullRequestEditorPad-toolTabPad).Items(ui.Center).Children(func() {
		a.toolTabsWith(c.Part("nav"), selected, labels, func(index int) { a.showPullRequestTab(p, pr, pullRequestDetailTabs[index]) })
	})
	ui.Divider(c)
	ui.Column(c.Part("page")).FillWidth().Grow(1).MinHeight(0).Children(func() {
		switch pr.tab {
		case pullRequestFiles:
			a.drawPullRequestFiles(c.Part("files"), p, pr)
		case pullRequestChecks:
			a.drawPullRequestChecksAndReviews(c.Part("checks-reviews"), p, pr)
		default:
			a.drawPullRequestOverview(c.Part("overview"), p, pr)
		}
	})
	ui.Divider(c)
	a.drawPullRequestMerge(c.Part("merge"), p, pr)
}

// drawPullRequestActions is the detail header's icon toolbar. Refresh and the
// sidebar entry remain available when a detail read fails.
func (a *App) drawPullRequestActions(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	ui.Row(c).Shrink(0).Items(ui.Center).Gap(2).Children(func() {
		if pr.detail != nil {
			if _, hit := a.toolIconButton(c.Part("checkout"), i18n.Shared(lang, "desktop.github.reviewCheckout"), icons.GitBranch, pr.preview != nil, pr.busy || pr.mergePending); hit {
				c.After(func() { a.previewPullRequestCheckout(p, pr) })
			}
			if _, hit := a.toolIconButton(c.Part("browser"), i18n.Shared(lang, "desktop.github.openInBrowser"), icons.ExternalLink, false, pr.detail.URL == ""); hit {
				url := pr.detail.URL
				c.After(func() { a.openPullRequestInBrowser(url) })
			}
		}
		if _, hit := a.toolIconButton(c.Part("refresh"), i18n.Shared(lang, "desktop.github.refresh"), icons.RefreshCw, false, pr.mergePending || pr.busy || pr.replyPending); hit {
			c.After(func() { a.loadPullRequestDetail(p, pr) })
		}
		if _, hit := a.toolIconButton(c.Part("sidebar"), i18n.Shared(lang, "desktop.github.toolWindow.title"), icons.Github, false, false); hit {
			c.After(func() { a.openPullRequests(p) })
		}
	})
}

// pullRequestCard is a timeline item: the author line, then the body. It keeps the
// light, single-stroke card the Git log details use instead of nested boxes.
func (a *App) pullRequestCard(c ui.C, author string, body func()) {
	ui.Column(c).FillWidth().Gap(4).PadSides(8, 12, 10, 12).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
		ui.Text(c, author).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightSemibold).Ellipsis()
		body()
	})
}

// The conversation creates only visible comment rows; the composer remains reachable
// without scrolling through a long discussion.
func (a *App) drawPullRequestOverview(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	ui.List(c.Part("conversation"), &pr.conversationList, 1+len(pr.comments), func(row ui.ListRow) {
		top := float32(4)
		if row.Index == 0 {
			top = 12
		}
		row.Element.FillWidth().PadSides(top, pullRequestEditorPad, 4, pullRequestEditorPad).Children(func() {
			if row.Index == 0 {
				a.pullRequestCard(row.C, pr.detail.Author.Login, func() {
					if pr.detail.Body != "" {
						a.drawPullRequestMarkdown(row.C, pr.descriptionText, i18n.Shared(lang, "desktop.github.prBody"))
					}
					a.drawPullRequestCheckout(row.C, p, pr)
				})
				return
			}
			comment := pr.comments[row.Index-1]
			a.pullRequestCard(row.C, comment.Author.Login, func() {
				a.drawPullRequestMarkdown(row.C, pr.commentTexts[row.Index-1], i18n.Shared(lang, "desktop.github.comment"))
			})
		})
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
	ui.Column(c.Part("reply")).FillWidth().Shrink(0).Gap(8).PadSides(8, pullRequestEditorPad, 10, pullRequestEditorPad).Children(func() {
		ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c, i18n.Shared(lang, "desktop.github.reply")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer(c)
			a.pullRequestMarkdownToggle(c.Part("mode"), &pr.replyMarkdown, pr.replyPending)
		})
		a.drawPullRequestMarkdownDraft(c.Part("body"), &pr.replyField, &pr.replyMarkdown, i18n.Shared(lang, "desktop.github.reply"), 96, pr.replyPending)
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
	if pr.diffErr != "" {
		ui.Paragraph(c, pr.diffErr, 3).Color(a.theme.Danger).Pad(12).Shrink(0)
	}
	statSize := a.theme.Metrics.FontSizeS - 1
	ui.List(c, &pr.filesList, len(pr.files), func(row ui.ListRow) {
		file := pr.files[row.Index]
		hasPatch := pullRequestHasPatch(file)
		disabled := pr.diffCancel != nil || !hasPatch
		top := float32(4)
		if row.Index == 0 {
			top = 12
		}
		row.Element.FillWidth().PadSides(top, pullRequestEditorPad, 4, pullRequestEditorPad).Children(func() {
			ui.Column(row.C.Key(file.Path)).FillWidth().Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
				ui.Row(row.C).FillWidth().Height(32).Items(ui.Center).Gap(6).PadX(8).Children(func() {
					ui.Icon(row.C, icons.File).Size(14, 14).Color(a.colors.Subtle).Shrink(0)
					if ui.Button(row.C, file.Path).Ghost().Shrink(1).MinWidth(0).Disabled(disabled).Clicked() {
						c.After(func() { a.openPullRequestDiff(p, pr, file) })
					}
					ui.Spacer(row.C)
					ui.Text(row.C, i18n.SharedFormat(lang, "desktop.github.fileStats", map[string]string{"additions": strconv.FormatUint(file.Additions, 10), "deletions": strconv.FormatUint(file.Deletions, 10)})).Mono().FontSize(statSize).Color(a.colors.Subtle).Shrink(0)
					if _, hit := a.toolIconButton(row.C.Part("diff"), i18n.Shared(lang, "desktop.github.diff.open"), icons.Columns2, false, disabled); hit {
						c.After(func() { a.openPullRequestDiff(p, pr, file) })
					}
				})
				if !hasPatch {
					ui.Paragraph(row.C, i18n.Shared(lang, "desktop.github.diff.unavailable"), 4).FontSize(statSize).Color(a.colors.Subtle).PadSides(0, 8, 8, 8)
				}
			})
		})
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
}

// pullRequestStatusLine is one line of the status panel: an icon in the state's
// color and the explanation in ordinary text, as IDEA's merge status rows read.
func (a *App) pullRequestStatusLine(c ui.C, icon gfx.Icon, color gfx.Color, text string) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(6).Children(func() {
		ui.Icon(c, icon).Size(14, 14).Color(color).Shrink(0)
		ui.Paragraph(c, text, 3).FontSize(a.theme.Metrics.FontSizeS).Grow(1).MinWidth(0)
	})
}

// pullRequestChecksStatus summarizes the head commit's checks, worst state first.
// It reports false while the checks are unknown, so the panel shows no stale line.
func (a *App) pullRequestChecksStatus(lang i18n.Language, pr *pullRequestTab) (gfx.Icon, gfx.Color, string, bool) {
	if pr.detail.HeadSHA == nil || *pr.detail.HeadSHA == "" || !pr.checksLoaded {
		return gfx.Icon{}, gfx.Color{}, "", false
	}
	if len(pr.checks) == 0 {
		return icons.Minus, a.colors.Subtle, i18n.Shared(lang, "desktop.github.noChecks"), true
	}
	failed, running, unknown := false, false, false
	for _, check := range pr.checks {
		switch checkState(check) {
		case checkStateFailed:
			failed = true
		case checkStateRunning:
			running = true
		case checkStateUnknown:
			unknown = true
		}
	}
	switch {
	case failed:
		return icons.CircleX, a.theme.Danger, i18n.Shared(lang, "desktop.github.status.checksFailed"), true
	case running:
		return icons.LoaderCircle, a.colors.Warning, i18n.Shared(lang, "desktop.github.status.checksRunning"), true
	case unknown:
		return icons.CircleAlert, a.colors.Warning, i18n.Shared(lang, "desktop.github.checkUnknown"), true
	}
	return icons.CircleCheck, a.colors.Success, i18n.Shared(lang, "desktop.github.status.checksPassed"), true
}

// pullRequestMergeStatus explains why the merge action is or is not available,
// with the most specific reason GitHub's normalized facts allow.
func (a *App) pullRequestMergeStatus(lang i18n.Language, pr *pullRequestTab) (gfx.Icon, gfx.Color, string) {
	d := pr.detail
	switch {
	case pr.mergePending:
		return icons.LoaderCircle, a.colors.Subtle, i18n.Shared(lang, "desktop.github.merge.busy")
	case d.IsMerged || strings.EqualFold(d.State, "merged"):
		return icons.CircleCheck, a.colors.Accent, i18n.Shared(lang, "desktop.github.status.merged")
	case strings.EqualFold(d.State, "closed"):
		return icons.CircleSlash, a.theme.Danger, i18n.Shared(lang, "desktop.github.status.closed")
	case d.IsDraft:
		return icons.CircleDot, a.colors.Subtle, i18n.Shared(lang, "desktop.github.status.draft")
	case d.IsMergeable == nil:
		return icons.CircleAlert, a.colors.Warning, i18n.Shared(lang, "desktop.github.status.mergeUnknown")
	case !*d.IsMergeable:
		return icons.CircleX, a.theme.Danger, i18n.Shared(lang, "desktop.github.status.conflicts")
	case a.githubToken() == "":
		return icons.CircleAlert, a.colors.Warning, i18n.Shared(lang, "desktop.github.status.signIn")
	case pr.pullRequestMergeReady():
		return icons.CircleCheck, a.colors.Success, i18n.Shared(lang, "desktop.github.status.ready")
	}
	return icons.CircleAlert, a.colors.Subtle, i18n.Shared(lang, "desktop.github.merge.unavailable")
}

// drawPullRequestMerge is the status panel pinned under every detail page: the
// merge and checks state on the left and, while the pull request is open, the
// merge method and action on the right. The confirmation stays inline above it.
func (a *App) drawPullRequestMerge(c ui.C, p *project, pr *pullRequestTab) {
	lang := a.language()
	d := pr.detail
	mergeable := !d.IsMerged && !strings.EqualFold(d.State, "closed") && !strings.EqualFold(d.State, "merged")
	ui.Column(c).FillWidth().Shrink(0).Gap(10).PadSides(10, pullRequestEditorPad, 10, pullRequestEditorPad).Background(a.colors.Panel).Children(func() {
		if confirm := pr.mergeConfirm; confirm != nil {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(8).PadSides(8, 10, 8, 12).Radius(6).Background(a.colors.Accent.WithAlpha(0.08)).Stroke(1, a.colors.Accent.WithAlpha(0.32)).Children(func() {
				ui.Paragraph(c, i18n.SharedFormat(lang, "desktop.github.merge.confirmBody", map[string]string{
					"number": strconv.FormatUint(confirm.number, 10), "method": pullRequestMergeMethodText(lang, confirm.method), "base": d.BaseRef,
				}), 3).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Grow(1).MinWidth(0)
				ui.Row(c).Shrink(0).Gap(8).Children(func() {
					if ui.Button(c, i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
						c.After(func() { pr.mergeConfirm = nil })
					}
					if ui.Button(c, i18n.Shared(lang, "desktop.github.merge.confirm")).Disabled(!pr.pullRequestMergeReady()).Clicked() {
						c.After(func() { a.mergePullRequest(p, pr) })
					}
				})
			})
		}
		ui.Flow(c).FillWidth().Items(ui.Center).Gap(12).LineGap(8).Children(func() {
			ui.Column(c).Grow(1).MinWidth(220).Gap(4).Children(func() {
				icon, color, text := a.pullRequestMergeStatus(lang, pr)
				a.pullRequestStatusLine(c.Part("merge-state"), icon, color, text)
				if icon, color, text, ok := a.pullRequestChecksStatus(lang, pr); ok {
					a.pullRequestStatusLine(c.Part("checks-state"), icon, color, text)
				}
			})
			if !mergeable {
				return
			}
			ui.Row(c).Shrink(0).Items(ui.Center).Gap(6).Children(func() {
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
		})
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
