package editorview

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

// foldCollapseView is a 60-line text, one "line N" per line, laid out in a 200-pixel-high area.
func foldCollapseView(t *testing.T) *View {
	t.Helper()
	var text strings.Builder
	for i := range 60 {
		fmt.Fprintf(&text, "line %d\n", i)
	}
	v := newTestView(t, text.String())
	v.Paint(new(gfx.Canvas), gfx.Rect{Width: 600, Height: 200}, Look{})
	return v
}

// topLine is the line of the first row shown.
func (v *View) topLine() int {
	line, _ := v.rowLine(int(v.scroll / v.lineH))
	return line
}

func TestCollapseFoldsTakesOnlyTheViewsRangesAndKeepsCaretsShown(t *testing.T) {
	v := foldCollapseView(t)
	v.SetFoldRanges([]FoldRange{{2, 5}, {10, 20}, {12, 14}, {30, 40}, {42, 45}})
	at := func(line int) int { return v.text.LineStart(line) + 2 }
	// The caret is on the first line of 42-45, which stays shown when it collapses; an extra
	// caret sits inside 12-14 and the selection anchor inside 30-40.
	v.SetSelection(at(35), at(42))
	v.extra = []span{{anchor: at(13), caret: at(13)}}

	if !v.CollapseFolds([]FoldRange{
		{2, 5},   // collapses
		{10, 19}, // not the view's range (10-20): left open
		{12, 14}, // would hide the extra caret
		{30, 40}, // would hide the selection anchor
		{42, 45}, // its first line holds the caret, which stays shown
		{50, 55}, // not a range of the view
	}) {
		t.Fatal("CollapseFolds collapsed nothing")
	}
	for line, want := range map[int]bool{2: true, 10: false, 12: false, 30: false, 42: true, 50: false} {
		if got := v.Folded(line); got != want {
			t.Errorf("Folded(%d) = %v, want %v", line, got, want)
		}
	}
	if anchor, caret := v.SelectionOffsets(); anchor != at(35) || caret != at(42) {
		t.Fatalf("selection moved to %d-%d", anchor, caret)
	}
	// Ranges already collapsed, or none of the view's, change nothing.
	if v.CollapseFolds([]FoldRange{{2, 5}, {42, 45}, {50, 55}}) {
		t.Fatal("collapsing collapsed ranges again reported a change")
	}
}

func TestCollapseFoldsKeepsTheFirstShownLine(t *testing.T) {
	v := foldCollapseView(t)
	v.SetFoldRanges([]FoldRange{{2, 8}, {24, 30}, {40, 50}})
	v.SetSelection(v.text.LineStart(55), v.text.LineStart(55))
	v.scroll = float32(v.lineRow(20)) * v.lineH

	// A fold above the first shown line keeps that line on top.
	if !v.CollapseFolds([]FoldRange{{2, 8}}) {
		t.Fatal("CollapseFolds collapsed nothing")
	}
	if got := v.topLine(); got != 20 {
		t.Fatalf("first shown line = %d after folding above it, want 20", got)
	}

	// A fold that hides the first shown line puts the fold's first line on top.
	v.scroll = float32(v.lineRow(26)) * v.lineH
	if !v.CollapseFolds([]FoldRange{{24, 30}, {40, 50}}) {
		t.Fatal("CollapseFolds collapsed nothing")
	}
	if got := v.topLine(); got != 24 {
		t.Fatalf("first shown line = %d after folding around it, want 24", got)
	}
	if !v.Folded(40) {
		t.Fatal("the range below the first shown line is not collapsed")
	}
}

func TestCaretLinesListEveryCaretAndAnchorOnce(t *testing.T) {
	v := foldCollapseView(t)
	at := func(line int) int { return v.text.LineStart(line) + 1 }
	v.SetSelection(at(9), at(4))
	v.extra = []span{{anchor: at(4), caret: at(30)}, {anchor: at(12), caret: at(12)}}
	if got, want := v.CaretLines(), []int{4, 9, 12, 30}; !slices.Equal(got, want) {
		t.Fatalf("CaretLines = %v, want %v", got, want)
	}
}
