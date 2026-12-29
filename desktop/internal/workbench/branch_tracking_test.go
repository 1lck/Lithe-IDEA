package workbench

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// divergeFromUpstream gives main of the repository dir an upstream origin/main in a new bare
// repository, then leaves main ahead commits ahead of it and behind commits behind it.
func divergeFromUpstream(t *testing.T, dir string, ahead, behind int) {
	t.Helper()
	origin := t.TempDir()
	gitRun(t, origin, "init", "--bare")
	gitRun(t, dir, "remote", "add", "origin", origin)
	for i := range behind {
		gitRun(t, dir, "commit", "--allow-empty", "-m", "upstream "+strconv.Itoa(i))
	}
	gitRun(t, dir, "push", "-u", "origin", "main")
	// The commits are empty, so moving the branch back leaves the index and work tree as they are.
	gitRun(t, dir, "update-ref", "refs/heads/main", "main~"+strconv.Itoa(behind))
	for i := range ahead {
		gitRun(t, dir, "commit", "--allow-empty", "-m", "local "+strconv.Itoa(i))
	}
}

// trackingTip is the tip of the title-bar branch button with incoming and outgoing commits.
func trackingTip(h *harness, incoming, outgoing int) string {
	return i18n.SharedFormat(h.app.language(), "desktop.branch.tracking", map[string]string{
		"incoming": strconv.Itoa(incoming), "outgoing": strconv.Itoa(outgoing),
	})
}

// The title-bar branch button marks the commits to pull and to push, as IDEA's does, and its tip
// counts them (#3096).
func TestTitleBarBranchShowsIncomingAndOutgoingCommits(t *testing.T) {
	dir := newTestRepository(t)
	divergeFromUpstream(t, dir, 1, 2)
	h := newHarness(t, gitKernel{core.NewClient()})
	resizeBranchTestWindow(t, h, 1440)
	h.open(dir)
	h.settleUntil("reading the branch's upstream", func() bool {
		ahead, behind := h.app.project.titleTracking()
		return ahead == 1 && behind == 2
	})

	button := h.hitLabeled(h.app.text.Title.BranchMenu)
	if err := h.driver.Move(button.X+button.Width-2, center(button).Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	var tip strings.Builder
	for _, label := range h.tooltips() {
		tip.WriteString(label.Value)
	}
	if want := trackingTip(h, 2, 1); !strings.Contains(tip.String(), want) {
		t.Fatalf("branch button tip = %q, want %q", tip.String(), want)
	}
}

// A level branch has no marks and no tip on the title-bar button.
func TestTitleBarBranchWithoutDivergenceHasNoTrackingTip(t *testing.T) {
	dir := newTestRepository(t)
	divergeFromUpstream(t, dir, 0, 0)
	h := newHarness(t, gitKernel{core.NewClient()})
	h.open(dir)
	h.settle()
	if ahead, behind := h.app.project.titleTracking(); ahead != 0 || behind != 0 {
		t.Fatalf("tracking = ↑%d ↓%d, want level", ahead, behind)
	}
	button := h.hitLabeled(h.app.text.Title.BranchMenu)
	if err := h.driver.Move(button.X+button.Width-2, center(button).Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	for _, label := range h.tooltips() {
		if strings.Contains(label.Value, trackingTip(h, 0, 0)) {
			t.Fatalf("a level branch shows the tracking tip %q", label.Value)
		}
	}
}

// Each repository of a folder holding several keeps how far its branch and upstream are apart, which
// its row in the branch popup marks; the title bar marks the repository whose branch it names.
func TestWorkspaceRepositoriesKeepTheirTracking(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	divergeFromUpstream(t, filepath.Join(parent, "alpha"), 3, 0)
	divergeFromUpstream(t, filepath.Join(parent, "beta"), 0, 4)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	alphaID, betaID := repositoryID(t, p, "alpha"), repositoryID(t, p, "beta")
	for _, c := range []struct {
		id            string
		ahead, behind int
	}{{alphaID, 3, 0}, {betaID, 0, 4}} {
		if ahead, behind := p.trackingOf(c.id); ahead != c.ahead || behind != c.behind {
			t.Fatalf("repository %s tracking = ↑%d ↓%d, want ↑%d ↓%d", c.id, ahead, behind, c.ahead, c.behind)
		}
	}
	if got := p.titleBranch(); got != "main" {
		t.Fatalf("title bar branch = %q, want main", got)
	}
	if ahead, behind := p.titleTracking(); ahead != 3 || behind != 0 {
		t.Fatalf("title tracking = ↑%d ↓%d, want alpha's ↑3 ↓0", ahead, behind)
	}
}
