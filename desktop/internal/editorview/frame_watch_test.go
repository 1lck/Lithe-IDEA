package editorview

import (
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
)

// frameWatch times frames twice: by the clock, and by the processor time of the thread that
// paints them. A frame that took long by the clock and little of the processor did not compute
// for that long: its thread was waiting, for a processor the system gave to something else or
// for a lock, or stopped by the collector. "mutex-wait-ns" is how long goroutines of the program
// waited for locks while the watch ran, "gc-pause-max-ns" the collector's longest stop, and
// "sched-wait-over-1ms" and "sched-wait-over-5ms" how often a goroutine that could run waited
// that long for the Go scheduler to run it. A frame that took long of the processor too is the view's own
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
	collections     int64
	waits           []uint64
}

// schedulerWaits is how many times goroutines of the program have waited to run, by how long
// they waited: the counts of the runtime's histogram and the bounds of its buckets, in seconds.
func schedulerWaits() ([]uint64, []float64) {
	sample := []metrics.Sample{{Name: "/sched/latencies:seconds"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindFloat64Histogram {
		return nil, nil
	}
	histogram := sample[0].Value.Float64Histogram()
	return slices.Clone(histogram.Counts), histogram.Buckets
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

// interactiveThreadEnv, set to 1, has the frames painted on a thread of the scheduling class a
// window's main thread has (editorperf.InteractiveThread), which is how they are painted in the
// application. It is off by default: the numbers of a baseline are those of a plain thread.
const interactiveThreadEnv = "LITHE_EDITOR_PERF_INTERACTIVE_THREAD"

// watchFrames starts a watch for the frames the calling goroutine paints until the benchmark
// ends.
func watchFrames(b *testing.B) *frameWatch {
	runtime.LockOSThread()
	if os.Getenv(interactiveThreadEnv) == "1" {
		// The thread keeps the class, so it is not given back to the goroutines of the program.
		if !editorperf.InteractiveThread() {
			b.Skip("this system has no interactive class for a thread")
		}
	} else {
		b.Cleanup(runtime.UnlockOSThread)
	}
	_, measured := threadCPU()
	var collected debug.GCStats
	debug.ReadGCStats(&collected)
	waits, _ := schedulerWaits()
	return &frameWatch{measured: measured, locks: lockWait(), collections: collected.NumGC, waits: waits}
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
	// The collector stops every goroutine for a moment at the start and the end of a collection;
	// the longest such stop while the watch ran. The runtime keeps the last 256.
	var collected debug.GCStats
	debug.ReadGCStats(&collected)
	var pause time.Duration
	for _, p := range collected.Pause[:min(int(collected.NumGC-w.collections), len(collected.Pause))] {
		pause = max(pause, p)
	}
	b.ReportMetric(float64(pause), "gc-pause-max-ns")
	// A goroutine that can run and has no processor of the Go scheduler waits without being
	// blocked and without using its thread: how many such waits of any goroutine were longer
	// than a millisecond and than five while the watch ran.
	if waits, bounds := schedulerWaits(); len(waits) == len(w.waits) && len(bounds) == len(waits)+1 {
		over1, over5 := uint64(0), uint64(0)
		for i, count := range waits {
			// bounds[i] is the least wait counted in bucket i.
			if bounds[i] >= 1e-3 {
				over1 += count - w.waits[i]
			}
			if bounds[i] >= 5e-3 {
				over5 += count - w.waits[i]
			}
		}
		b.ReportMetric(float64(over1), "sched-wait-over-1ms")
		b.ReportMetric(float64(over5), "sched-wait-over-5ms")
	}
	if w.measured {
		b.ReportMetric(float64(w.worstCPU), "worst-cpu-ns")
		b.ReportMetric(float64(w.maxCPU), "max-cpu-ns")
	}
}
