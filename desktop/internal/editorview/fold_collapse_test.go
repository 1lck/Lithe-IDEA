package editorview

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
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

func TestCaretQueriesSafeOnFoldedLine(t *testing.T) {
	v := foldCollapseView(t)
	v.SetFoldRanges([]FoldRange{{5, 12}})
	if !v.ToggleFold(5) {
		t.Fatal("ToggleFold(5) failed")
	}
	// Place the caret inside the collapsed range without painting yet, as a
	// jump or navigation call does before the next frame's revealHiddenCaret.
	if !v.GoToLine(8) {
		t.Fatal("GoToLine(8) failed")
	}
	if _, _, ok := v.caretPoint(); ok {
		t.Fatal("caretPoint reported visible on a folded line")
	}
	if _, ok := v.CaretRect(); ok {
		t.Fatal("CaretRect reported visible on a folded line")
	}
	if _, ok := v.SelectionBounds(); ok {
		t.Fatal("SelectionBounds reported visible on a folded line")
	}
	if got := v.verticalTarget(v.lineRow(14)); got < 0 || got > v.text.Len() {
		t.Fatalf("verticalTarget returned out-of-range offset %d", got)
	}
	if got := v.columnOnRow(7, 0, 2); got != 0 {
		t.Fatalf("columnOnRow on hidden line = %d, want 0", got)
	}
	v.preedit = app.TextState{Composing: true, Value: "ab"}
	if row, at, cells := v.compositionRoom(); row != 0 || at != 0 || cells != 0 {
		t.Fatalf("compositionRoom on hidden line = (%d, %d, %d), want (0, 0, 0)", row, at, cells)
	}
	v.preedit = app.TextState{}
	input := v.TextInput(app.TextInputContext{ID: v.cfg.HitID})
	if input == nil {
		t.Fatal("TextInput returned nil on a folded line")
	}
	if input.Bounds != (gfx.Rect{}) {
		t.Fatalf("TextInput.Bounds on folded line = %v, want empty", input.Bounds)
	}

	// Selection with a visible caret and a hidden anchor also returns false without panicking.
	v.anchor, v.caret = v.text.LineStart(7), v.text.LineStart(14)
	if _, ok := v.SelectionBounds(); ok {
		t.Fatal("SelectionBounds reported visible with a hidden anchor")
	}

	// A hidden extra caret must not panic when extra carets paint.
	v.GoToLine(2)
	v.extra = []span{{anchor: v.text.LineStart(7), caret: v.text.LineStart(7)}}
	v.paintExtraCarets(new(gfx.Canvas), Look{}, 0, v.text.LineCount()-1)
	v.extra = nil

	// Painting after moving the primary caret onto the folded line unfolds it
	// and restores a valid CaretRect.
	v.GoToLine(8)
	v.Paint(new(gfx.Canvas), gfx.Rect{Width: 600, Height: 200}, Look{})
	if v.Folded(5) {
		t.Fatal("range 5-12 remained folded after painting a caret inside it")
	}
	rect, ok := v.CaretRect()
	if !ok || rect.Width <= 0 || rect.Height <= 0 {
		t.Fatalf("CaretRect after reveal = (%+v, %v), want positive rect", rect, ok)
	}
	if line := v.text.LineOf(v.caret); line != 7 {
		t.Fatalf("caret line after reveal = %d, want 7", line)
	}
}

func TestSetFoldRangesKeepsExpandedCaretShown(t *testing.T) {
	v := foldCollapseView(t)
	v.SetFoldRanges([]FoldRange{{5, 10}})
	if !v.ToggleFold(5) {
		t.Fatal("ToggleFold(5) failed")
	}
	v.GoToLine(13)
	v.Paint(new(gfx.Canvas), gfx.Rect{Width: 600, Height: 200}, Look{})
	if !v.Folded(5) {
		t.Fatal("range 5-10 should remain folded while caret is on line 12")
	}

	// Expanding the kept collapsed range over the visible caret moves it to
	// the outermost fold header line so it stays shown.
	v.SetFoldRanges([]FoldRange{{5, 15}})
	if got, want := v.caret, v.text.LineEnd(5); got != want {
		t.Fatalf("caret after SetFoldRanges expansion = %d, want header end %d", got, want)
	}
	if _, ok := v.CaretRect(); !ok {
		t.Fatal("CaretRect should remain valid after SetFoldRanges expansion")
	}

	// When a jump to a hidden line is pending reveal, SetFoldRanges must not
	// pull the caret back to the fold header before Paint unfolds it.
	v.GoToLine(13)
	v.SetFoldRanges([]FoldRange{{5, 16}})
	if got := v.text.LineOf(v.caret); got != 12 {
		t.Fatalf("pending reveal caret moved to line %d, want 12", got)
	}
	if _, ok := v.CaretRect(); ok {
		t.Fatal("CaretRect should report false while pending reveal line is hidden")
	}
	v.Paint(new(gfx.Canvas), gfx.Rect{Width: 600, Height: 200}, Look{})
	if v.Folded(5) {
		t.Fatal("range 5-16 remained folded after Paint revealed line 12")
	}
	if _, ok := v.CaretRect(); !ok {
		t.Fatal("CaretRect should be valid after Paint unfolds the pending reveal line")
	}
}
