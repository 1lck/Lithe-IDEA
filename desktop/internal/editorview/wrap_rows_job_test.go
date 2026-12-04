package editorview

import (
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

// settleWithWorkers paints v until every line's rows are counted, waiting for the job that
// counts them on workers whenever one is under way, and reports whether one was. The wait is
// bounded: a job that does not end fails the test.
func settleWithWorkers(t *testing.T, v *View, canvas *gfx.Canvas, area gfx.Rect) (jobs int) {
	t.Helper()
	var last *rowsJob
	for frames := 0; ; frames++ {
		v.reveal = false
		canvas.Reset()
		v.Paint(canvas, area, Look{})
		if v.wraps.pending() == 0 {
			return jobs
		}
		if j := v.rowsJob; j != nil {
			if j != last {
				jobs, last = jobs+1, j
			}
			// Its lists are made first, and the workers begin with the frame after that.
			step := j.done
			if !j.started {
				step = j.ready
			}
			select {
			case <-step:
			case <-time.After(30 * time.Second):
				t.Fatal("the job that counts the rows did not end")
			}
		}
		if frames > 2000 {
			t.Fatalf("%d blocks are not counted after %d frames", v.wraps.pending(), frames)
		}
	}
}

// A wrapped document of many more lines than the frames count in their share has its rows
// counted on workers. What they count is what every line breaks into; the line at the top stays
// there while the result is taken in; and a change of width, an edit or a fold while the
// workers count leaves no row of the text as it was.
func TestWrappedHugeDocumentCountsItsRowsOnWorkers(t *testing.T) {
	const lines = 3 * rowsJobBlocks * wrapBlockSize
	v := newTestView(t, settleText(lines))
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 300, Height: 400}
	paintWrapped(t, v, area)
	top := lines * 2 / 3
	part := v.lineH / 4
	v.scroll = float32(v.lineRow(top))*v.lineH + part
	atTop := func(what string) {
		t.Helper()
		if line, sub := v.rowLine(int(v.scroll / v.lineH)); line != top || sub != 0 {
			t.Fatalf("%s: the top is line %d row %d, want line %d", what, line, sub, top)
		}
	}
	if jobs := settleWithWorkers(t, v, canvas, area); jobs != 1 {
		t.Fatalf("the rows were counted by %d jobs, want 1", jobs)
	}
	if v.rowsJob != nil {
		t.Fatal("a job is kept after every block was counted")
	}
	atTop("after the workers counted")
	checkSettled(t, v, "after the workers counted")

	// Another width while the workers count: what they counted for the old one is not taken.
	narrow := gfx.Rect{Width: 220, Height: 400}
	cols := v.wrapCols
	for range rowsCalmFrames + 1 {
		v.reveal = false
		canvas.Reset()
		v.Paint(canvas, narrow, Look{})
	}
	stale := v.rowsJob
	if stale == nil || v.wrapCols >= cols {
		t.Fatalf("no job began at %d columns after %d", v.wrapCols, cols)
	}
	v.reveal = false
	canvas.Reset()
	v.Paint(canvas, area, Look{})
	if v.rowsJob == stale || !stale.cancel.Load() {
		t.Fatal("the job of another width was kept")
	}
	settleWithWorkers(t, v, canvas, area)
	atTop("after the width changed twice")
	checkSettled(t, v, "after the width changed twice")

	// An edit and a fold while the workers count.
	for range rowsCalmFrames + 1 {
		v.reveal = false
		canvas.Reset()
		v.Paint(canvas, narrow, Look{})
	}
	if v.rowsJob == nil {
		t.Fatal("no job began after the width changed")
	}
	v.SetFoldRanges([]FoldRange{{10, 4000}, {lines / 2, lines/2 + 900}})
	if !v.ToggleFold(lines / 2) {
		t.Fatal("the fold did not close")
	}
	settleWithWorkers(t, v, canvas, narrow)
	checkSettled(t, v, "after a fold while counting")
	for range rowsCalmFrames + 1 {
		v.reveal = false
		canvas.Reset()
		v.Paint(canvas, area, Look{})
	}
	edited := v.rowsJob
	placeCaret(v, v.text.LineStart(5))
	v.typeText("typed words that make the line wider than it was before \n\nnext ")
	if edited == nil || !edited.cancel.Load() || v.rowsJob != nil {
		t.Fatal("the job of the text before the edit was kept")
	}
	if !v.ToggleFold(12) {
		t.Fatal("the first fold did not close")
	}
	settleWithWorkers(t, v, canvas, area)
	checkSettled(t, v, "after an edit while counting")
}
