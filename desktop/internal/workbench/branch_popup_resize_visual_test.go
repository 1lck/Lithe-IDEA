//go:build vivahead && lithevisual

package workbench

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestVisualBranchTitleAndPopupWidth(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, look.theme, look.language, "branch-width")
			dir := newTestRepository(t)
			gitRun(t, dir, "switch", "-c", longTitleBranch)
			gitRun(t, dir, "branch", "feature/read-a-long-git-reference-directly-from-the-open-branch-list")

			resizeBranchTestWindow(t, h, 1440)
			h.open(dir)
			h.settle()
			shot("title-wide")
			resizeBranchTestWindow(t, h, minWindowWidth)
			shot("title-narrow")
			hoverForTip(t, h, session, center(branchTitleLabel(t, h).Bounds))
			shot("title-hover")

			resizeBranchTestWindow(t, h, 1440)
			h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
			if err := session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			shot("popup-before-drag")
			edge := branchPopupEdge(h.popupHit(h.app.text.Branch.Search))
			h.drag(edge, gfx.Point{X: edge.X + 150, Y: edge.Y})
			h.settle()
			shot("popup-after-drag")

			edge = branchPopupEdge(h.popupHit(h.app.text.Branch.Search))
			h.drag(edge, gfx.Point{X: 1432, Y: edge.Y})
			resizeBranchTestWindow(t, h, 1100)
			shot("popup-clamped")
			edge = branchPopupEdge(h.popupHit(h.app.text.Branch.Search))
			if err := h.driver.Press(edge.X, edge.Y, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Move(edge.X-80, edge.Y); err != nil {
				t.Fatal(err)
			}
			h.settle()
			shot("popup-clamped-drag-left")
			if err := h.driver.Release(edge.X-80, edge.Y, gfx.PointerButtonPrimary); err != nil {
				t.Fatal(err)
			}

			focusBranchPopupGrip(t, h)
			h.key(gfx.KeyLeft)
			shot("popup-keyboard-resize")
		})
	}
}
