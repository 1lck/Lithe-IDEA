package editorview

import (
	"math"
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

const flowText = "alpha\n\nbeta gamma\n\n\ndelta\n"

// plainProjection shows its source as it is.
type plainProjection struct{ size int }

func (p *plainProjection) SetCaret(*markdown.Document, int) bool { return false }
func (p *plainProjection) VisibleOffset(source int) int          { return min(max(source, 0), p.size) }
func (p *plainProjection) SourceOffset(visible int, _ bool) int  { return min(max(visible, 0), p.size) }

// flowView lays flowText out as three blocks with 12 points between the first
// two and 20 between the others. beta is indented by 30.
func flowView(t *testing.T, gap float32, layout func(DocBlockLayout)) (*View, func()) {
	t.Helper()
	v := newTestView(t, flowText)
	v.SetDocRenderDefault(true)
	v.SetPresentation(Presentation{ContentPadTop: 30, ContentPadBottom: 300})
	v.SetDocBlockCallbacks(DocBlockCallbacks{
		Flow:         true,
		Inline:       true,
		SourceOffset: func(_ *markdown.Document, visible int, _ bool) int { return visible },
		LayoutBlock: func(_ *gfx.Canvas, l DocBlockLayout) {
			if layout != nil {
				layout(l)
			}
		},
		RequestParse: func(docGen uint64, revision int, blockID uint64, startLine, endLine int, hash uint64, _, _ string) {
			src := v.text.Line(startLine)
			v.InstallPreparedDocBlock(PreparedDocBlock{
				DocGeneration: docGen, Revision: revision, BlockID: blockID, ContentHash: hash,
				Doc: makeTestMarkdownDoc(src), Projection: &plainProjection{size: len(src)},
			})
		},
	})
	setFlowGap(v, gap)
	canvas := new(gfx.Canvas)
	paint := func() {
		t.Helper()
		for range 2 {
			canvas.Reset()
			v.Paint(canvas, gfx.Rect{Width: 640, Height: 200}, Look{})
		}
	}
	paint()
	if n := v.ActiveDocBlockCount(); n != 6 {
		t.Fatalf("%d blocks are shown, want 6", n)
	}
	return v, paint
}

func setFlowGap(v *View, gap float32) {
	v.SetDocBlockCandidates(1, v.Revision(), []DocBlockCandidate{
		{StartLine: 0, EndLine: 0, ContentHash: 1},
		{StartLine: 1, EndLine: 1, ContentHash: 9, Flow: DocBlockFlow{Spacer: true, Height: gap}},
		{StartLine: 2, EndLine: 2, ContentHash: 2, Flow: DocBlockFlow{InsetLeft: 30}},
		{StartLine: 3, EndLine: 3, ContentHash: 9, Flow: DocBlockFlow{Spacer: true, Height: 20}},
		{StartLine: 4, EndLine: 4, ContentHash: 9, Flow: DocBlockFlow{Spacer: true}},
		{StartLine: 5, EndLine: 5, ContentHash: 3, Flow: DocBlockFlow{Before: 5}},
	})
}

func TestDocFlowRowsTakeTheirOwnHeight(t *testing.T) {
	v, _ := flowView(t, 12, nil)
	if got := v.rowTop(0); got != 30 {
		t.Fatalf("the first row is at %v, want the top padding", got)
	}
	total := float32(0)
	for row := range v.rowCount() {
		top, height := v.rowTop(row), v.rowTop(row+1)-v.rowTop(row)
		total += height
		if height > 0 {
			for _, y := range []float32{top, top + height/2, top + height - 0.01} {
				if got := v.contentRowAt(y); got != row {
					t.Errorf("y %v is in row %d, want %d", y, got, row)
				}
			}
		}
	}
	for row, want := range map[int]float32{1: 12, 3: 20, 4: 0} {
		if got := v.rowTop(row+1) - v.rowTop(row); math.Abs(float64(got-want)) > 0.001 {
			t.Errorf("spacer %d is %v high, want %v", row, got, want)
		}
	}
	if got := v.contentHeight(); math.Abs(float64(got-total-330)) > 0.01 {
		t.Errorf("content is %v high, want %v", got, total+330)
	}
}

func TestDocFlowCaretStepsOverSpacers(t *testing.T) {
	v, paint := flowView(t, 12, nil)
	const alphaEnd, beta, gammaEnd, delta = 5, 7, 17, 20
	for _, tc := range []struct {
		name     string
		from, to int
		key      gfx.Key
	}{
		{"right", alphaEnd, beta, gfx.KeyRight},
		{"left", beta, alphaEnd, gfx.KeyLeft},
		{"right over two", gammaEnd, delta, gfx.KeyRight},
		{"left over two", delta, gammaEnd, gfx.KeyLeft},
		{"up", delta, beta, gfx.KeyUp},
	} {
		v.SetSelection(tc.from, tc.from)
		paint()
		v.press(tc.key, 0)
		if _, caret := v.SelectionOffsets(); caret != tc.to {
			t.Errorf("%s from %d went to %d, want %d", tc.name, tc.from, caret, tc.to)
		}
	}
	if got := v.TextOffsetNear(alphaEnd, alphaEnd+1); got != beta {
		t.Errorf("the blank line resolves to %d, want %d", got, beta)
	}
}

func TestDocFlowPressBetweenBlocksPicksTheNearer(t *testing.T) {
	v, _ := flowView(t, 12, nil)
	top := v.area.Y - v.scroll + v.rowTop(1)
	for _, tc := range []struct {
		y    float32
		line int
	}{{top + 2, 0}, {top + 10, 2}} {
		if got := v.text.LineOf(v.offsetAt(v.textLeft+1, tc.y)); got != tc.line {
			t.Errorf("a press at %v landed on line %d, want %d", tc.y-top, got, tc.line)
		}
	}
}

func TestDocFlowInsetMovesTheText(t *testing.T) {
	v, paint := flowView(t, 12, nil)
	at := func(offset int) gfx.Rect {
		v.SetSelection(offset, offset)
		paint()
		r, ok := v.CaretRect()
		if !ok {
			t.Fatalf("no caret at %d", offset)
		}
		return r
	}
	plain, inset := at(0), at(7)
	if got := inset.X - plain.X; math.Abs(float64(got-30)) > 0.01 {
		t.Errorf("the block is indented by %v, want 30", got)
	}
	// A press at the caret finds the same place again.
	if got := v.offsetAt(inset.X+0.5, inset.Y+inset.Height/2); got != 7 {
		t.Errorf("a press on the caret landed at %d, want 7", got)
	}
}

func TestDocFlowKeepsThePageStillWhenRoomAboveChanges(t *testing.T) {
	v, paint := flowView(t, 12, nil)
	v.SetScrollOffset(0, v.rowTop(2)+3)
	paint()
	before := v.LineTop(2)
	setFlowGap(v, 80)
	paint()
	if got := v.rowTop(2) - v.rowTop(1); got != 80 {
		t.Fatalf("the room did not grow: %v", got)
	}
	if got := v.LineTop(2); math.Abs(float64(got-before)) > 0.05 {
		t.Errorf("the top block moved from %v to %v", before, got)
	}
}

func TestDocFlowLayoutOnlyBorrowsTheDocument(t *testing.T) {
	calls := 0
	v, _ := flowView(t, 12, func(l DocBlockLayout) {
		calls++
		l.Doc.Blocks[0].Kind = markdown.Heading
		l.Doc.Blocks[0].Level = 1
		l.Style.Size *= 2
	})
	if calls == 0 {
		t.Fatal("LayoutBlock was not called")
	}
	for _, e := range v.docs.blocks {
		if e.flow.Spacer {
			continue
		}
		if !slices.ContainsFunc(e.doc.Blocks, func(b markdown.Block) bool { return b.Kind == markdown.Paragraph }) {
			t.Errorf("line %d kept the layout's block kind: %+v", e.startLine, e.doc.Blocks)
		}
	}
	plain, _ := flowView(t, 12, nil)
	if big, small := v.rowTop(1)-v.rowTop(0), plain.rowTop(1)-plain.rowTop(0); big <= small {
		t.Errorf("the host's style was not used: %v, plain %v", big, small)
	}
}

func TestDocFlowEditOnSpacerShowsTheLine(t *testing.T) {
	v, paint := flowView(t, 12, nil)
	v.SetSelection(6, 6)
	paint()
	v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "x"})
	if got := v.contents(); got != "alpha\nx\nbeta gamma\n\n\ndelta\n" {
		t.Fatalf("typed on the blank line: %q", got)
	}
}
