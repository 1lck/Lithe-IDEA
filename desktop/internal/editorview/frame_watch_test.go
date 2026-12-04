package editorview

import (
	"runtime"
	"runtime/metrics"
	"testing"
	"time"
)

// frameWatch times frames twice: by the clock, and by the processor time of the thread that
// paints them. A frame that took long by the clock and little of the processor did not compute
// for that long: its thread was waiting, for a processor the system gave to something else or
// for a lock. Which of the two, "mutex-wait-ns" says: how long goroutines of the program waited
// for locks while the watch ran. A frame that took long of the processor too is the view's own
// work.
//
// The goroutine that paints is bound to its thread while the watch runs, so the thread's time
// is the frames'.
type frameWatch struct {
	measured        bool
	wall            time.Time
	cpu             time.Duration
	worst, worstCPU time.Duration
	maxCPU          time.Duration
	over5, over25   int
	locks           float64
}

// lockWait is how long goroutines have waited for locks since the program started, in seconds.
func lockWait() float64 {
	sample := []metrics.Sample{{Name: "/sync/mutex/wait/total:seconds"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindFloat64 {
		return 0
	}
	return sample[0].Value.Float64()
}

// watchFrames starts a watch for the frames the calling goroutine paints until the benchmark
// ends.
func watchFrames(b *testing.B) *frameWatch {
	runtime.LockOSThread()
	b.Cleanup(runtime.UnlockOSThread)
	_, measured := threadCPU()
	return &frameWatch{measured: measured, locks: lockWait()}
}

// begin is called before a frame is painted.
func (w *frameWatch) begin() {
	w.cpu, _ = threadCPU()
	w.wall = time.Now()
}

// end is called after the frame is painted, and gives how long it took by the clock.
func (w *frameWatch) end() time.Duration {
	took := time.Since(w.wall)
	now, _ := threadCPU()
	cpu := now - w.cpu
	w.maxCPU = max(w.maxCPU, cpu)
	if took > w.worst {
		w.worst, w.worstCPU = took, cpu
	}
	if took > 5*time.Millisecond {
		w.over5++
	}
	if took > 25*time.Millisecond {
		w.over25++
	}
	return took
}

// report gives the benchmark what the watch saw: "worst-ns" is the slowest frame by the clock
// and "worst-cpu-ns" the processor time of that frame; "max-cpu-ns" is the most processor time
// any frame took; "over-5ms" and "over-25ms" count frames by the clock.
func (w *frameWatch) report(b *testing.B) {
	b.ReportMetric(float64(w.worst), "worst-ns")
	b.ReportMetric(float64(w.over5), "over-5ms")
	b.ReportMetric(float64(w.over25), "over-25ms")
	b.ReportMetric((lockWait()-w.locks)*1e9, "mutex-wait-ns")
	if w.measured {
		b.ReportMetric(float64(w.worstCPU), "worst-cpu-ns")
		b.ReportMetric(float64(w.maxCPU), "max-cpu-ns")
	}
}
