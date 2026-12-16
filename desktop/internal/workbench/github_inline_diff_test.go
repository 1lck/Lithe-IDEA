package workbench

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestPullRequestInlineDiffIndependentFolds(t *testing.T) {
	h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
	a, p := h.app, h.app.project
	pr := p.pullRequestTabs.list[0]
	first, second := "@@ -1 +1 @@\n-first old\n+first replacement", "@@ -9 +9 @@\n-second old\n+second replacement"
	pr.files = []githubapi.PullRequestFile{
		{Path: "first.txt", Status: "modified", Patch: &first},
		{Path: "second.txt", Status: "modified", Patch: &second},
		{Path: "binary.png", Status: "added"},
	}
	pr.filesLoaded, pr.tab = true, pullRequestFiles
	h.redraw()
	h.await("both remote patches", func() bool { return h.shows("first replacement") && h.shows("second replacement") })
	if !h.shows(i18n.Shared(a.language(), "desktop.github.diff.unavailable")) || len(p.diffs.list) != 0 {
		t.Fatal("expected an inline missing-patch explanation and no diff tabs")
	}
	cached := pr.inlineDiffs[0].file
	arrow := func(action, path string) string {
		return i18n.SharedFormat(a.language(), "desktop.github.inlineDiff."+action, map[string]string{"path": path})
	}
	h.clickNamed(arrow("collapse", "first.txt"))
	if h.shows("first replacement") || !h.shows("second replacement") {
		t.Fatal("arrow did not fold only the first patch")
	}
	h.clickNamed("second.txt")
	h.clickNamed(arrow("expand", "first.txt"))
	if !h.shows("first replacement") || h.shows("second replacement") {
		t.Fatal("expanding the first patch changed the second fold")
	}
	h.clickNamed("second.txt")
	if !h.shows("second replacement") || !h.shows("first replacement") || len(p.diffs.list) != 0 || pr.inlineDiffs[0].file != cached {
		t.Fatal("file names must toggle in place without reparsing or opening a tab")
	}
}

func TestPullRequestInlineDiffVirtualizesAndScrolls(t *testing.T) {
	h, _ := newPullRequestHarnessIn(t, newTestRepository(t))
	pr := h.app.project.pullRequestTabs.list[0]
	patch := "@@ -0,0 +1,502 @@\n+first visible line\n" + strings.Repeat("+"+strings.Repeat("x", 320)+"\n", 500) + "+last visible line"
	pr.files = []githubapi.PullRequestFile{{Path: "large.txt", Status: "added", Patch: &patch}}
	pr.filesLoaded, pr.tab = true, pullRequestFiles
	h.redraw()
	h.await("large patch", func() bool { return h.shows("first visible line") })
	if h.shows("last visible line") {
		t.Fatal("large patch rendered beyond its viewport")
	}
	start := h.labelBounds("first visible line")
	at := center(start)
	scroll := func(x, y float32) {
		t.Helper()
		if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaX: x, DeltaY: y, Precise: true}); err != nil {
			t.Fatal(err)
		}
		h.redraw()
	}
	scroll(30, 0)
	if moved := h.labelBounds("first visible line"); moved.Width == 0 || moved.X >= start.X {
		t.Fatal("long lines did not scroll horizontally")
	}
	scroll(-30, 0)
	scroll(0, 20000)
	if !h.shows("last visible line") || h.shows("first visible line") {
		t.Fatal("virtualized patch did not scroll to its last line")
	}
}
