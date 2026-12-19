package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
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
func (a *App) githubToolActions(p *project) {
	pr, lang := &a.pullRequests, a.language()
	ui.Row().Shrink(0).Items(ui.Center).Gap(2).Children(func() {
		a.githubInboxAction(p)
		ui.Part("new")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.newPullRequest"), icons.Plus, a.prCreate.open, pr.inbox.open || !pr.localRepository(p, pr.repo) || a.prCreate.open || pr.repositoryForm != nil || a.githubToken() == ""); hit {
			ui.After(func() { a.openCreatePullRequest(p) })
		}
		ui.Part("refresh")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.refresh"), icons.RefreshCw, false, !pr.open || pr.restoring || a.prCreate.open); hit {
			ui.After(func() {
				if a.project == p && pr.open && !pr.restoring && !a.prCreate.open {
					a.performed("github.pullRequests.refresh", surfaceButton)
					a.refreshPullRequests(p)
				}
			})
		}
	})
}

// githubPanel belongs directly to the shell's tool body, alongside Git. Project
// and dock lifecycle callbacks initialize its data before painting.
func (a *App) githubPanel(p *project) {
	pr := &a.pullRequests
	ui.Part("github-workspace")
	ui.Column().Fill().MinHeight(0).Gap(0).Children(func() {
		if pr.inbox.open && !a.prCreate.open {
			a.drawGitHubInbox(p)
			return
		}
		if !a.prCreate.open {
			a.drawGitHubRepositoryToolbar(p)
			ui.Divider()
		}
		if pr.err != "" {
			ui.Paragraph(pr.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).PadSides(6, 12, 6, 12).Shrink(0)
		}
		if a.prCreate.open {
			ui.Part("create")
			a.drawCreatePullRequestForm(p)
		} else if pr.err == "" && pr.repo != nil && pr.filter == "open" {
			ui.Part("repository-body")
			ui.Column().Fill().MinHeight(0).Children(func() {
				s := &pr.repositoryList
				a.drawGitHubItems(p, s, !pr.loaded, len(s.filter.summary(a.language())))
			})
		} else if pr.err == "" {
			ui.Part("list")
			a.drawPullRequestList(p)
		}
	})
}

func (a *App) drawGitHubRepositoryToolbar(p *project) {
	pr, lang := &a.pullRequests, a.language()
	ui.Part("toolbar")
	ui.Row().FillWidth().Shrink(0).Height(panelHeaderHeight).PadX(8).Gap(4).Items(ui.Center).Children(func() {
		if form := pr.repositoryForm; form != nil {
			label := i18n.Shared(lang, "desktop.github.repository.input")
			ui.Part("repository-name")
			enter := ui.TextField(&form.field, label, label).Grow(1).MinWidth(0).AutoFocus().Disabled(form.busy).Submitted()
			ui.Part("register")
			_, add := a.toolIconButton(i18n.Shared(lang, "desktop.github.repository.confirm"), icons.Check, false, form.busy || strings.TrimSpace(form.field.Text()) == "")
			if add || (enter && !form.busy) {
				ui.After(func() { a.addGitHubRepository(p) })
			}
			ui.Part("cancel")
			if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.gitReview.cancel"), icons.X, false, form.busy); hit {
				ui.After(func() {
					if !form.busy {
						pr.repositoryForm = nil
					}
				})
			}
			return
		}
		selected := pr.repositories.Selected
		choices := append([]core.GitHubRepo{{}}, pr.repositories.Registered...)
		ui.Part("repository")
		if ui.Select(&selected, choices, func(repo core.GitHubRepo) string {
			if repo != (core.GitHubRepo{}) {
				return githubRepositoryName(repo)
			}
			if pr.repositories.followOrigin() && pr.repo != nil {
				return i18n.SharedFormat(lang, "desktop.github.repository.originName", map[string]string{"repository": githubRepositoryName(*pr.repo)})
			}
			return i18n.Shared(lang, "desktop.github.repository.origin")
		}).Label(i18n.Shared(lang, "desktop.github.repository.label")).Disabled(!pr.open || pr.restoring).Grow(1).Shrink(1).MinWidth(0).Changed() {
			if a.project == p && pr.open && !pr.restoring && !a.prCreate.open {
				a.performed("github.repository.select", surfaceButton)
				a.changeGitHubRepository(p, selected, false)
			}
		}
		ui.Part("add-repository")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.repository.add"), icons.FolderPlus, false, !pr.open || pr.restoring); hit {
			ui.After(func() {
				if a.project == p && pr.open && !pr.restoring && !a.prCreate.open {
					pr.repositoryForm = &githubRepositoryForm{}
				}
			})
		}
		ui.Part("remove-repository")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.repository.remove"), icons.Minus, false, !pr.open || pr.restoring || pr.repositories.followOrigin()); hit {
			ui.After(func() {
				if a.project != p || !a.pullRequests.open || a.pullRequests.restoring || a.prCreate.open || a.pullRequests.repositories.followOrigin() {
					return
				}
				a.performed("github.repository.remove", surfaceButton)
				a.changeGitHubRepository(p, selected, true)
			})
		}
		filter := pr.filter
		ui.Part("filter")
		if ui.Select(&filter, pullRequestFilters, func(value string) string { return pullRequestFilterText(lang, value) }).
			Label(i18n.Shared(lang, "desktop.github.filter.label")).Disabled(!pr.open || pr.restoring || pr.repo == nil).Shrink(0).Changed() {
			if a.project == p && a.pullRequests.open && !a.pullRequests.restoring && a.pullRequests.repo != nil {
				a.setPullRequestFilter(p, filter)
			}
		}
	})
	if form := pr.repositoryForm; form != nil && form.err != "" {
		ui.Paragraph(form.err, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).PadSides(6, 12, 6, 12).Shrink(0)
	}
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
func (a *App) pullRequestStateBadge(pr *githubapi.PullRequest, height float32) {
	color := a.pullRequestStateColor(pr)
	ui.Row().Shrink(0).Height(height).Items(ui.Center).PadX(6).Radius(4).Background(color.WithAlpha(0.14)).Children(func() {
		ui.Text(pullRequestStateText(a.language(), pr)).FontSize(a.theme.Metrics.FontSizeS - 1).Weight(gfx.WeightMedium).Color(color)
	})
}

// githubLabelChip is one GitHub label in a detail header. A neutral capsule keeps
// label names legible in both themes.
func (a *App) githubLabelChip(name string) {
	ui.Row().Shrink(0).Height(18).Items(ui.Center).PadX(6).Radius(9).Background(a.colors.Hover).Children(func() {
		ui.Text(name).FontSize(a.theme.Metrics.FontSizeS - 1).Color(a.colors.Subtle)
	})
}

func pullRequestIsOpen(pr *githubapi.PullRequest) bool {
	return pr != nil && !pr.IsMerged && !pr.IsDraft && !strings.EqualFold(pr.State, "closed") && !strings.EqualFold(pr.State, "merged")
}

// Each row keeps IDEA's hierarchy: the title on the first line, then the number,
// author and branches in secondary text. Open is the expected state, so only a
// draft, closed or merged pull request carries a badge.
func (a *App) drawPullRequestList(p *project) {
	pr, lang := &a.pullRequests, a.language()
	if !pr.loaded && len(pr.items) == 0 {
		a.gitEmpty(i18n.Shared(lang, "desktop.github.loading"))
		return
	}
	if len(pr.items) == 0 {
		a.gitEmpty(i18n.Shared(lang, "desktop.github.noPullRequests"))
		return
	}
	size := a.theme.Metrics.FontSizeS
	clicked := false
	if pr.list.Key == nil {
		pr.list.Key = pr.pullRequestRowID
		pr.list.Label = func(i int) string { return pr.items[i].Title }
	}
	ui.Part("pull-request-list")
	ui.List(&pr.list, len(pr.items), func(row ui.ListRow) {
		item := pr.items[row.Index]
		look := row.Element.FillWidth().Height(pullRequestRowHeight).PadSides(5, 10, 5, 12).Items(ui.Center).
			Hover(ui.Look{}.Background(a.colors.Hover))
		if pr.selected == item.Number {
			look = look.Background(a.colors.Active)
		}
		look.Children(func() {
			ui.Column().FillWidth().MinWidth(0).Gap(3).Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text(item.Title).Weight(gfx.WeightMedium).Ellipsis().Shrink(1).MinWidth(0)
					ui.Spacer()
					if !pullRequestIsOpen(&item) {
						a.pullRequestStateBadge(&item, 16)
					}
				})
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Text("#" + strconv.FormatUint(item.Number, 10)).FontSize(size).Color(a.colors.Subtle).Shrink(0)
					if item.Author.Login != "" {
						ui.Text(item.Author.Login).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					}
					if item.HeadRef != "" && item.BaseRef != "" {
						ui.Text(i18n.SharedFormat(lang, "desktop.github.prBranches", map[string]string{"head": item.HeadRef, "base": item.BaseRef})).
							FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(2).MinWidth(0)
					}
				})
			})
		})
		if row.Element.Clicked() {
			clicked = true
			ui.After(func() { a.selectPullRequest(p, item.Number) })
		}
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
	if pr.list.Changed() && !clicked {
		if index := pr.list.Selected(); index >= 0 && index < len(pr.items) {
			number := pr.items[index].Number
			ui.After(func() { a.selectPullRequest(p, number) })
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

var pullRequestDetailTabs = []string{pullRequestOverview, pullRequestFiles, pullRequestChecks, pullRequestAgentReview}

// drawPullRequestDetail lays a PR editor tab out as IDEA's pull request details:
// a flat header with the title, number, state and branches and an icon toolbar;
// the shared tool tabs for Conversation, Files and Checks; the selected page; and
// a status panel pinned to the bottom with mergeability, checks and the merge action.
func (a *App) drawPullRequestDetail(p *project, pr *pullRequestTab) {
	if pr.issue != nil {
		a.drawIssueDetail(p, pr)
		return
	}
	lang := a.language()
	if pr.detail == nil {
		ui.Part("toolbar")
		ui.Row().FillWidth().Shrink(0).Height(panelHeaderHeight).PadX(10).Items(ui.Center).Children(func() {
			ui.Spacer()
			ui.Part("actions")
			a.drawPullRequestActions(p, pr)
		})
		switch {
		case pr.detailErr != "":
			ui.Paragraph(pr.detailErr, 4).Color(a.theme.Danger).Pad(12)
		case pr.selected != 0:
			a.gitEmpty(i18n.Shared(lang, "desktop.github.loading"))
		default:
			a.gitEmpty(i18n.Shared(lang, "desktop.github.selectPullRequest"))
		}
		return
	}
	d, size := pr.detail, a.theme.Metrics.FontSizeS
	ui.Part("summary")
	ui.Column().FillWidth().Shrink(0).Gap(6).PadSides(12, 10, 6, pullRequestEditorPad).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text(d.Title).FontSize(a.theme.Metrics.FontSizeL).Weight(gfx.WeightSemibold).Ellipsis().Shrink(1).MinWidth(0)
			ui.Text("#" + strconv.FormatUint(d.Number, 10)).FontSize(a.theme.Metrics.FontSizeL).Color(a.colors.Subtle).Shrink(0)
			ui.Spacer()
			ui.Part("actions")
			a.drawPullRequestActions(p, pr)
		})
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			a.pullRequestStateBadge(d, 18)
			if d.Author.Login != "" {
				ui.Text(d.Author.Login).FontSize(size).Weight(gfx.WeightMedium).Ellipsis().Shrink(1).MinWidth(0)
			}
			ui.Text(i18n.SharedFormat(lang, "desktop.github.prBranches", map[string]string{"head": d.HeadRef, "base": d.BaseRef})).
				FontSize(size).Mono().Color(a.colors.Subtle).PadX(6).PadY(1).Radius(4).Background(a.colors.Hover).Ellipsis().Shrink(2).MinWidth(0)
			ui.Spacer()
			ui.Text(pr.repo.Owner + "/" + pr.repo.Name).FontSize(size).Color(a.colors.Subtle).Ellipsis().Shrink(3).MinWidth(0)
		})
		if len(d.Labels) > 0 {
			ui.Part("labels")
			ui.Flow().FillWidth().Gap(6).LineGap(6).Children(func() {
				for i, label := range d.Labels {
					if label.Name == "" {
						continue
					}
					ui.KeyInt(i)
					a.githubLabelChip(label.Name)
				}
			})
		}
		if pr.detailErr != "" {
			ui.Row().FillWidth().PadSides(6, 10, 6, 10).Radius(6).Background(a.theme.Danger.WithAlpha(0.08)).Children(func() {
				ui.Paragraph(pr.detailErr, 3).FontSize(size).Color(a.theme.Danger).Grow(1)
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
	ui.Part("detail-tabs")
	ui.Row().FillWidth().Shrink(0).PadSides(0, 10, 0, pullRequestEditorPad-toolTabPad).Items(ui.Center).Children(func() {
		ui.Part("nav")
		a.toolTabsWith(selected, labels, func(index int) { a.showPullRequestTab(p, pr, pullRequestDetailTabs[index]) })
	})
	ui.Divider()
	ui.Part("page")
	ui.Column().FillWidth().Grow(1).MinHeight(0).Children(func() {
		switch pr.tab {
		case pullRequestAgentReview:
			ui.Part("agent-review")
			a.drawGitHubAgentReview(p, pr)
		case pullRequestFiles:
			ui.Part("files")
			a.drawPullRequestFiles(p, pr)
		case pullRequestChecks:
			ui.Part("checks-reviews")
			a.drawPullRequestChecksAndReviews(p, pr)
		default:
			ui.Part("overview")
			a.drawPullRequestOverview(p, pr)
		}
	})
	ui.Divider()
	ui.Part("merge")
	a.drawPullRequestMerge(p, pr)
}

// drawPullRequestActions is the detail header's icon toolbar. Refresh and the
// sidebar entry remain available when a detail read fails.
func (a *App) drawPullRequestActions(p *project, pr *pullRequestTab) {
	lang := a.language()
	ui.Row().Shrink(0).Items(ui.Center).Gap(2).Children(func() {
		if pr.detail != nil {
			ui.Part("checkout")
			if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.reviewCheckout"), icons.GitBranch, pr.preview != nil, pr.busy || pr.mergePending || !a.canCheckoutPullRequest(p, pr)); hit {
				ui.After(func() { a.previewPullRequestCheckout(p, pr) })
			}
			ui.Part("browser")
			if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.openInBrowser"), icons.ExternalLink, false, pr.detail.URL == ""); hit {
				url := pr.detail.URL
				ui.After(func() { a.openPullRequestInBrowser(url) })
			}
		}
		ui.Part("refresh")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.refresh"), icons.RefreshCw, false, pr.mergePending || pr.busy || pr.replyPending); hit {
			ui.After(func() {
				if a.project == p && pr.open && !pr.mergePending && !pr.busy && !pr.replyPending {
					a.loadPullRequestDetail(p, pr)
				}
			})
		}
		ui.Part("sidebar")
		if _, hit := a.toolIconButton(i18n.Shared(lang, "desktop.github.toolWindow.title"), icons.Github, false, false); hit {
			ui.After(func() { a.openPullRequests(p) })
		}
	})
}

// pullRequestCard is a timeline item: the author line, then the body. It keeps the
// light, single-stroke card the Git log details use instead of nested boxes.
func (a *App) pullRequestCard(author string, body func()) {
	ui.Column().FillWidth().Gap(4).PadSides(8, 12, 10, 12).Radius(6).Background(a.colors.Panel).Stroke(1, a.colors.Line).Children(func() {
		ui.Text(author).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightSemibold).Ellipsis()
		body()
	})
}

// The conversation creates only visible comment rows; the composer remains reachable
// without scrolling through a long discussion.
func (a *App) drawPullRequestOverview(p *project, pr *pullRequestTab) {
	lang := a.language()
	ui.Part("conversation")
	ui.List(&pr.conversationList, 1+len(pr.comments), func(row ui.ListRow) {
		top := float32(4)
		if row.Index == 0 {
			top = 12
		}
		row.Element.FillWidth().PadSides(top, pullRequestEditorPad, 4, pullRequestEditorPad).Children(func() {
			if row.Index == 0 {
				a.pullRequestCard(pr.detail.Author.Login, func() {
					if pr.detail.Body != "" {
						a.drawPullRequestMarkdown(pr.descriptionText, i18n.Shared(lang, "desktop.github.prBody"))
					}
					a.drawPullRequestCheckout(p, pr)
				})
				return
			}
			comment := pr.comments[row.Index-1]
			a.pullRequestCard(comment.Author.Login, func() {
				a.drawPullRequestMarkdown(pr.commentTexts[row.Index-1], i18n.Shared(lang, "desktop.github.comment"))
			})
		})
	}).Scrollbars().FillWidth().Grow(1).MinHeight(0)
	ui.Part("reply")
	ui.Column().FillWidth().Shrink(0).Gap(8).PadSides(8, pullRequestEditorPad, 10, pullRequestEditorPad).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(lang, "desktop.github.reply")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer()
			ui.Part("mode")
			a.pullRequestMarkdownToggle(&pr.replyMarkdown, func() bool { return pr.replyPending })
		})
		ui.Part("body")
		a.drawPullRequestMarkdownDraft(&pr.replyField, &pr.replyMarkdown, i18n.Shared(lang, "desktop.github.reply"), 96, pr.replyPending)
		ui.Flow().FillWidth().Gap(6).LineGap(6).Children(func() {
			if ui.Button(i18n.Shared(lang, "desktop.github.comment")).Outline().Disabled(pr.replyPending || strings.TrimSpace(pr.replyField.Text()) == "").Clicked() {
				ui.After(func() { a.postPullRequestComment(p, pr) })
			}
			if ui.Button(i18n.Shared(lang, "desktop.github.approve")).Outline().Disabled(pr.replyPending).Clicked() {
				ui.After(func() { a.submitPullRequestReview(p, pr, "APPROVE") })
			}
			if ui.Button(i18n.Shared(lang, "desktop.github.requestChanges")).Outline().Disabled(pr.replyPending).Clicked() {
				ui.After(func() { a.submitPullRequestReview(p, pr, "REQUEST_CHANGES") })
			}
		})
	})
}

func (a *App) drawPullRequestFiles(p *project, pr *pullRequestTab) {
	lang := a.language()
	if pr.filesErr != "" {
		ui.Paragraph(pr.filesErr, 3).Color(a.theme.Danger).Pad(12)
		return
	}
	if !pr.filesLoaded {
		a.gitEmpty(i18n.Shared(lang, "desktop.github.loading"))
		return
	}
	if len(pr.files) == 0 {
		a.gitEmpty(i18n.Shared(lang, "desktop.github.noFiles"))
		return
	}
	if pr.diffErr != "" {
		ui.Paragraph(pr.diffErr, 3).Color(a.theme.Danger).Pad(12).Shrink(0)
	}
	a.drawPullRequestInlineDiffs(p, pr)
}

// pullRequestStatusLine is one line of the status panel: an icon in the state's
// color and the explanation in ordinary text, as IDEA's merge status rows read.
func (a *App) pullRequestStatusLine(icon gfx.Icon, color gfx.Color, text string) {
	ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
		ui.Icon(icon).Size(14, 14).Color(color).Shrink(0)
		ui.Paragraph(text, 3).FontSize(a.theme.Metrics.FontSizeS).Grow(1).MinWidth(0)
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
func (a *App) drawPullRequestMerge(p *project, pr *pullRequestTab) {
	lang := a.language()
	d := pr.detail
	mergeable := !d.IsMerged && !strings.EqualFold(d.State, "closed") && !strings.EqualFold(d.State, "merged")
	ui.Column().FillWidth().Shrink(0).Gap(10).PadSides(10, pullRequestEditorPad, 10, pullRequestEditorPad).Background(a.colors.Panel).Children(func() {
		if confirm := pr.mergeConfirm; confirm != nil {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).PadSides(8, 10, 8, 12).Radius(6).Background(a.colors.Accent.WithAlpha(0.08)).Stroke(1, a.colors.Accent.WithAlpha(0.32)).Children(func() {
				ui.Paragraph(i18n.SharedFormat(lang, "desktop.github.merge.confirmBody", map[string]string{
					"number": strconv.FormatUint(confirm.number, 10), "method": pullRequestMergeMethodText(lang, confirm.method), "base": d.BaseRef,
				}), 3).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Grow(1).MinWidth(0)
				ui.Row().Shrink(0).Gap(8).Children(func() {
					if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Disabled(pr.mergePending).Clicked() {
						ui.After(func() {
							if !pr.mergePending {
								pr.mergeConfirm = nil
							}
						})
					}
					if ui.Button(i18n.Shared(lang, "desktop.github.merge.confirm")).Primary().Disabled(!pr.pullRequestMergeReady()).Clicked() {
						ui.After(func() { a.mergePullRequest(p, pr) })
					}
				})
			})
		}
		ui.Flow().FillWidth().Items(ui.Center).Gap(12).LineGap(8).Children(func() {
			ui.Column().Grow(1).MinWidth(220).Gap(4).Children(func() {
				icon, color, text := a.pullRequestMergeStatus(lang, pr)
				ui.Part("merge-state")
				a.pullRequestStatusLine(icon, color, text)
				if icon, color, text, ok := a.pullRequestChecksStatus(lang, pr); ok {
					ui.Part("checks-state")
					a.pullRequestStatusLine(icon, color, text)
				}
			})
			if !mergeable {
				return
			}
			ui.Row().Shrink(0).Items(ui.Center).Gap(6).Children(func() {
				method := pr.mergeMethod
				if ui.Select(&method, []string{"merge", "squash", "rebase"}, func(value string) string { return pullRequestMergeMethodText(lang, value) }).
					Label(i18n.Shared(lang, "desktop.github.merge.method")).Disabled(pr.mergePending || pr.busy).Changed() {
					if a.project == p && pr.open && !pr.mergePending && !pr.busy {
						a.setPullRequestMergeMethod(pr, method)
						ui.Canvas().RequestFrame()
					}
				}
				ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
					Tooltip(i18n.Shared(lang, "desktop.github.merge.help"))
				label := i18n.Shared(lang, "desktop.github.merge.action")
				if pr.mergePending {
					label = i18n.Shared(lang, "desktop.github.merge.busy")
				}
				if ui.Button(label).Primary().Disabled(!pr.pullRequestMergeReady() || a.githubToken() == "").Clicked() {
					ui.After(func() { a.confirmPullRequestMerge(pr) })
				}
			})
		})
	})
}

func (a *App) drawPullRequestCheckout(p *project, pr *pullRequestTab) {
	if !a.canCheckoutPullRequest(p, pr) {
		return
	}
	lang := a.language()
	if pr.preview == nil {
		if pr.checkoutOK {
			ui.Text(i18n.Shared(lang, "desktop.github.checkedOutHint")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		}
		return
	}
	plan := pr.preview.Plan
	ui.Text(i18n.SharedFormat(lang, "desktop.github.checkoutBranch", map[string]string{"branch": plan.Branch})).FontSize(a.theme.Metrics.FontSizeS)
	if !plan.Allowed {
		ui.Paragraph(i18n.Shared(lang, "desktop.github.branchExists"), 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
		return
	}
	if ui.Button(i18n.Shared(lang, "desktop.github.confirmCheckout")).Primary().Disabled(pr.busy || pr.mergePending).Clicked() {
		ui.After(func() { a.checkoutPullRequest(p, pr) })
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
	case pullRequestAgentReview:
		return i18n.Shared(lang, "desktop.github.agentReview.title")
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
