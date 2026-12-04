package editorview

import (
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/vivaui/viva/gfx"
)

// BenchmarkEditorViewWrapSettle opens a wrapped document and paints frame after frame until the
// rows of every line are counted, which is when the scrollbar stops changing its length. ns/op
// is how long that takes with frames painted back to back, "frames" how many there were and
// "worst-ns" the slowest of them. A document of many lines is counted on workers (rowsJob), so
// the time is that of the workers and the frames between are those that wait for them.
func BenchmarkEditorViewWrapSettle(b *testing.B) {
	area := gfx.Rect{Width: 1200, Height: 800}
	for _, size := range editorperf.Sizes() {
		b.Run(size.Name, func(b *testing.B) {
			cfg := benchConfig(b, editorperf.Markdown, editorperf.Text(editorperf.Markdown, size.Bytes), true)
			canvas := new(gfx.Canvas)
			var worst time.Duration
			frames := 0
			text := cfg.Content.Snapshot()
			for b.Loop() {
				// Every view opens a content prepared for it, as a document does in the window:
				// the content comes with the index of its rows (rowsSeed).
				b.StopTimer()
				cfg.Content = PrepareText(text)
				b.StartTimer()
				v := New(cfg)
				v.SetWrap(true)
				for first := true; first || v.wraps.pending() > 0; first = false {
					start := time.Now()
					canvas.Reset()
					v.reveal = false
					v.Paint(canvas, area, benchLook)
					worst = max(worst, time.Since(start))
					frames++
				}
				b.StopTimer()
				v.Close()
				b.StartTimer()
			}
			b.ReportMetric(float64(worst), "worst-ns")
			b.ReportMetric(float64(frames)/float64(b.N), "frames")
		})
	}
}

// BenchmarkEditorViewWorstFrame times single frames, not their average: a view that paints in
// forty microseconds on average and takes a quarter of a second once, when the window's edge is
// dragged, stutters, and ns/op does not show it. Each case is something the user does that once
// cost work in proportion to the document, with the frame that shows it. The frames are timed
// one by one and reported as "worst-ns", the slowest of them, and "p99-ns".
//
// A frame of a 120 Hz display is 8.3 ms, of which the editor is one part. The view's live
// highlighter is left running, as it is in the window, so a frame also pays for asking it for
// the lines it shows; the colors themselves arrive from its worker and are not waited for.
func BenchmarkEditorViewWorstFrame(b *testing.B) {
	wide, narrow := gfx.Rect{Width: 1200, Height: 800}, gfx.Rect{Width: 900, Height: 800}
	paint := func(v *View, canvas *gfx.Canvas, area gfx.Rect) {
		canvas.Reset()
		v.reveal = false
		v.Paint(canvas, area, benchLook)
	}
	// place is somewhere else in the document with each step, spread over all of it.
	place := func(v *View, i int) {
		v.scroll = float32(uint32(i)*2654435761%1000) / 1000 * float32(v.rowCount()) * v.lineH
	}
	cases := []struct {
		name string
		kind editorperf.Kind
		wrap bool
		// fresh says every step is the first frame of a view that was just opened.
		fresh bool
		step  func(v *View, canvas *gfx.Canvas, i int)
	}{
		// The first frame of a wrapped document: nothing is known about any line's rows.
		{name: "open-wrap", kind: editorperf.Markdown, wrap: true, fresh: true, step: func(v *View, canvas *gfx.Canvas, i int) {
			paint(v, canvas, wide)
		}},
		// A drag of the window's edge: the columns change with every frame.
		{name: "resize-wrap", kind: editorperf.Markdown, wrap: true, step: func(v *View, canvas *gfx.Canvas, i int) {
			area := wide
			if i%2 != 0 {
				area = narrow
			}
			paint(v, canvas, area)
		}},
		// A drag of the scrollbar's thumb, or a jump to a line: a place far from the last.
		{name: "jump-wrap", kind: editorperf.Markdown, wrap: true, step: func(v *View, canvas *gfx.Canvas, i int) {
			place(v, i)
			paint(v, canvas, wide)
		}},
		{name: "jump", kind: editorperf.Go, step: func(v *View, canvas *gfx.Canvas, i int) {
			place(v, i)
			paint(v, canvas, wide)
		}},
		// A fold of a thousand lines closed and opened.
		{name: "fold", kind: editorperf.Go, step: func(v *View, canvas *gfx.Canvas, i int) {
			v.scroll = 0
			v.ToggleFold(8)
			paint(v, canvas, wide)
		}},
	}
	for _, c := range cases {
		for _, size := range editorperf.Sizes() {
			b.Run(c.name+"/"+size.Name, func(b *testing.B) {
				cfg := benchConfig(b, c.kind, editorperf.Text(c.kind, size.Bytes), true)
				canvas := new(gfx.Canvas)
				text := cfg.Content.Snapshot()
				open := func() *View {
					// A content prepared for this view, as a document's is in the window.
					cfg.Content = PrepareText(text)
					v := New(cfg)
					if c.wrap {
						v.SetWrap(true)
					}
					return v
				}
				var v *View
				if !c.fresh {
					v = open()
					b.Cleanup(v.Close)
					paint(v, canvas, wide)
					v.SetFoldRanges([]FoldRange{{8, min(1032, v.text.LineCount()-2)}})
				}
				frames := make([]time.Duration, 0, 1<<16)
				for i := 0; b.Loop(); i++ {
					if c.fresh {
						v = open()
					}
					start := time.Now()
					c.step(v, canvas, i)
					frames = append(frames, time.Since(start))
					if c.fresh {
						v.Close()
					}
				}
				slices.Sort(frames)
				b.ReportMetric(float64(frames[len(frames)-1]), "worst-ns")
				b.ReportMetric(float64(frames[len(frames)*99/100]), "p99-ns")
			})
		}
	}
}
