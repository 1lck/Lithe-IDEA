package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/vivaui/viva/gfx"
)

// BenchmarkLargeDocumentWindow scrolls a document in the whole window: a file on disk opened the
// way the user opens it, and every frame the frame of the workbench, with its tabs, tree, tool
// windows and status bar, not of the editor view alone (BenchmarkEditorViewScroll measures
// that). Each step is one scroll event and the frame it leads to, timed on its own: ns/op is
// their average, "p99-ns" and "worst-ns" the slow ones, which are what a stutter is.
//
// The window is Viva's headless driver, so the frame is laid out and painted into the display
// list and not rasterized: the time is the application's share of a frame. The size is
// LITHE_EDITOR_PERF_LARGE_BYTES, up to a gigabyte, which opens as a large document.
func BenchmarkLargeDocumentWindow(b *testing.B) {
	size := editorperf.Large()
	root := b.TempDir()
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, editorperf.Text(editorperf.Go, size.Bytes), 0o600); err != nil {
		b.Fatal(err)
	}
	h := newHarness(b, &testKernel{Client: core.NewClient()})
	h.open(root)
	h.app.openFile(h.app.project, path)
	// Reading a gigabyte takes seconds; the wait is bounded all the same.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	h.settleWithin(ctx)
	d := h.app.project.docs.byPath(path)
	if d == nil {
		b.Fatalf("the file did not open: %q", h.app.notice)
	}
	if want := size.Bytes > int(h.app.searchPreferences.MaxFileBytes); d.large != want {
		b.Fatalf("a document of %d bytes opened large = %t", size.Bytes, d.large)
	}
	frame := h.driver.Frame()
	at := gfx.Point{X: frame.X + frame.Width*2/3, Y: frame.Y + frame.Height/2}
	lines := d.view.TextSnapshot().LineCount()
	cases := []struct {
		name string
		// delta is how far a step scrolls, in pixels; the direction turns at either end.
		delta float32
	}{
		// A wheel or a trackpad: a few lines a frame.
		{"wheel", 60},
		// A fling, or the scrollbar's thumb dragged: screens a frame, every frame lines that were
		// not shown before.
		{"fling", 40000},
	}
	for _, c := range cases {
		b.Run(c.name+"/"+size.Name, func(b *testing.B) {
			d.view.SetScrollOffset(0, 0)
			if err := h.driver.Pump(); err != nil {
				b.Fatal(err)
			}
			frames := make([]time.Duration, 0, 1<<16)
			delta, moved := c.delta, 0
			for b.Loop() {
				_, before := d.view.ScrollOffset()
				start := time.Now()
				// The driver paints the frame the event leads to before it returns.
				if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: delta, Precise: true}); err != nil {
					b.Fatal(err)
				}
				frames = append(frames, time.Since(start))
				if _, after := d.view.ScrollOffset(); after == before {
					// An end of the document: back the other way.
					delta = -delta
				} else {
					moved++
				}
			}
			b.StopTimer()
			if moved < len(frames)/2 {
				b.Fatalf("%d of %d steps scrolled the document of %d lines", moved, len(frames), lines)
			}
			slices.Sort(frames)
			b.ReportMetric(float64(frames[len(frames)-1]), "worst-ns")
			b.ReportMetric(float64(frames[len(frames)*99/100]), "p99-ns")
		})
	}
}
