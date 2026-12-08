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
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 800
					var err error
					session, err = headless.Open(config, nil, headless.Options{Scale: 1})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(t.TempDir())
				pr := showFixturePullRequest(h)
				a := h.app
				a.github.mu.Lock()
				a.github.client, a.github.token = &pullRequestClientStub{}, "fixture-token"
				a.github.mu.Unlock()
				head := pr.detail.HeadSHA
				pr.detail = ptrPullRequest(fixtureMergeablePullRequest(7))
				pr.detail.HeadSHA = head
				pr.detail.Body = "Open multiple pull requests as editor tabs.\n\nThis change separates pull requests from the Git log and preserves the selected repository."
				pr.descriptionText = newPullRequestText(pr.detail.Body)
				pr.comments = []githubapi.Comment{{Author: githubapi.User{Login: "reviewer"}, Body: "The new workspace is ready for review."}}
				pr.commentTexts = []pullRequestText{newPullRequestText(pr.comments[0].Body)}
				a.pullRequests.items = []githubapi.PullRequest{*pr.detail, {Number: 8, Title: "Keep background reads cancellable", Author: githubapi.User{Login: "contributor"}, IsDraft: true}}
				capture := func(scene, key string) {
					t.Helper()
					a.invalidator.Invalidate()
					h.settleChain()
					if !h.shows(i18n.Shared(a.language(), key)) {
						t.Fatalf("%s did not paint its expected localized content", scene)
					}
					if err := session.Screenshot(filepath.Join(out, "github-"+scene+"-"+theme+"-"+language+".png")); err != nil {
						t.Fatal(err)
					}
				}
				pr.tab = pullRequestOverview
				capture("overview", "desktop.github.tab.overview")
				a.confirmPullRequestMerge(pr)
				capture("merge-confirm", "desktop.github.merge.confirm")
				pr.mergeConfirm = nil
				pr.tab = pullRequestFiles
				patch := "@@ -1,2 +1,2 @@\n-package old\n+package workspace"
				pr.files = []githubapi.PullRequestFile{{Path: "src/workspace.go", Additions: 1, Deletions: 1, Patch: &patch}}
				pr.fileTexts, pr.filesLoaded = []pullRequestText{newPullRequestText(patch)}, true
				capture("files", "desktop.github.tab.files")
				pr.tab = pullRequestChecks
				capture("checks-reviews", "desktop.github.reviewThreads")
				pr.tab = pullRequestOverview
				secondDetail := fixtureMergeablePullRequest(8)
				secondDetail.Title = "Keep background reads cancellable"
				secondDetail.Body = "Each pull request keeps its own comments, files and check status."
				secondDetail.IsDraft = true
				second := &pullRequestTab{open: true, root: pr.root, repo: pr.repo, selected: 8, tab: pullRequestOverview,
					detail: &secondDetail, descriptionText: newPullRequestText(secondDetail.Body), mergeMethod: "squash", checksLoaded: true}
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
				// Keep the form's actions reachable in a shorter dock viewport too.
				a.layout.left = 260
				capture("create-short", "desktop.github.createPullRequest")
				a.reduceChrome(core.SetChromeOpen(itemGitHub, false))
				capture("sidebar-hidden", "desktop.github.tab.overview")
				if a.pullRequests.open || len(a.project.pullRequestTabs.list) != 2 {
					t.Fatal("hiding the sidebar must preserve both PR editor tabs")
				}
			})
		}
	}
}
