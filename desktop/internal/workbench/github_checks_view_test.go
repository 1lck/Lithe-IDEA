package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/vivaui/viva/gfx"
)

// A pull request's checks, the files it was reviewed on and each file's threads are declared in
// one column of the detail. Numbering each of those lists from zero named the first check, the
// first file and that file's first thread alike, and stopped the window as soon as the pull
// request had a review thread.
func TestPullRequestDetailShowsChecksFilesAndThreadsTogether(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	h.app.openProject(t.TempDir())
	h.settle()

	showFixturePullRequest(h)

	for _, want := range []string{"fixture-build", "fixture-lint", "first.go"} {
		if !h.shows(want) {
			t.Fatalf("the pull request detail does not show %q", want)
		}
	}
	// The last file is below the detail's fold.
	at := center(h.labelBounds("first.go"))
	if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: 2000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.shows("second.go") {
		first, last := h.app.project.pullRequestTabs.list[0].reviewsList.Visible()
		t.Fatalf("the scrolled pull request detail does not show the second file: at=%v visible=%d..%d", at, first, last)
	}
}

// showFixturePullRequest opens the pull request panel on a pull request with two checks and
// review threads on two files, the first file holding two threads and a reply.
func showFixturePullRequest(h *harness) *pullRequestTab {
	passed, head := "success", "0123456789abcdef0123456789abcdef01234567"
	line := uint64(12)
	root := uint64(1)
	p := h.app.project
	pr := &pullRequestTab{open: true, root: p.git.repositoryRoot(p.root), tab: pullRequestChecks,
		repo: &core.GitHubRepo{Owner: "fixture", Name: "workspace"}, selected: 7, mergeMethod: "squash"}
	pr.detail = &githubapi.PullRequest{Number: 7, Title: "Fixture change", State: "OPEN", HeadRef: "topic", BaseRef: "main", HeadSHA: &head}
	h.app.pullRequests = pullRequestState{open: true, owner: p, root: pr.root, repo: pr.repo, loaded: true, filter: "open", selected: 7, items: []githubapi.PullRequest{*pr.detail}}
	installFixturePullRequestTab(h, pr)
	pr.checksLoaded = true
	pr.checkCancel = func() {} // Synthetic checks are already loaded; no network polling.
	pr.checks = []githubapi.CheckRun{
		{Name: "fixture-build", Status: "completed", Conclusion: &passed},
		{Name: "fixture-lint", Status: "in_progress"},
	}
	pr.threads = []githubapi.ReviewComment{
		{ID: root, Path: "first.go", Line: &line, Body: "first thread", Author: githubapi.User{Login: "reviewer-one"}},
		{ID: 2, Path: "first.go", Body: "reply", Author: githubapi.User{Login: "reviewer-two"}, InReplyTo: &root},
		{ID: 3, Path: "first.go", Body: "second thread", Author: githubapi.User{Login: "reviewer-two"}},
		{ID: 4, Path: "second.go", Body: "third thread", Author: githubapi.User{Login: "reviewer-one"}},
	}
	pr.reviewRows = pullRequestReviewRows(pr.threads)
	h.app.layout.bottom = 600
	h.app.reduceChrome(core.SetChromeOpen(itemGitHub, true))
	h.app.invalidator.Invalidate()
	h.settle()
	return pr
}
