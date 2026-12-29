package editorview

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// minimapWork is what one frame did to the minimap.
type minimapWork struct {
	// rows is how many rows with bars had them made again.
	rows int
	// pixels is how many device pixels the frame drew and handed to the window: the whole picture
	// whenever it has a new version, which is how a window knows to take a bitmap again.
	pixels int
}

// minimapKeptAlpha marks a bar the frame before left. Bars are opaque, and the picture is drawn
// with the minimap's own alpha, so the mark changes no pixel.
const minimapKeptAlpha = 0.25

// measureMinimap runs step, which must paint one frame, and gives what it did to the minimap. It
// marks the bars first, so a bar without the mark was made by the frame: the count is of the work
// done, however the view decides what to keep.
func measureMinimap(v *View, step func()) minimapWork {
	for i := range v.mm.marks {
		v.mm.marks[i].color.Alpha = minimapKeptAlpha
	}
	version := v.mm.picture.version
	step()
	var work minimapWork
	remade := make(map[int32]bool)
	for _, m := range v.mm.marks {
		if m.color.Alpha != minimapKeptAlpha {
			remade[m.row] = true
		}
	}
	work.rows = len(remade)
	work.pixels = int(v.mm.picture.version-version) * v.mm.picture.bitmap.Width * v.mm.picture.bitmap.Height
	return work
}

// minimapEdits are the edits of BenchmarkEditorViewMinimapEdit: do changes the document and undo
// takes the change back.
var minimapEdits = []struct {
	name     string
	do, undo func(v *View)
}{
	// The line keeps its place and its row, so no other row's bars are different.
	{"type", func(v *View) { v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "x"}) }, func(v *View) { v.press(gfx.KeyBackspace, 0) }},
	// Every row below the caret moves by one.
	{"enter", func(v *View) { v.press(gfx.KeyEnter, 0) }, func(v *View) { v.press(gfx.KeyBackspace, 0) }},
	// Nothing in the text changes: the caret moves, which the minimap does not show.
	{"caret", func(v *View) { v.press(gfx.KeyLeft, 0) }, func(v *View) { v.press(gfx.KeyRight, 0) }},
}

// BenchmarkEditorViewMinimapEdit is an edit on an empty line with the minimap shown, and the frame that
// shows it. Besides the time it reports the work the edit gave the
// minimap: "minimap-rows/op", the rows whose bars were made again, and "minimap-px/op", the device
// pixels drawn and handed to the window. The two are counted in frames of their own, after the
// timed ones.
func BenchmarkEditorViewMinimapEdit(b *testing.B) {
	for _, edit := range minimapEdits {
		for _, size := range editorperf.Sizes() {
			b.Run(edit.name+"/"+size.Name, func(b *testing.B) {
				b.ReportAllocs()
				canvas := new(gfx.Canvas)
				v := benchView(b, canvas, editorperf.Go, size, true, func(v *View) { v.SetMinimap(true) })
				if v.mm.rect.Width <= 0 || v.mm.picture.bitmap.Width == 0 || len(v.mm.marks) == 0 {
					b.Fatal("the frame shows no minimap")
				}
				placeCaret(v, v.text.LineStart(benchEmptyLine(b, v)))
				frame(v, canvas)
				original := v.text.Len()
				step := func(i int) {
					if i%2 == 0 {
						edit.do(v)
					} else {
						edit.undo(v)
					}
					frame(v, canvas)
				}
				i := 0
				for ; b.Loop(); i++ {
					step(i)
				}
				if i%2 != 0 {
					step(i)
				}
				requireLength(b, v, original)
				const counted = 16
				var total minimapWork
				for i := range counted {
					work := measureMinimap(v, func() { step(i) })
					total.rows += work.rows
					total.pixels += work.pixels
				}
				requireLength(b, v, original)
				b.ReportMetric(float64(total.rows)/counted, "minimap-rows/op")
				b.ReportMetric(float64(total.pixels)/counted, "minimap-px/op")
			})
		}
	}
}

// The benchmark's counts are only worth recording if they tell a frame that kept the minimap from
// one that made it again.
func TestMeasureMinimapCountsTheWorkOfAFrame(t *testing.T) {
	canvas := new(gfx.Canvas)
	v := benchView(t, canvas, editorperf.Go, editorperf.Small(), true, func(v *View) { v.SetMinimap(true) })
	if work := measureMinimap(v, func() { frame(v, canvas) }); work != (minimapWork{}) {
		t.Fatalf("a frame that changed nothing did %+v", work)
	}
	bitmap := v.mm.picture.bitmap
	work := measureMinimap(v, func() {
		v.mm.key.valid, v.mm.picture.key.bars.valid = false, false
		frame(v, canvas)
	})
	rows := make(map[int32]bool)
	for _, m := range v.mm.marks {
		rows[m.row] = true
	}
	if want := (minimapWork{rows: len(rows), pixels: bitmap.Width * bitmap.Height}); work != want || want.rows == 0 {
		t.Fatalf("a frame that made the whole minimap again did %+v, want %+v", work, want)
	}
}
