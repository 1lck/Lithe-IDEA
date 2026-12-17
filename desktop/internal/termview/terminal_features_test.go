package termview

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/term"
	"github.com/vivaui/viva/gfx"
)

func TestFindWithOptions(t *testing.T) {
	view, shell := newOutputView(t, 40, 6)
	output(view, shell, "Alpha alpha ALPHA\r\n")
	if count, _, valid := view.FindWith("alpha", term.SearchOptions{}); count != 3 || !valid {
		t.Fatalf("case-insensitive find = %d, valid=%v; want 3, true", count, valid)
	}
	if count, _, _ := view.FindWith("alpha", term.SearchOptions{MatchCase: true}); count != 1 {
		t.Fatalf("case-sensitive find = %d, want 1", count)
	}
	if count, _, _ := view.FindWith("al.ha", term.SearchOptions{Regexp: true, MatchCase: true}); count != 1 {
		t.Fatalf("regexp find = %d, want 1", count)
	}
	if count, current, valid := view.FindWith("(", term.SearchOptions{Regexp: true}); count != 0 || current != -1 || valid {
		t.Fatalf("invalid regex = %d/%d valid=%v; want 0/-1, false", count, current, valid)
	}
	if count, _, _ := view.FindWith("alpha", term.SearchOptions{WholeWord: true}); count != 3 {
		t.Fatalf("whole-word find = %d, want 3", count)
	}
}

func TestSelectionHighlightsMatchingText(t *testing.T) {
	view, shell := newOutputView(t, 40, 6)
	output(view, shell, "needle one\r\nneedle two\r\n")
	view.selection.selectRange(
		view.screen.PointAt(term.Position{Row: 0, Column: 0}),
		view.screen.PointAt(term.Position{Row: 0, Column: 5}),
	)
	matches := view.selectionMatches()
	if len(matches) != 2 {
		t.Fatalf("selection matches = %d, want 2", len(matches))
	}
}

func TestWordWrapOffLaysLongLineSideBySideAndScrollsHorizontally(t *testing.T) {
	rig := newFontRig(t)
	rig.view.SetOptions(Options{WordWrapOff: true})
	output(rig.view, &rig.shell.fakeShell, strings.Repeat("a", 120))
	rig.paint()
	fragments := rig.view.unwrapped.fragments
	if len(fragments) < 2 {
		t.Fatalf("fragments = %d, want at least 2 for a 120-column line", len(fragments))
	}
	if fragments[1].y != fragments[0].y || fragments[1].x <= fragments[0].x {
		t.Fatalf("wrapped rows were not placed side by side: %+v", fragments[:2])
	}
	if rig.view.unwrapped.limit <= 0 {
		t.Fatal("a line wider than the grid has no horizontal scroll range")
	}
	before := rig.view.unwrapped.offset
	rig.view.Scroll(gfx.ScrollEvent{
		Target: rig.view.cfg.HitID, DeltaX: -rig.view.cellW * 3, Precise: true,
	})
	if rig.view.unwrapped.offset >= before {
		t.Fatalf("horizontal scroll offset = %d, want < %d", rig.view.unwrapped.offset, before)
	}
	rig.view.SetOptions(Options{})
	rig.paint()
	if rig.view.unwrapped.limit != 0 || rig.view.unwrapped.offset != 0 {
		t.Fatalf("word wrap on left horizontal state: limit=%d offset=%d", rig.view.unwrapped.limit, rig.view.unwrapped.offset)
	}
}

func TestHorizontalScrollbarDragChangesOffset(t *testing.T) {
	rig := newFontRig(t)
	rig.view.cfg.HBarID = gfx.Item(99)
	rig.view.SetOptions(Options{WordWrapOff: true})
	output(rig.view, &rig.shell.fakeShell, strings.Repeat("a", 160))
	rig.paint()
	area, ok := rig.view.horizontalBarArea()
	if !ok {
		t.Fatal("a wide unwrapped line has no horizontal scrollbar")
	}
	rig.view.unwrapped.offset = 0
	geometry := rig.view.horizontalScrollArea(nil, area).Geometry()
	thumb := geometry.HorizontalThumb
	y := thumb.Y + thumb.Height/2
	x := thumb.X + thumb.Width/2
	rig.view.Pointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, Target: rig.view.cfg.HBarID, X: x, Y: y})
	rig.view.Pointer(gfx.PointerEvent{Kind: gfx.PointerMove, Button: gfx.PointerButtonPrimary, Captured: true, Target: rig.view.cfg.HBarID, X: x + thumb.Width/2, Y: y})
	if rig.view.unwrapped.offset <= 0 {
		t.Fatalf("horizontal scrollbar drag left offset %d", rig.view.unwrapped.offset)
	}
	rig.view.Pointer(gfx.PointerEvent{Kind: gfx.PointerUp, Button: gfx.PointerButtonPrimary, Captured: true, Target: rig.view.cfg.HBarID, X: x + thumb.Width/2, Y: y})
	if rig.view.hbar.dragging {
		t.Fatal("horizontal scrollbar drag did not end")
	}
}

func TestLinkHoverMarksAndClears(t *testing.T) {
	rig := newFontRig(t)
	var opened string
	rig.view.cfg.OpenLink = func(target string) { opened = target }
	output(rig.view, &rig.shell.fakeShell, "\x1b]8;;https://example.test\aCLICK\x1b]8;;\a")
	rig.paint()
	if changed := rig.view.updateLinkHover(gfx.PointerEvent{Kind: gfx.PointerMove}, term.Position{Row: 0, Column: 1}); !changed {
		t.Fatal("hover over link reported no change")
	}
	if rig.view.hoverCursor() != gfx.PointerCursorHand {
		t.Fatal("hover over link did not show the hand cursor")
	}
	if opened != "" {
		t.Fatal("hovering opened the link")
	}
	if !rig.view.updateLinkHover(gfx.PointerEvent{Kind: gfx.PointerExit}, term.Position{Row: 0, Column: 1}) {
		t.Fatal("leaving the link reported no change")
	}
	if rig.view.hoverCursor() == gfx.PointerCursorHand {
		t.Fatal("pointer stayed a hand after leaving the link")
	}
}
