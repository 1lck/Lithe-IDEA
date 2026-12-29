package editorview

import (
	"strconv"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestBlameGutterPaintsOnlyVisibleBlocksWithoutAllocating(t *testing.T) {
	v := gutterView(t, 2000)
	blocks := make([]BlameBlock, 0, 500)
	for i := 0; i < 2000; i += 4 {
		blocks = append(blocks, BlameBlock{
			StartLine: i,
			EndLine:   i + 3,
			GroupKey:  "commit-" + strconv.Itoa(i%16),
			Date:      "2026/6/23",
			Author:    "Alice",
			AgeBucket: uint8((i / 4) % blameAgeBuckets),
		})
	}
	v.SetBlameGutter(blocks, true, "")
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 900, Height: 400}
	look := Look{
		Dark:       true,
		Background: gfx.RGB24(0x1E1F22),
		Foreground: gfx.RGB24(0xBCBEC4),
		Subtle:     gfx.RGB24(0x6F737A),
	}
	paint := func() { canvas.Reset(); v.Paint(canvas, area, look) }
	paint()
	visibleAuthors := 0
	for _, text := range canvas.Texts() {
		if text.Value == "Alice" {
			visibleAuthors++
		}
	}
	if visibleAuthors == 0 || visibleAuthors > 15 {
		t.Fatalf("painted %d visible blame block labels for 400pt viewport; want between 1 and 15", visibleAuthors)
	}
	if allocs := testing.AllocsPerRun(20, paint); allocs != 0 {
		t.Fatalf("Paint with active blame gutter allocated %v times, want 0", allocs)
	}
}

func TestBlameGutterClickAndHover(t *testing.T) {
	v := gutterView(t, 40)
	v.SetBlameGutter([]BlameBlock{
		{StartLine: 0, EndLine: 2, GroupKey: "aaa", Date: "2026/6/20", Author: "Alice", AgeBucket: 1},
		{StartLine: 3, EndLine: 5, GroupKey: "bbb", Date: "2026/6/23", Author: "Bob", AgeBucket: 0},
		{StartLine: 6, EndLine: 7, GroupKey: "uncommitted", Author: "Uncommitted changes", Uncommitted: true},
	}, true, "")
	var hovered []BlameGutterEvent
	var hoverInside []bool
	var clicked []BlameGutterEvent
	v.SetBlameGutterHandlers(
		func(ev BlameGutterEvent) { clicked = append(clicked, ev) },
		func(ev BlameGutterEvent, inside bool) {
			hovered = append(hovered, ev)
			hoverInside = append(hoverInside, inside)
		},
	)
	canvas := new(gfx.Canvas)
	v.Paint(canvas, gfx.Rect{Width: 900, Height: 400}, Look{})
	if v.blame.right <= v.blame.left {
		t.Fatalf("expected non-zero blame gutter column, got [%v, %v)", v.blame.left, v.blame.right)
	}
	midX := (v.blame.left + v.blame.right) / 2
	line4Y := v.area.Y + 4*v.lineH + v.lineH/2

	// Hover over line 4 (block 1: Bob).
	res, consumed := v.Pointer(gfx.PointerEvent{
		Kind: gfx.PointerMove, Target: v.cfg.HitID, X: midX, Y: line4Y,
	})
	if !consumed || !res.Repaint {
		t.Fatalf("hover move result = (%+v, %v), want repaint", res, consumed)
	}
	if len(hovered) != 1 || !hoverInside[0] || hovered[0].BlockIndex != 1 || hovered[0].Line != 4 {
		t.Fatalf("hover events = %+v inside=%v", hovered, hoverInside)
	}
	if v.blame.hoverGroup != "bbb" {
		t.Fatalf("hoverGroup = %q, want bbb", v.blame.hoverGroup)
	}

	// Primary click on line 4 fires onClick and consumes the press without moving caret.
	caretBefore := v.caret
	res, consumed = v.Pointer(gfx.PointerEvent{
		Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, Target: v.cfg.HitID, X: midX, Y: line4Y,
	})
	if !consumed || !res.Handled {
		t.Fatalf("click result = (%+v, %v), want handled", res, consumed)
	}
	if len(clicked) != 1 || clicked[0].BlockIndex != 1 || clicked[0].Line != 4 {
		t.Fatalf("click events = %+v", clicked)
	}
	if v.caret != caretBefore {
		t.Fatalf("caret moved from %d to %d on blame gutter click", caretBefore, v.caret)
	}

	// Moving pointer into text area clears hover.
	res, _ = v.Pointer(gfx.PointerEvent{
		Kind: gfx.PointerMove, Target: v.cfg.HitID, X: v.textLeft + 20, Y: line4Y,
	})
	if !res.Repaint || v.blame.hoverBlock != -1 || len(hovered) != 2 || hoverInside[1] {
		t.Fatalf("expected hover exit on move out: res=%+v hoverBlock=%d inside=%v", res, v.blame.hoverBlock, hoverInside)
	}

	// Turning blame gutter off collapses its width to zero.
	v.SetBlameGutter(nil, false, "")
	canvas.Reset()
	v.Paint(canvas, gfx.Rect{Width: 900, Height: 400}, Look{})
	if v.blame.right != v.blame.left {
		t.Fatalf("expected zero blame gutter width when off, got [%v, %v)", v.blame.left, v.blame.right)
	}
}

func TestBlameGutterStickyLabelWhenBlockStartsAboveViewport(t *testing.T) {
	v := gutterView(t, 100)
	v.SetBlameGutter([]BlameBlock{
		{StartLine: 0, EndLine: 59, GroupKey: "big", Date: "2026/5/12", Author: "LongBlockAuthor", AgeBucket: 2},
		{StartLine: 60, EndLine: 99, GroupKey: "tail", Date: "2026/6/1", Author: "TailAuthor", AgeBucket: 0},
	}, true, "")
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 900, Height: 300}
	v.Paint(canvas, area, Look{})
	// Scroll down into the middle of the first block (around line 20).
	v.Scroll(gfx.ScrollEvent{Target: v.cfg.HitID, DeltaY: 20 * v.lineH, Precise: true})
	canvas.Reset()
	v.Paint(canvas, area, Look{})
	found := false
	for _, text := range canvas.Texts() {
		if strings.Contains(text.Value, "LongBlockAuthor") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected sticky block label for multi-line block starting above viewport")
	}
}
