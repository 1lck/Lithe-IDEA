package termview

import (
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
