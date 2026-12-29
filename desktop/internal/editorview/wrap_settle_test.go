package editorview

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

// settleText is a text of more lines than a paint counts the rows of, every seventh of them
// wider than the view and one in fifty with tabs and wide characters.
func settleText(lines int) string {
	var b strings.Builder
	for i := range lines {
		b.WriteString(strconv.Itoa(i))
		switch {
		case i%50 == 3:
			b.WriteString("\t中文\t" + strings.Repeat("宽字 ", 30))
		case i%7 == 0:
			b.WriteString(" " + strings.Repeat("abc ", 60))
		default:
			b.WriteString(" short")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// wantRows is the first row of every line of v's text at the view's columns, and after the last
// the rows of them all, each line broken on its own.
func wantRows(v *View) []int {
	starts := make([]int, 0, v.text.LineCount()+1)
	row := 0
	for line := range v.text.LineCount() {
		starts = append(starts, row)
		if !v.fold.hides(line) {
			row += len(wrapLine(nil, v.text.Line(line), v.wrapCols))
		}
	}
	return append(starts, row)
}

// checkSettled fails unless v's rows are those of every line broken on its own.
func checkSettled(t *testing.T, v *View, what string) {
	t.Helper()
	if v.wraps.pending() != 0 {
		t.Fatalf("%s: %d blocks are not counted", what, v.wraps.pending())
	}
	want := wantRows(v)
	if got := v.rowCount(); got != want[len(want)-1] {
		t.Fatalf("%s: the text takes %d rows, want %d", what, got, want[len(want)-1])
	}
	for line := 0; line < v.text.LineCount(); line += 37 {
		if got := v.lineRow(line); got != want[line] {
			t.Fatalf("%s: line %d starts on row %d, want %d", what, line, got, want[line])
		}
		if want[line+1] > want[line] {
			if got, _ := v.rowLine(want[line]); got != line {
				t.Fatalf("%s: row %d is on line %d, want %d", what, want[line], got, line)
			}
		}
	}
}

// settle paints v until every line's rows are counted, checking with each frame that line top
// stays at the top, part of a row out of the view. It returns how many frames that took.
func settle(t *testing.T, v *View, canvas *gfx.Canvas, area gfx.Rect, top int, part float32) int {
	t.Helper()
	for frames := 1; ; frames++ {
		canvas.Reset()
		v.Paint(canvas, area, Look{})
		if line, sub := v.rowLine(int(v.scroll / v.lineH)); line != top || sub != 0 {
			t.Fatalf("frame %d: the top is line %d row %d, want line %d", frames, line, sub, top)
		}
		if got := v.scroll - float32(v.lineRow(top))*v.lineH; math.Abs(float64(got-part)) > 0.01 {
			t.Fatalf("frame %d: line %d is %v out of the view, want %v", frames, top, got, part)
		}
		if v.wraps.pending() == 0 {
			return frames
		}
		if frames > 200 {
			t.Fatalf("%d blocks are not counted after %d frames", v.wraps.pending(), frames)
		}
	}
}

// A wrapped document of more lines than a frame counts is counted over several frames. The
// lines in view are right from the first, the line at the top stays there while the lines above
// it are counted, and in the end every line has the rows it breaks into.
func TestWrappedLargeDocumentSettlesRowsOverFrames(t *testing.T) {
	const lines = 5 * wrapSettleLines
	v := newTestView(t, settleText(lines))
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 300, Height: 400}
	paintWrapped(t, v, area)
	if v.wraps.pending() == 0 || v.wraps.len() != v.text.LineCount() {
		t.Fatalf("the first paint counted every block of %d lines", v.wraps.len())
	}
	// Far down, where none of the lines above were counted yet.
	top := lines * 3 / 4
	part := v.lineH / 4
	v.scroll = float32(v.lineRow(top))*v.lineH + part
	v.reveal = false
	canvas.Reset()
	v.Paint(canvas, area, Look{})
	// What the frame shows is right before the rest is counted: the lines in view have their
	// rows, one number a line.
	want := wantRows(v)
	for i, number := range v.numbers {
		if number.line != top+i {
			t.Fatalf("the view shows line %d in place %d, want %d", number.line, i, top+i)
		}
		if i > 0 {
			rows := want[number.line] - want[number.line-1]
			if got := (number.y - v.numbers[i-1].y) / v.lineH; math.Abs(float64(got)-float64(rows)) > 0.01 {
				t.Fatalf("line %d is %v rows under the line before it, want %d", number.line, got, rows)
			}
		}
	}
	if len(v.numbers) < 3 {
		t.Fatalf("the view shows %d lines", len(v.numbers))
	}
	frames := settle(t, v, canvas, area, top, part)
	if frames < 3 || frames > 2*lines/wrapSettleLines+2 {
		t.Fatalf("the rows were counted in %d frames", frames)
	}
	checkSettled(t, v, "after the first frames")

	// Another width: the rows are counted again over frames, around the same top line.
	narrow := gfx.Rect{Width: 220, Height: 400}
	cols := v.wrapCols
	if frames := settle(t, v, canvas, narrow, top, part); frames < 3 || v.wrapCols >= cols {
		t.Fatalf("at %d columns after %d the rows were counted in %d frames", v.wrapCols, cols, frames)
	}
	checkSettled(t, v, "after the width changed")

	// An edit while the rows are being counted is followed.
	settleOnce := func() {
		canvas.Reset()
		v.Paint(canvas, area, Look{})
	}
	settleOnce()
	if v.wraps.pending() == 0 {
		t.Fatal("a change of width was counted in one frame")
	}
	for _, line := range []int{top + 2, 5, lines - 3} {
		v.reveal = false
		placeCaret(v, v.text.LineStart(line))
		v.typeText("typed words that make the line wider than it was before \n\nnext ")
		v.reveal = false
	}
	v.press(gfx.KeyBackspace, 0)
	for frames := 0; v.wraps.pending() > 0; frames++ {
		if frames > 200 {
			t.Fatal("the rows are not counted after the edits")
		}
		v.reveal = false
		settleOnce()
	}
	checkSettled(t, v, "after edits while counting")

	// A fold takes its lines' rows away, here and in the blocks counted later.
	v.SetFoldRanges([]FoldRange{{10, 4000}, {lines / 2, lines/2 + 900}})
	if !v.ToggleFold(10) || !v.ToggleFold(lines/2) {
		t.Fatal("the folds did not close")
	}
	for frames := 0; ; frames++ {
		v.reveal = false
		settleOnce()
		if v.wraps.pending() == 0 {
			break
		}
		if frames > 200 {
			t.Fatal("the rows are not counted after the folds")
		}
	}
	checkSettled(t, v, "after folding")
	if got, want := v.lineRow(4001)-v.lineRow(10), len(wrapLine(nil, v.text.Line(10), v.wrapCols)); got != want {
		t.Fatalf("the folded lines take %d rows after their first line, want %d", got, want)
	}
}

// A document of at most wrapWholeLines lines has its rows at once, without a paint: what
// they are does not depend on how often it was painted.
func TestWrappedSmallDocumentCountsItsRowsAtOnce(t *testing.T) {
	v := newTestView(t, settleText(wrapWholeLines-1))
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 300, Height: 400}
	if v.text.LineCount() != wrapWholeLines {
		t.Fatalf("the text has %d lines", v.text.LineCount())
	}
	paintWrapped(t, v, area)
	checkSettled(t, v, "after one paint")
	v.Paint(canvas, gfx.Rect{Width: 220, Height: 400}, Look{})
	checkSettled(t, v, "after the width changed")
	v.SetFoldRanges([]FoldRange{{10, 1500}})
	if !v.ToggleFold(10) {
		t.Fatal("the fold did not close")
	}
	checkSettled(t, v, "after folding, before a paint")
}

// Without wrapping only the lines a fold hides take other than a row. Folds closed and opened
// one after another, with every fold open in between and edits before and after, leave each
// line with the rows it has: the lines of a fold that was opened count again.
func TestFoldsOfALargeUnwrappedDocumentKeepItsRows(t *testing.T) {
	const lines = 5 * wrapSettleLines
	v := newTestView(t, settleText(lines))
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 300, Height: 400}
	settled := func(what string, hidden int) {
		t.Helper()
		for frames := 0; ; frames++ {
			v.reveal = false
			canvas.Reset()
			v.Paint(canvas, area, Look{})
			if v.wraps.pending() == 0 || !v.mapped() {
				break
			}
			if frames > 200 {
				t.Fatalf("%s: the rows are not counted", what)
			}
		}
		if got, want := v.rowCount(), v.text.LineCount()-hidden; got != want {
			t.Fatalf("%s: the text takes %d rows, want %d", what, got, want)
		}
		if v.mapped() {
			checkSettled(t, v, what)
		}
	}
	settled("before a fold", 0)
	v.SetFoldRanges([]FoldRange{{10, 4000}, {20000, 30000}})
	if !v.ToggleFold(10) {
		t.Fatal("the fold did not close")
	}
	settled("one fold closed", 3990)
	if got := v.lineRow(4001) - v.lineRow(10); got != 1 {
		t.Fatalf("the line after the fold is %d rows under its first line", got)
	}
	v.ToggleFold(20000)
	settled("two folds closed", 3990+10000)
	v.ToggleFold(10)
	v.ToggleFold(20000)
	if v.mapped() {
		t.Fatal("a fold is still closed")
	}
	settled("the folds opened", 0)
	v.ToggleFold(20000)
	settled("one closed again", 10000)
	if got := v.lineRow(4001) - v.lineRow(10); got != 3991 {
		t.Fatalf("the lines of the opened fold take %d rows", got)
	}
	placeCaret(v, v.text.LineStart(5))
	v.typeText("typed\nwords\n")
	settled("after an edit above the fold", 10000)
	v.ToggleFold(20002)
	if v.mapped() {
		t.Fatal("the fold did not open after the edit")
	}
	placeCaret(v, v.text.LineStart(7))
	v.typeText("more\n")
	settled("after an edit with every fold open", 0)
	if !v.ToggleFold(13) {
		t.Fatal("the first fold did not close after the edits")
	}
	settled("closed after the edits", 3990)
}
