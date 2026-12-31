package editorview

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestFoldSelectionEndpoints(t *testing.T) {
	v := newTestView(t, strings.Repeat("a中\n", 18))
	at := v.text.LineStart
	folds := []FoldRange{{0, 2}, {4, 6}, {8, 10}, {12, 14}, {16, 18}}
	v.SetFoldRanges(folds)
	// Cross the first fold, end exactly on the last newline of the second,
	// start on the third's first hidden byte, and finish on the final empty line.
	v.setSpans([]span{{0, 0}, {at(3), at(0) + 1}, {at(7), at(7) - 1}, {at(9), at(11)}, {at(15), at(15)}, {at(18), at(18)}}, 0)
	if !v.CollapseFolds(folds) || !v.Folded(0) || !v.Folded(12) || len(v.fold.collapsed) != 2 {
		t.Fatalf("collapsed %v, want only the first and fourth ranges", v.fold.collapsed)
	}
}

func TestFoldViewportActionsAndSpans(t *testing.T) {
	v := newTestView(t, strings.Repeat("x\n", 1024))
	v.SetFoldRanges([]FoldRange{{1, 500}, {3, 404}, {500, 800}, {802, 1024}})
	v.FoldAll()
	icons := []LineIcon{
		{Line: 801, Slot: 1, Icon: testDocRenderIcon},
		{Line: 2, Icon: testFoldExpandedIcon},
		{Line: 801, Slot: 1, Icon: testFoldCollapsedIcon},
		{Line: 801, Slot: 0, Icon: testFoldExpandedIcon},
		{Line: 1, Slot: -1, Icon: testDocRenderIcon},
		{Line: 800, Slot: 2},
	}
	v.SetLineIcons(icons)
	if icons[0].Line != 801 || icons[1].Line != 2 {
		t.Fatal("sorted caller's icons")
	}
	clear(icons)
	got := v.gutter.icons
	if len(got) != 3 || got[2].Line != 801 || got[2].Slot != 1 || got[2].Icon.ViewBox != testDocRenderIcon.ViewBox || v.gutter.slots != 2 {
		t.Fatalf("unexpected gutter contents %v", got)
	}
	v.SetLineAnnotations([]LineAnnotation{{Line: 799, Text: "hidden"}, {Line: 801, Text: "action"}})
	canvas := new(gfx.Canvas)
	v.Paint(canvas, gfx.Rect{Width: 600, Height: 400}, Look{})
	for slot := range 2 {
		line, hit, _, ok := v.LineIconAt(v.iconX+float32(slot)*lineIconWidth+2, 2.5*v.lineH)
		if !ok || line != 801 || slot != hit {
			t.Fatalf("slot %d hit (%d,%d,%v)", slot, line, hit, ok)
		}
	}
	hasLabel := func(text string) bool {
		return slices.ContainsFunc(canvas.Texts(), func(label gfx.Text) bool { return label.Value == text })
	}
	if !hasLabel("action") || hasLabel("hidden") {
		t.Fatal("expected only the visible annotation")
	}
	spans := v.ViewportLineRanges([]LineSpan{{-1, -1}}, 5)
	if want := []LineSpan{{-1, -1}, {0, 1}, {801, 802}}; !slices.Equal(spans, want) {
		t.Fatalf("viewport = %v, want %v", spans, want)
	}
	if len(v.highlightRanges) < 2 || v.highlightRanges[0].Last != 1 || v.highlightRanges[1].First != 801 {
		t.Fatalf("highlight ranges %v", v.highlightRanges)
	}
	if _, _, rows := v.wraps.lineAt(v.rowCount()); rows != 0 {
		t.Fatalf("folded final line has %d rows", rows)
	}
	v.ToggleFold(1)
	canvas.Reset()
	v.Paint(canvas, gfx.Rect{Width: 600, Height: 400}, Look{})
	if line, _, _, ok := v.LineIconAt(v.iconX+2, 2.5*v.lineH); !ok || line != 2 {
		t.Fatalf("reopened line %d, hit %v", line, ok)
	}
}

func TestFoldBlocksAcrossWorkerResults(t *testing.T) {
	const size = wrapBlockSize
	v := newTestView(t, settleText(6*size-1))
	v.SetWrap(true)
	area := gfx.Rect{Width: 340, Height: 180}
	v.Paint(new(gfx.Canvas), area, Look{})
	v.SetFoldRanges([]FoldRange{{size - 1, 3*size - 1}, {4*size - 1, 6*size - 1}})
	v.ToggleFold(size - 1)
	x := &v.wraps
	if x.looked != 4*size || x.at(size+7).rows != 0 || x.rowsBefore(3*size) != x.rowsBefore(size) {
		t.Fatalf("hidden blocks retained rows, measured %d lines", x.looked)
	}
	// Count a width change, then switch folds before the result is applied.
	x.markStale()
	j := rowsJob{
		text: v.text, cols: v.wrapCols, hidden: v.fold.hidden,
		blocks: x.staleBlocks(nil), done: make(chan struct{}),
	}
	j.out = make([][]lineWrap, len(j.blocks))
	j.run()
	if j.out[1] != nil || j.out[2] != nil || len(j.out[4]) != size {
		t.Fatal("worker measured a hidden block or skipped a visible one")
	}
	v.ToggleFold(size - 1)
	v.ToggleFold(4*size - 1)
	x.markStale()
	for i, block := range j.blocks {
		x.adopt(block, j.out[i], &v.fold)
	}
	if x.pending() != 2 || x.at(4*size).rows != 0 || x.at(6*size-1).rows != 0 {
		t.Fatalf("missing %d blocks after switching folds, want 2", x.pending())
	}
	v.countSmall()
	checkSettled(t, v, "after adopting across folds")
	v.ToggleFold(4*size - 1)
	checkSettled(t, v, "reopened all lines")
}

func viewportView(b *testing.B, lines int) *View {
	b.Helper()
	text := strings.Repeat("value()\n", lines)
	v := New(Config{HitID: gfx.Item(1), Label: "test", Content: Prepare([]byte(text))})
	b.Cleanup(v.Close)
	return v
}

// Time a scroll across the same visible lines after the row counts settle.
// The folded region contains nested ranges, icons and secondary carets.
func BenchmarkFoldedViewport(b *testing.B) {
	for _, hidden := range []int{4096, 1000000} {
		b.Run(fmt.Sprintf("Hidden%d", hidden), func(b *testing.B) {
			v := viewportView(b, hidden+100)
			folds := []FoldRange{{8, 8 + hidden}}
			var icons []LineIcon
			var points []Breakpoint
			var notes []LineAnnotation
			for line := 10; line < hidden; line += 16 {
				folds = append(folds, FoldRange{line, line + 4})
				icons = append(icons, LineIcon{Line: line, Icon: testFoldExpandedIcon})
				points = append(points, Breakpoint{Line: line})
				notes = append(notes, LineAnnotation{Line: line, Text: "lens"})
				pos := v.text.LineStart(line)
				v.extra = append(v.extra, span{pos, pos})
			}
			v.SetFoldIcons(testFoldExpandedIcon, testFoldCollapsedIcon)
			v.SetFoldRanges(folds)
			v.SetLineIcons(icons)
			v.SetPresentation(Presentation{DisableCursorBlink: true})
			v.SetBreakpoints(points)
			v.SetLineAnnotations(notes)
			v.ToggleFold(8)
			v.ensureRows()
			for range v.wraps.pending() {
				block, first, ok := v.wraps.nextStale()
				if !ok {
					b.Fatal("stale block missing before layout settled")
				}
				v.countBlock(block, first)
			}
			canvas := new(gfx.Canvas)
			paint := func(row int) {
				canvas.Reset()
				canvas.SetInteraction(gfx.ID{}, gfx.ID{}, v.cfg.HitID, true)
				v.scroll = float32(row) * v.lineH
				v.Paint(canvas, gfx.Rect{Width: 900, Height: 600}, Look{})
			}
			paint(0)
			if len(v.numbers) < 10 || v.numbers[8].line != 8 || v.numbers[9].line != hidden+9 {
				b.Fatal("viewport must contain both sides of the fold")
			}
			paint(3)
			if len(v.numbers) < 7 || v.numbers[0].line != 3 || v.numbers[6].line != hidden+9 {
				b.Fatal("scroll must move the visible lines")
			}
			row := 0
			b.ReportAllocs()
			for b.Loop() {
				paint(row)
				row = 3 - row
			}
		})
	}
}

func BenchmarkGutterViewport(b *testing.B) {
	const lines = 100000
	v := viewportView(b, lines)
	icons := make([]LineIcon, lines)
	for line := range icons {
		icons[line] = LineIcon{Line: line, Icon: testFoldExpandedIcon}
	}
	v.SetLineIcons(icons)
	canvas := new(gfx.Canvas)
	paint := func() {
		canvas.Reset()
		v.Paint(canvas, gfx.Rect{Width: 900, Height: 600}, Look{})
	}
	paint()
	v.scroll = (lines - 40) * v.lineH
	paint()
	x, y := v.iconX+4, v.lineH/2
	if line, _, _, ok := v.LineIconAt(x, y); !ok || line != lines-40 {
		b.Fatalf("gutter hit line %d, ok %v", line, ok)
	}
	b.Run("Paint100000", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			paint()
		}
	})
	b.Run("Hit100000", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			v.LineIconAt(x, y)
		}
	})
	b.Run("Replace100000", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			v.SetLineIcons(icons)
		}
	})
}

func BenchmarkCollapseWithCarets512(b *testing.B) {
	const count = 512
	v := viewportView(b, count*4)
	folds := make([]FoldRange, count)
	for i := range folds {
		folds[i] = FoldRange{4 * i, 4*i + 2}
		pos := v.text.LineStart(4*i + 3)
		v.extra = append(v.extra, span{pos, pos})
	}
	v.SetFoldRanges(folds)
	if !v.CollapseFolds(folds) || len(v.fold.collapsed) != count {
		b.Fatal("all folds must close")
	}
	b.ReportAllocs()
	for b.Loop() {
		v.UnfoldAll()
		v.CollapseFolds(folds)
	}
}

// Reuse the prepared text, but give each view a fresh row index. Include
// opening the view, folding, its first frame, and closing the view.
func BenchmarkFirstFold1000000(b *testing.B) {
	const hidden = 1000000
	content := Prepare([]byte(strings.Repeat("value()\n", hidden+100)))
	canvas := new(gfx.Canvas)
	open := func() int {
		v := New(Config{HitID: gfx.Item(1), Label: "test", Content: content})
		v.SetFoldRanges([]FoldRange{{8, hidden + 8}})
		v.ToggleFold(8)
		canvas.Reset()
		v.Paint(canvas, gfx.Rect{Width: 900, Height: 600}, Look{})
		last := v.numbers[len(v.numbers)-1].line
		v.Close()
		return last
	}
	if last := open(); last <= hidden+8 {
		b.Fatalf("first frame stops at %d inside the fold", last)
	}
	b.ReportAllocs()
	for b.Loop() {
		open()
	}
}
