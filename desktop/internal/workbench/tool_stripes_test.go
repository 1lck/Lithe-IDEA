package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

// Hiding the tool window bars removes both stripes and gives their width to the main
// column; showing them again puts the buttons back where they were.
func TestHideToolStripesHidesBothBarsAndReclaimsTheirWidth(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())

	snapshot := h.driver.Snapshot()
	shownWidth := float32(snapshot.Width) - 2*stripeWidth
	if got := h.app.layout.frame.width; got != shownWidth {
		t.Fatalf("main column width with stripes = %v, want %v", got, shownWidth)
	}
	_ = h.button(itemProject)
	_ = h.button(itemBuild)

	h.app.setHideToolStripes(true)
	h.redraw()

	if got := h.app.layout.frame.width; got != float32(snapshot.Width) {
		t.Fatalf("main column width without stripes = %v, want %v", got, snapshot.Width)
	}
	for _, id := range []string{itemProject, itemBuild} {
		rect := h.app.chrome.rects[h.app.chrome.index[id]]
		if rect != (gfx.Rect{}) {
			t.Fatalf("button %s is still laid out at %v while the tool stripes are hidden", id, rect)
		}
	}

	h.app.setHideToolStripes(false)
	h.redraw()

	if got := h.app.layout.frame.width; got != shownWidth {
		t.Fatalf("main column width after showing stripes = %v, want %v", got, shownWidth)
	}
	_ = h.button(itemProject)
	_ = h.button(itemBuild)
}
