package editorview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
)

func TestHighlightingAcrossLargeFold(t *testing.T) {
	for _, minimap := range []bool{false, true} {
		name := "viewport"
		if minimap {
			name = "minimap"
		}
		t.Run(name, func(t *testing.T) {
			source := "package main\nfunc hidden() {\n" + strings.Repeat("    var value = 1\n", 3500) + "}\nvar visible = 42\n"
			v := newChromeView(t, source)
			v.SetMinimap(minimap)
			v.SetSyntax(syntax.NewRegistry().Syntax("go"))
			v.SetFoldRanges([]FoldRange{{1, 3502}})
			if !v.ToggleFold(1) {
				t.Fatal("could not collapse the large function")
			}
			canvas := new(gfx.Canvas)
			area := gfx.Rect{Width: 800, Height: 300}
			paint := func() { canvas.Reset(); v.Paint(canvas, area, Look{}) }
			wait := func() {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				if err := v.hl.Wait(ctx); err != nil {
					t.Fatal(err)
				}
			}
			// Repeated frames must preserve both visible sides of the fold after the worker catches up.
			for range 2 {
				paint()
				wait()
			}
			for _, line := range []int{0, 1, 3503} {
				if tokens := v.hl.Line(nil, line); len(tokens) <= 1 {
					t.Fatalf("visible line %d stayed uncolored across a 3500-line fold: %v", line, tokens)
				}
			}
			// Inserting a line before the fold must also invalidate the disjoint visible suffix.
			v.moveTo(0, false)
			v.insert("// title\n", editOther)
			paint()
			wait()
			if tokens := v.hl.Line(nil, 3504); len(tokens) <= 1 {
				t.Fatalf("visible suffix lost colors after editing: %v", tokens)
			}
			prepare := func() {
				v.highlightRanges = v.highlightLineRanges(v.highlightRanges[:0], 0, v.rowCount()-1)
				v.hl.PrepareRanges(v.highlightRanges, nil)
			}
			prepare()
			if allocs := testing.AllocsPerRun(10, prepare); allocs != 0 {
				t.Fatalf("folded highlight preparation allocated %v times per frame", allocs)
			}
		})
	}
}
