package workbench

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

const longTitleBranch = "feature/verify-long-git-branch-titles-stay-readable-across-wide-and-narrow-windows-with-the-workbench-toolbar"

func branchTitleLabel(t *testing.T, h *harness) app.Label {
	t.Helper()
	for _, label := range h.driver.Snapshot().Labels {
		if label.Bounds.Y < titleBarHeight && strings.HasPrefix(label.Value, "feature/verify-long-git") {
			return label
		}
	}
	t.Fatal("the current branch name is missing from the title bar")
	return app.Label{}
}

func resizeBranchTestWindow(t *testing.T, h *harness, width int) {
	t.Helper()
	if err := h.driver.Resize(width, 720); err != nil {
		t.Fatal(err)
	}
	h.settle()
}

func TestTitleBarBranchNameFitsTheWindow(t *testing.T) {
	dir := newTestRepository(t)
	gitRun(t, dir, "switch", "-c", longTitleBranch)
	h := newHarness(t, gitKernel{core.NewClient()})
	resizeBranchTestWindow(t, h, 1440)
	h.open(dir)
	h.settle()
	if got := branchTitleLabel(t, h).Value; got != longTitleBranch {
		t.Fatalf("wide title = %q, want the full branch name", got)
	}

	resizeBranchTestWindow(t, h, minWindowWidth)
	narrow := branchTitleLabel(t, h)
	if !strings.HasSuffix(narrow.Value, "…") {
		t.Fatalf("narrow title = %q, want an ellipsis", narrow.Value)
	}
	if err := h.driver.Move(center(narrow.Bounds).X, center(narrow.Bounds).Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	var tooltip strings.Builder
	for _, label := range h.tooltips() {
		tooltip.WriteString(label.Value)
	}
	if !strings.Contains(tooltip.String(), longTitleBranch) {
		t.Fatalf("narrow title tooltip = %q, want the full branch name", tooltip.String())
	}

	branch := h.hitLabeled(h.app.text.Title.BranchMenu)
	for _, id := range h.zoneItems(zoneTitle) {
		control := h.button(id)
		if control.X < branch.Right() || control.Right() > minWindowWidth {
			t.Errorf("title control %s at %+v does not fit after the branch at %+v", id, control, branch)
		}
	}
	h.click(center(branch))
	h.popupHit(h.app.text.Branch.Search)

	resizeBranchTestWindow(t, h, 1440)
	if got := branchTitleLabel(t, h).Value; got != longTitleBranch {
		t.Fatalf("restored title = %q, want the full branch name", got)
	}
}

// branchPopupEdge finds the right padding of the popover just outside the search field.
func branchPopupEdge(search gfx.Rect) gfx.Point {
	return gfx.Point{X: search.Right() + 8, Y: center(search).Y}
}

func TestBranchPopupResizesAndKeepsSearchFocus(t *testing.T) {
	const other = "feature/branch-resize-search-result"
	dir := newTestRepository(t)
	gitRun(t, dir, "branch", other)
	h := newHarness(t, gitKernel{core.NewClient()})
	resizeBranchTestWindow(t, h, 1200)
	h.openBranches(dir)
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}

	search := h.app.text.Branch.Search
	initial := h.popupHit(search)
	// The search field fills the content area. The padding and border separate its
	// right edge from the visible edge of the popup.
	borderInset := h.app.theme.Metrics.PadSurface + 1
	border := initial.Right() + borderInset
	y := center(initial).Y
	for _, target := range []struct {
		label  string
		point  gfx.Point
		resize bool
	}{
		{"search field", gfx.Point{X: initial.Right() - 3, Y: y}, false},
		{"inside the border", gfx.Point{X: border - 10, Y: y}, true},
		{"on the border", gfx.Point{X: border, Y: y}, true},
		{"just outside the border", gfx.Point{X: border + 4, Y: y}, true},
		{"near the top of the right border", gfx.Point{X: border, Y: initial.Y - borderInset + 4}, true},
		{"away from the border", gfx.Point{X: border + 20, Y: y}, false},
	} {
		if err := h.driver.Move(target.point.X, target.point.Y); err != nil {
			t.Fatal(err)
		}
		if got := h.driver.Snapshot().Cursor; (got == app.CursorResizeHorizontal) != target.resize {
			t.Errorf("resize cursor at %s = %v, want resize: %v", target.label, got, target.resize)
		}
	}
	if t.Failed() {
		return
	}
	edge := gfx.Point{X: border + 4, Y: y}
	focus := h.driver.Snapshot().Focused
	if focus.IsZero() {
		t.Fatal("the branch search is not focused")
	}
	if err := h.driver.Press(edge.X, edge.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(edge.X+75, edge.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := h.popupHit(search).Width; got != initial.Width+75 {
		t.Fatalf("search width during drag = %g, want %g", got, initial.Width+75)
	}
	if err := h.driver.Move(edge.X+150, edge.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Release(edge.X+150, edge.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := h.popupHit(search).Width; got != initial.Width+150 {
		t.Fatalf("search width after drag = %g, want %g", got, initial.Width+150)
	}
	if got := h.driver.Snapshot().Focused; got != focus {
		t.Fatalf("drag moved search focus from %v to %v", focus, got)
	}

	resizeBranchTestWindow(t, h, 420)
	if narrow := h.popupHit(search); narrow.Width >= initial.Width+150 || narrow.Right() > 420 {
		t.Fatalf("search does not fit the narrower viewport: %+v", narrow)
	}
	resizeBranchTestWindow(t, h, 1200)
	if got := h.popupHit(search).Width; got != initial.Width+150 {
		t.Fatalf("restored search width = %g, want %g", got, initial.Width+150)
	}

	if err := h.driver.Type("resize-search-result"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.click(center(h.branchRow(other)))
	h.popupHit(h.app.text.Branch.Checkout)
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.app.branch.open || h.app.branch.menu != "" {
		t.Fatal("Escape should dismiss the row menu first")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.branch.open {
		t.Fatal("the next Escape should dismiss the branch popup")
	}
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	field := h.popupHit(search)
	if field.Width != initial.Width+150 {
		t.Fatalf("reopened search width = %g, want %g", field.Width, initial.Width+150)
	}
	h.click(gfx.Point{X: field.Right() + borderInset + 20, Y: center(field).Y})
	if h.app.branch.open {
		t.Fatal("clicking away from the resize area should close the popup")
	}
}

func TestWorkspaceBranchPopupResizesBeforeOpeningRepositoryPanel(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	resizeBranchTestWindow(t, h, 1200)
	parent := newWorkspaceFolder(t, "alpha", "beta")
	gitRun(t, filepath.Join(parent, "beta"), "branch", "topic")
	h.openWorkspaceFolder(parent)
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	search := h.app.text.Branch.Search
	initial := h.popupHit(search)
	inset := float32(360) - initial.Width
	edge := branchPopupEdge(initial)
	h.drag(edge, gfx.Point{X: edge.X + 1200, Y: edge.Y})
	h.settle()
	wide := h.popupHit(search)
	if wide.X != initial.X || wide.Right() != 1200-popoverResizeMargin-inset/2 {
		t.Fatalf("search at maximum width does not fit the window: %+v", wide)
	}
	edge = branchPopupEdge(wide)
	h.drag(edge, gfx.Point{X: edge.X - 1200, Y: edge.Y})
	h.settle()
	if got := h.popupHit(search).Width; got != 280-inset {
		t.Fatalf("search at minimum width = %g, want %g", got, 280-inset)
	}
	h.click(center(h.popupHit(i18n.SharedFormat(h.app.language(), "desktop.branch.repositoryPanel", map[string]string{"repository": "beta", "branch": "main"}))))
	h.branchRow("topic")
}

func TestBranchPopupGripFollowsPointerAtViewportEdge(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	resizeBranchTestWindow(t, h, 1600)
	h.openBranches(newTestRepository(t))
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	search := h.app.text.Branch.Search
	edge := branchPopupEdge(h.popupHit(search))
	h.drag(edge, gfx.Point{X: 1592, Y: edge.Y})
	resizeBranchTestWindow(t, h, 1200)
	before := h.popupHit(search)
	if before.Right() < 1160 {
		t.Fatalf("the setup must place the popup against the right margin, got %+v", before)
	}
	edge = branchPopupEdge(before)
	if err := h.driver.Press(edge.X, edge.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(edge.X-80, edge.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	during := h.popupHit(search)
	if err := h.driver.Release(edge.X-80, edge.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if during.X != before.X || during.Right() != before.Right()-80 {
		t.Fatalf("search bounds during 80-point left drag = %+v, before = %+v", during, before)
	}
	if after := h.popupHit(search); after != during {
		t.Fatalf("releasing moved the resized popup: during %+v, after %+v", during, after)
	}
}

func TestBranchPopupGripSupportsKeyboardResize(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	resizeBranchTestWindow(t, h, 1200)
	h.openBranches(newTestRepository(t))
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	search := h.app.text.Branch.Search
	before := h.popupHit(search)
	focusBranchPopupGrip(t, h)
	h.key(gfx.KeyRight)
	if got := h.popupHit(search); got.X != before.X || got.Width != before.Width+16 {
		t.Fatalf("Right arrow: search bounds = %+v, before = %+v", got, before)
	}
	h.key(gfx.KeyLeft)
	if got := h.popupHit(search); got != before {
		t.Fatalf("Left arrow: search bounds = %+v, want %+v", got, before)
	}
	h.key(gfx.KeyEnd)
	wide := h.popupHit(search)
	inset := branchPopupWidth - before.Width
	if wide.X != before.X || wide.Right() != 1200-popoverResizeMargin-inset/2 {
		t.Fatalf("End: popup should reach the right margin, got %+v", wide)
	}
	h.key(gfx.KeyHome)
	if got := h.popupHit(search); got.X != before.X || got.Width != branchPopupMinWidth-inset {
		t.Fatalf("Home: popup should reach the minimum width, got %+v", got)
	}
	h.key(gfx.KeyEscape)
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	if err := h.driver.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if got := h.popupHit(search).Width; got != branchPopupMinWidth-inset {
		t.Fatalf("reopened search width = %g, want %g", got, branchPopupMinWidth-inset)
	}
}

func focusBranchPopupGrip(t *testing.T, h *harness) {
	t.Helper()
	var grip gfx.ID
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleSeparator && hit.Label == h.app.text.Panel.Resize {
			grip = hit.ID
			break
		}
	}
	for i := 0; i < 32 && h.driver.Snapshot().Focused != grip; i++ {
		h.key(gfx.KeyTab)
	}
	if grip.IsZero() || h.driver.Snapshot().Focused != grip {
		t.Fatal("Tab did not reach the resize separator")
	}
}

func TestBranchPopupDragEdgeCases(t *testing.T) {
	t.Run("narrow viewport below minimum width", func(t *testing.T) {
		var d popoverResize
		chosen := float32(360)
		viewport := gfx.Rect{X: 0, Y: 0, Width: 220, Height: 400}
		d.left = popoverResizeMargin
		width, _ := d.layout(viewport, &chosen, branchPopupWidth, branchPopupMinWidth)
		want := float32(220 - 2*popoverResizeMargin)
		if width != want {
			t.Fatalf("narrow layout width = %g, want %g", width, want)
		}
		for _, k := range []gfx.Key{gfx.KeyLeft, gfx.KeyRight, gfx.KeyHome, gfx.KeyEnd} {
			d.key(gfx.KeyEvent{Key: k})
		}
		if chosen != 360 {
			t.Fatalf("narrow keyboard resize clobbered chosenWidth = %g, want 360", chosen)
		}
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, ScreenX: 200})
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Captured: true, ScreenX: 150})
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerUp, Button: gfx.PointerButtonPrimary, ScreenX: 150})
		if chosen != 360 || d.active {
			t.Fatalf("narrow drag left chosen=%g active=%v, want 360 false", chosen, d.active)
		}
	})

	t.Run("lost capture finishes drag cleanly and nil chosenWidth does not panic", func(t *testing.T) {
		var d popoverResize
		chosen := float32(360)
		viewport := gfx.Rect{X: 0, Y: 0, Width: 1200, Height: 720}
		d.left = 100
		d.layout(viewport, &chosen, branchPopupWidth, branchPopupMinWidth)
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, ScreenX: 460})
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Captured: true, ScreenX: 520})
		if !d.active || d.live != 420 {
			t.Fatalf("drag did not become active at 420: active=%v live=%g", d.active, d.live)
		}
		// Capture lost without PointerUp/PointerExit: next uncaptured move must finish the drag
		// so keyboard resizing is not locked out.
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Captured: false, ScreenX: 520})
		if d.active || chosen != 420 {
			t.Fatalf("uncaptured move left active=%v chosen=%g, want false 420", d.active, chosen)
		}
		d.layout(viewport, &chosen, branchPopupWidth, branchPopupMinWidth)
		if res := d.key(gfx.KeyEvent{Key: gfx.KeyRight}); !res.Handled || chosen != 436 {
			t.Fatalf("keyboard resize after lost capture: handled=%v chosen=%g, want true 436", res.Handled, chosen)
		}

		// Direct events with nil chosenWidth must not panic.
		d.chosenWidth = nil
		d.key(gfx.KeyEvent{Key: gfx.KeyLeft})
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, ScreenX: 460})
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Captured: true, ScreenX: 500})
		d.pointer(gfx.PointerEvent{Kind: gfx.PointerUp, Button: gfx.PointerButtonPrimary, ScreenX: 500})
	})
}
