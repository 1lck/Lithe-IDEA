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
		t.Fatal("the scrolled pull request detail does not show the second file")
	}
}

// showFixturePullRequest opens the pull request panel on a pull request with two checks and
// review threads on two files, the first file holding two threads and a reply.
func showFixturePullRequest(h *harness) {
	passed, head := "success", "0123456789abcdef0123456789abcdef01234567"
	line := uint64(12)
	root := uint64(1)
	pr := &h.app.pullRequests
	pr.open = true
	pr.detail = &githubapi.PullRequest{Number: 7, Title: "Fixture change", State: "OPEN", HeadRef: "topic", BaseRef: "main", HeadSHA: &head}
	pr.checksLoaded = true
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
	h.app.invalidator.Invalidate()
	h.settle()
}
