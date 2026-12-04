package editorview

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/vivaui/viva/gfx"
)

// BenchmarkEditorViewFrameJitter is the control for the slow frames the other benchmarks
// report: frames of a small document that does no work between them, painted back to back for
// as long as the benchmark runs. A frame of it takes microseconds, so one that takes
// milliseconds was held up by something outside the view: the scheduler of the system, another
// program, or the collector. "over-5ms" and "over-25ms" are how many such frames there were in
// "seconds" of painting; the rest is what a frameWatch reports.
//
// "idle" paints alone. "busy" paints while as many goroutines compute as count a large
// document's rows (rowsJobWorkers), which tells the scheduler of the system from that of Go.
func BenchmarkEditorViewFrameJitter(b *testing.B) {
	for _, busy := range []bool{false, true} {
		name := "idle"
		if busy {
			name = "busy"
		}
		b.Run(name, func(b *testing.B) {
			v := New(Config{HitID: gfx.Item(1), Label: "bench", Content: Prepare(editorperf.Text(editorperf.Go, 100<<10))})
			defer v.Close()
			area := gfx.Rect{Width: 1200, Height: 800}
			canvas := new(gfx.Canvas)
			v.Paint(canvas, area, Look{})
			var stop atomic.Bool
			var workers sync.WaitGroup
			if busy {
				for range max(runtime.GOMAXPROCS(0)/2-1, 1) {
					workers.Go(func() {
						buffer := make([]byte, 1<<16)
						for n := 0; !stop.Load(); n++ {
							for i := range buffer {
								buffer[i] += byte(n)
							}
						}
					})
				}
			}
			watch := watchFrames(b)
			var total time.Duration
			scroll := float32(0)
			for b.Loop() {
				scroll += 37
				if scroll > 20000 {
					scroll = 0
				}
				v.SetScrollOffset(0, scroll)
				canvas.Reset()
				watch.begin()
				v.Paint(canvas, area, Look{})
				total += watch.end()
			}
			stop.Store(true)
			workers.Wait()
			watch.report(b)
			b.ReportMetric(total.Seconds(), "seconds")
		})
	}
}
