package editorview

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/vivaui/viva/gfx"
)

// steadyFrames is how many frames a steady state is watched for. testing.AllocsPerRun and the
// allocs/op of a benchmark round down, so an allocation every few frames reads as none in both.
const steadyFrames = 1024

// steadyAllocs is how many allocations steadyFrames calls of step make in all, after as many that
// warm it up. A goroutine of the runtime may allocate meanwhile, so the least of three counts is
// the one of step.
func steadyAllocs(step func(i int)) float64 {
	least := -1.0
	for range 3 {
		n := testing.AllocsPerRun(1, func() {
			for i := range steadyFrames {
				step(i)
			}
		})
		if least < 0 || n < least {
			least = n
		}
	}
	return least
}

// A fold of a thousand lines in view costs nothing on the frames after the one that closed it,
// whether they repaint the same rows or scroll over the fold (BenchmarkEditorViewPaint and
// BenchmarkEditorViewScroll, large-fold).
func TestLargeFoldFramesDoNotAllocate(t *testing.T) {
	open := func(t *testing.T, arrange func(v *View)) (*View, *gfx.Canvas) {
		canvas := new(gfx.Canvas)
		v := benchView(t, canvas, editorperf.Go, editorperf.Small(), true)
		arrange(v)
		frame(v, canvas)
		settleFrames(v, canvas)
		requireFoldInView(t, v)
		return v, canvas
	}
	t.Run("paint", func(t *testing.T) {
		v, canvas := open(t, arrangePaintFold)
		if n := steadyAllocs(func(int) { frame(v, canvas) }); n != 0 {
			t.Fatalf("%d repaints made %v allocations, want none", steadyFrames, n)
		}
	})
	t.Run("scroll", func(t *testing.T) {
		v, canvas := open(t, arrangeScrollFold)
		if n := steadyAllocs(func(i int) { scrollStep(t, v, canvas, i) }); n != 0 {
			t.Fatalf("%d scroll steps made %v allocations, want none", steadyFrames, n)
		}
		requireFoldInView(t, v)
	})
	t.Run("one allocation in 256 frames is seen", func(t *testing.T) {
		v, canvas := open(t, arrangePaintFold)
		var sink []byte
		n := steadyAllocs(func(i int) {
			if i%256 == 0 {
				sink = make([]byte, 64)
			}
			frame(v, canvas)
		})
		if want := float64(steadyFrames / 256); n < want || len(sink) == 0 {
			t.Fatalf("counted %v allocations, want at least %v", n, want)
		}
	})
}

// requireFoldInView stops the test unless the rows in view have lines on both sides of a closed
// fold, so the frame lays the fold out.
func requireFoldInView(t testing.TB, v *View) {
	t.Helper()
	first, _ := v.rowLine(int(v.scroll / v.lineH))
	rows := int(benchArea.Height / v.lineH)
	last, _ := v.rowLine(int(v.scroll/v.lineH) + rows - 1)
	if last-first < 1000 {
		t.Fatalf("the viewport shows lines %d to %d in %d rows: the closed fold is not in it", first, last, rows)
	}
}
