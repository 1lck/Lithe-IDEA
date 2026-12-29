package editorview

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/vivaui/viva/gfx"
)

// pacedPeriod is a frame of a 120 Hz display.
const pacedPeriod = time.Second / 120

// BenchmarkEditorViewPacedFrames paints frames as a window does: one each period of the display,
// with the goroutine asleep between them. The other benchmarks paint frames back to back, which
// no window does, and a goroutine that runs without a pause is interrupted by the Go runtime
// every ten milliseconds (its time slice), so their slowest frames are in part the benchmark's
// own.
//
// A frame is due at a tick of the display. It is "dropped" when it is not painted by the next
// tick: the goroutine woke late, or painted long, or both. "late-max-ns" is the longest a frame
// took from its tick to being painted, "wake-max-ns" the latest the goroutine woke after a tick
// and "paint-max-ns" the longest paint. The frames of the small document say what waking from
// sleep costs on the machine by itself.
//
// "open-wrap" opens a wrapped document and scrolls it for as long as its rows are counted on
// workers (rowsJob), and no less than a quarter of a second; "scroll" scrolls a document that is
// open for a second, a page and more a frame.
func BenchmarkEditorViewPacedFrames(b *testing.B) {
	area := gfx.Rect{Width: 1200, Height: 800}
	for _, c := range []struct {
		name string
		kind editorperf.Kind
		wrap bool
	}{
		{name: "open-wrap", kind: editorperf.Markdown, wrap: true},
		{name: "scroll", kind: editorperf.Go},
	} {
		for _, size := range editorperf.Sizes() {
			b.Run(c.name+"/"+size.Name, func(b *testing.B) {
				cfg := benchConfig(b, c.kind, editorperf.Text(c.kind, size.Bytes), true)
				text := cfg.Content.Snapshot()
				canvas := new(gfx.Canvas)
				open := func() *View {
					cfg.Content = PrepareText(text)
					v := New(cfg)
					v.SetWrap(c.wrap)
					return v
				}
				var v *View
				if !c.wrap {
					v = open()
					b.Cleanup(v.Close)
					canvas.Reset()
					v.Paint(canvas, area, benchLook)
				}
				var lateMax, wakeMax, paintMax time.Duration
				frames, dropped := 0, 0
				for b.Loop() {
					if c.wrap {
						b.StopTimer()
						v = open()
						b.StartTimer()
					}
					least := int(time.Second / pacedPeriod)
					if c.wrap {
						least /= 4
					}
					start := time.Now()
					for k := 0; k < least || (c.wrap && v.wraps.pending() > 0); k++ {
						due := start.Add(time.Duration(k) * pacedPeriod)
						time.Sleep(time.Until(due))
						woke := time.Now()
						v.scroll += 1.3 * area.Height
						if v.scroll > float32(v.rowCount())*v.lineH {
							v.scroll = 0
						}
						canvas.Reset()
						v.reveal = false
						v.Paint(canvas, area, benchLook)
						painted := time.Now()
						wakeMax = max(wakeMax, woke.Sub(due))
						paintMax = max(paintMax, painted.Sub(woke))
						lateMax = max(lateMax, painted.Sub(due))
						frames++
						if painted.Sub(due) > pacedPeriod {
							dropped++
							// The frames it ran over are not painted twice.
							k = int(painted.Sub(start) / pacedPeriod)
						}
					}
					if c.wrap {
						b.StopTimer()
						v.Close()
						b.StartTimer()
					}
				}
				b.ReportMetric(float64(frames), "frames")
				b.ReportMetric(float64(dropped), "dropped")
				b.ReportMetric(float64(lateMax), "late-max-ns")
				b.ReportMetric(float64(wakeMax), "wake-max-ns")
				b.ReportMetric(float64(paintMax), "paint-max-ns")
			})
		}
	}
}
