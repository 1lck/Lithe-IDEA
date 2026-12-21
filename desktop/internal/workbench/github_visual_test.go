//go:build vivahead

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// The complete tool-window fixture uses no account, network, installed plugin or
// native window. Every session is owned and closed by the harness cleanup.
func TestVisualGitHubToolWindow(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en-US", "zh-CN"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &pullRequestRepositoryKernel{testKernel: &testKernel{Client: core.NewClient()}}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 800
					var err error
					session, err = headless.Open(config, nil, headless.Options{Scale: 1})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(newTestRepository(t))
				a := h.app
				capture := func(scene, key string) {
					t.Helper()
					a.invalidator.Invalidate()
					h.settleChain()
					if !h.shows(i18n.Shared(a.language(), key)) && !h.showsControl(i18n.Shared(a.language(), key)) {
						t.Fatalf("%s did not paint its expected localized content", scene)
					}
					if err := session.Screenshot(filepath.Join(out, "github-"+scene+"-"+theme+"-"+language+".png")); err != nil {
						t.Fatal(err)
					}
				}
				client := openDefaultGitHubRepository(t, h)
				capture("repository-default", "desktop.github.repository.add")
				checkDefaultGitHubRepository(t, h, client)
				firstRow := h.pageHit("fixture/workspace Restore editor tabs").Bounds
				search := i18n.Shared(a.language(), "desktop.github.inbox.search")
				bar := h.pageHit(search).Bounds
				if firstRow.Y-bar.Y-bar.Height/2 != 18.5 {
					t.Fatalf("expected 35px repository filter bar and divider, search=%+v first=%+v", bar, firstRow)
				}
				h.clickNamed(search)
				h.typeText("is:pr author:maya review-requested:@me")
				capture("repository-search", "desktop.github.inbox.closeSearch")
				if h.shows("Editor loses focus") || h.shows("Preview markdown") || firstRow != h.pageHit("fixture/workspace Restore editor tabs").Bounds {
					t.Fatal("repository search moved the list or returned unexpected matches")
				}
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.closeSearch"))
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.clear"))
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.filters"))
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.author"))
				h.clickNamed("@alice")
				capture("repository-filters", "desktop.github.inbox.reset")
				h.clickNamed(i18n.SharedFormat(a.language(), "desktop.github.inbox.show", map[string]string{"count": "1"}))
				capture("repository-filtered", "desktop.github.inbox.clear")
				if firstRow != h.pageHit("fixture/workspace Editor loses focus").Bounds || h.shows("Restore editor tabs") || h.shows("Preview markdown") || a.pullRequests.inbox.open {
					t.Fatal("expected only Alice's issue in the repository list")
				}
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.clear"))
				pr := showFixturePullRequest(h)
				head := pr.detail.HeadSHA
				pr.detail = ptrPullRequest(fixtureMergeablePullRequest(7))
				pr.detail.HeadSHA = head
				pr.detail.Labels = []githubapi.Label{{Name: "fix"}, {Name: "needs-review"}}
				pr.detail.Body = "## Readable pull requests\n\nOpen **multiple pull requests** as editor tabs.\n\n- [x] Keep **local drafts**\n- [ ] Follow [the documentation](https://github.com/example/project/blob/main/docs/a-very-long-document-name-without-spaces.md)\n\n| View | Mode |\n| --- | --- |\n| Description | Preview |\n| Local draft | Edit with pencil |\n\n> Preview first, then edit with the pencil.\n\n```go\nfmt.Println(\"a long code line stays inside a narrow preview without hiding the edit button\")\n```"
				pr.descriptionText = newPullRequestMarkdown(pr.detail.Body)
				pr.comments = []githubapi.Comment{{Author: githubapi.User{Login: "reviewer"}, Body: "The **new workspace** is ready for review. See `workspace.go`."}}
				pr.commentTexts = []*pullRequestMarkdown{newPullRequestMarkdown(pr.comments[0].Body)}
				list := &a.pullRequests.repositoryList
				a.loadPullRequests(a.project)
				h.await("repository list alongside PR tabs", func() bool { return a.pullRequests.loaded && len(list.rows) == 3 })
				inbox := &a.pullRequests.inbox
				inbox.open = true
				inbox.apply([]githubInboxResult{
					{repo: *pr.repo, items: []githubapi.InboxItem{
						{Kind: "pullRequest", Number: 7, Author: githubapi.User{Login: "maya"}, Title: "Handle cancellation in the editor", ReviewStatus: "reReviewRequested", Viewer: "dev", RequestedReviewers: []string{"dev"}, Labels: []string{"fix"}},
						{Kind: "pullRequest", Number: 8, Author: githubapi.User{Login: "alex"}, Title: "Restore the selected file", ReviewStatus: "waitingForAuthor"},
						{Kind: "pullRequest", Number: 10, Author: githubapi.User{Login: "dana"}, Title: "Draft the release notes", ReviewStatus: "draft", Labels: []string{"review: high"}},
						{Kind: "pullRequest", Number: 11, Author: githubapi.User{Login: "erin"}, Title: "Ship the reviewed change", ReviewStatus: "reviewed"},
						{Kind: "pullRequest", Number: 12, Author: githubapi.User{Login: "reviewer-with-long-handle"}, Title: "Ready for review"},
					}},
					{repo: core.GitHubRepo{Owner: "example", Name: "tools"}, items: []githubapi.InboxItem{
						{Kind: "pullRequest", Number: 7, Author: githubapi.User{Login: "sam"}, Title: "Refresh tool settings", ReviewStatus: "updatedSinceReview"},
						{Kind: "issue", Number: 9, Author: githubapi.User{Login: "maya"}, Title: "Tabs disappear on restart", Labels: []string{"bug"}, Assignees: []string{"dev"}, Viewer: "dev"},
					}},
				})
				pr.tab = pullRequestAgentReview
				pr.history = &githubReviewRead{repo: *pr.repo, number: pr.selected, generation: pr.detailGen, head: reviewHead(pr), rows: []string{"editor.go:42 · @author: Added a cancellation test."}}
				pr.agentReview = newGitHubAgentReview(a.language())
				pr.agentReview.followUp = true
				capture("inbox-review", "desktop.github.agentReview.prompt")
				first := h.pageHit("fixture/workspace Handle cancellation in the editor").Bounds
				header := h.pageHit(i18n.Shared(a.language(), "desktop.github.inbox.read")).Bounds
				bar = h.pageHit(search).Bounds
				if bar.Y-header.Y != 36 || first.Y-bar.Y-bar.Height/2 != 18.5 {
					t.Fatalf("inbox bars: header=%+v search=%+v first=%+v", header, bar, first)
				}
				h.clickNamed(search)
				h.typeText("is:pr author:maya review-requested:@me")
				capture("inbox-search", "desktop.github.inbox.closeSearch")
				if len(inbox.visible) != 1 || first != h.pageHit("fixture/workspace Handle cancellation in the editor").Bounds {
					t.Fatalf("inline search moved rows or returned unexpected matches: %v", inbox.visible)
				}
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.clear"))
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.filters"))
				capture("inbox-popover", "desktop.github.inbox.reset")
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.author"))
				capture("inbox-authors", "desktop.github.inbox.reset")
				h.clickNamed("@maya")
				h.clickNamed(i18n.SharedFormat(a.language(), "desktop.github.inbox.show", map[string]string{"count": "2"}))
				h.clickNamed("Issues 1")
				capture("inbox-filtered", "desktop.github.inbox.clear")
				filtered := h.pageHit("example/tools Tabs disappear on restart").Bounds
				t.Logf("first=%+v filtered=%+v", first, filtered)
				if filtered.Y != first.Y || first.Width != 352 || filtered.Width != first.Width {
					t.Fatal("inbox geometry changed")
				}
				if inbox.filter.author != "maya" || !h.shows("Tabs disappear on restart") || h.shows("Refresh tool settings") {
					t.Fatal("filtered screenshot must show only Maya's issue")
				}
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.inbox.clear"))
				pr.resetReviewHistory()
				issue := showFixtureIssue(h, pr)
				issue.issue.detail.Labels = []string{"bug", "help wanted"}
				issue.replyField.SetText("Thanks! I can reproduce this on **macOS**.")
				capture("issue", "desktop.github.issue.send")
				a.closePullRequestTab(a.project, issue)
				a.selectPullRequestEditorTab(a.project, pr.id)
				inbox.close()
				pr.tab = pullRequestOverview
				capture("overview", "desktop.github.tab.overview")
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.markdown.edit"))
				typePullRequestMarkdown(t, h, i18n.Shared(a.language(), "desktop.github.reply"), "### Local review\n\nKeep **this draft** and `code`.")
				capture("reply-edit", "desktop.github.markdown.preview")
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.markdown.preview"))
				capture("reply-preview", "desktop.github.markdown.edit")
				a.confirmPullRequestMerge(pr)
				capture("merge-confirm", "desktop.github.merge.confirm")
				pr.mergeConfirm = nil
				pr.tab = pullRequestFiles
				patch := "@@ -40,4 +40,4 @@\n package workspace\n \n-func Value() int { return 1 }\n+func Value() int { return 2 }\n // A remote snapshot, independent of local files."
				pr.files = []githubapi.PullRequestFile{{Path: "src/workspace.go", Status: "modified", Additions: 1, Deletions: 1, Patch: &patch}}
				pr.filesLoaded = true
				h.redraw()
				h.await("expanded patch with line endings", func() bool { return h.shows("return 2 }") && h.shows("return 1 }") })
				capture("files", "desktop.github.tab.files")
				a.project.diffs.split = true
				h.clickNamed("src/workspace.go")
				capture("files-folded", "desktop.github.tab.files")
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.diff.open"))
				h.await("remote diff and syntax grammar", func() bool {
					return len(a.project.diffs.list) == 1 && a.project.diffs.list[0].after != nil && a.project.diffs.list[0].grammar != nil
				})
				capture("diff-split", "git.diff.split")
				h.clickNamed(i18n.Shared(a.language(), "git.diff.unified"))
				capture("diff-unified", "git.diff.unified")
				a.closeDiffTab(a.project, a.project.diffs.list[0].id)
				pr.tab = pullRequestChecks
				pr.threads[0].Body = "### Review note\n\nPlease keep **this behavior**.\n\n```go\nreturn draft\n```"
				pr.reviewRows = pullRequestReviewRows(pr.threads)
				capture("checks-reviews", "desktop.github.reviewThreads")
				pr.tab = pullRequestOverview
				secondDetail := fixtureMergeablePullRequest(8)
				secondDetail.Title = "Keep background reads cancellable"
				secondDetail.Body = "Each pull request keeps its own comments, files and check status."
				secondDetail.IsDraft = true
				second := &pullRequestTab{open: true, root: pr.root, repo: pr.repo, selected: 8, tab: pullRequestOverview,
					detail: &secondDetail, descriptionText: newPullRequestMarkdown(secondDetail.Body), mergeMethod: "squash", checksLoaded: true}
				installFixturePullRequestTab(h, second)
				capture("multiple-tabs", "desktop.github.tab.overview")
				// Native tab labels can be ellipsized, while their accessible titles
				// remain complete and each tab must have a visible hit region.
				h.tabHit(a.pullRequestEditorTitle(pr))
				h.tabHit(a.pullRequestEditorTitle(second))
				// Real Core layout reduction splits the two native editor members.
				a.dropTab(pullRequestMember(pr.id), dropTarget{kind: dropSplit, group: a.project.docs.group, edge: edgeRight})
				capture("split-tabs", "desktop.github.tab.overview")
				a.prCreate = prCreateState{open: true, repo: pr.repo, branches: []string{"main", "release"}, base: "main", head: "topic"}
				a.prCreate.title.SetText("Separate the GitHub workspace")
				a.prCreate.body.SetText("## Changes\n\n- Add a standalone tool window\n- Keep merge confirmation explicit")
				capture("create", "desktop.github.createPullRequest")
				// The create and local reply buttons have the same accessible name;
				// choose the create form's button in the sidebar.
				for _, hit := range h.driver.Snapshot().Hits {
					if hit.Label == i18n.Shared(a.language(), "desktop.github.markdown.edit") && !hit.IsLabel && hit.Bounds.X < a.layout.left {
						h.click(center(hit.Bounds))
						break
					}
				}
				capture("create-edit", "desktop.github.markdown.preview")
				h.clickNamed(i18n.Shared(a.language(), "desktop.github.markdown.preview"))
				capture("create-preview", "desktop.github.createPullRequest")
				a.prCreate.generating = true
				a.finishPullRequestDraft(a.prCreate.gen, "Generated pull request", "## AI description\n\n- Render the **generated result**\n\n> Review before creating.", nil)(a)
				capture("create-ai", "desktop.github.createPullRequest")
				// Keep the form's actions reachable in a shorter dock viewport too.
				a.layout.left = 260
				capture("create-short", "desktop.github.createPullRequest")
				a.reduceChrome(core.SetChromeOpen(itemGitHub, false))
				capture("sidebar-hidden", "desktop.github.tab.overview")
				if a.pullRequests.open || len(a.project.pullRequestTabs.list) != 2 {
					t.Fatal("hiding the sidebar must preserve both PR editor tabs")
				}
				a.openPullRequests(a.project)
				h.await("reopened sidebar with draft", func() bool { return a.pullRequests.loaded })
				capture("sidebar-reopened", "desktop.github.createPullRequest")
				if !a.prCreate.open || a.prCreate.title.Text() != "Generated pull request" || len(a.project.pullRequestTabs.list) != 2 {
					t.Fatal("reopening the sidebar lost the draft or an editor tab")
				}
			})
		}
	}
}
