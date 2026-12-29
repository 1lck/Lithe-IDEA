package editorview

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
)

// When the highlighter colors lines anew, the minimap makes the bars of those lines only, and
// what it shows then is what a fresh build shows: the new colors where they are, and the bars
// of the other rows as they were.
func TestMinimapRecolorsOnlyTheLinesTheHighlighterReports(t *testing.T) {
	v := newChromeView(t, numberedLines(3000))
	area := gfx.Rect{Width: 800, Height: 400}
	legend := syntax.NewSemanticLegend([]string{"class", "keyword", "comment"}, nil)
	order := func(a, b minimapMark) int {
		if a.row != b.row {
			return int(a.row - b.row)
		}
		return int(a.col - b.col)
	}
	sorted := func() []minimapMark {
		marks := slices.Clone(v.mm.marks)
		slices.SortFunc(marks, order)
		return marks
	}
	paintIn(v, area)
	_, first, last, _ := v.minimapRange()
	if last-first < 40 {
		t.Fatalf("the minimap shows rows %d-%d", first, last)
	}
	// Tokens on lines the minimap shows, on lines it does not, and both at once; then none.
	steps := [][]syntax.SemanticToken{
		{{Line: uint32(first + 3), StartChar: 0, Length: 4, Type: 1}, {Line: uint32(first + 9), StartChar: 2, Length: 3, Type: 2}},
		{{Line: 2500, StartChar: 0, Length: 4, Type: 0}},
		{{Line: uint32(first), StartChar: 0, Length: 2, Type: 2}, {Line: uint32(last), StartChar: 1, Length: 3, Type: 1}, {Line: 2999, StartChar: 0, Length: 1, Type: 0}},
		nil,
	}
	// A bar put in by hand, of a row the minimap shows: making the bars of its row drops it.
	probe := minimapMark{row: int32(first + 20), col: 90, cells: 1}
	for i, tokens := range steps {
		before := sorted()
		if !v.SetSemantic(v.text, legend, tokens) {
			t.Fatalf("step %d: the tokens were not taken", i)
		}
		// A language server's tokens are reported for the whole text. The highlighter's worker
		// reports the lines it colored, which is what is told here: the lines of the tokens of
		// this step, and of the step before, whose tokens are gone.
		v.hlLines.take()
		for _, token := range slices.Concat(tokens, steps[max(i-1, 0)]) {
			v.hlLines.add(int(token.Line), int(token.Line))
		}
		v.mm.marks = append(v.mm.marks, probe)
		paintIn(v, area)
		// Step 0 reports lines before the probe's. The later steps report lines on both sides
		// of it, and what is kept of the reports is the one range that holds them all.
		if kept := slices.Contains(v.mm.marks, probe); kept != (i == 0) {
			t.Fatalf("step %d: the bar of the row the highlighter did not report was kept: %t", i, kept)
		}
		v.mm.marks = slices.DeleteFunc(v.mm.marks, func(m minimapMark) bool { return m == probe })
		got := sorted()
		v.mm.key = minimapKey{}
		paintIn(v, area)
		if want := sorted(); !slices.Equal(got, want) {
			t.Fatalf("step %d: the recolored bars (%d) differ from a fresh build (%d)", i, len(got), len(want))
		}
		if slices.Equal(got, before) {
			t.Fatalf("step %d: the tokens changed no bar", i)
		}
	}
}
