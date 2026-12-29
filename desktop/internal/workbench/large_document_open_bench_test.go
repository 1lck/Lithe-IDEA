package workbench

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/1lck/Lithe-IDEA/desktop/internal/sysinfo"
)

// largeOpenPages is how many screens BenchmarkLargeDocumentOpen looks at, spread over the file: a
// few, so that what they keep does not grow with the size of the file.
const largeOpenPages = 20

// largeOpenResidentRead is whether this process has reported what it held in RAM.
var largeOpenResidentRead bool

// BenchmarkLargeDocumentOpen is a UTF-8 log opened as the user opens it, looked at in a few places
// and closed. ns/op is the time from the request to the headless frame that shows the file, which
// is also when it can be edited. The rest is memory, each against the state before the file was
// opened:
//
//   - "rss-peak-B" is the most the process held in RAM while the file opened, sampled every
//     2 ms, and "rss-open-B" what it held once it was open and the garbage was returned. A
//     system may count pages the process returned until it needs them (macOS does), which hides
//     what the next opening takes, so only the first one of a process reports the two.
//   - "heap-open-B", "heap-browse-B" and "heap-closed-B" are the live Go heap with the file open,
//     after the pages were shown, and after the file was closed.
//
// Each size, and each sample of the process's memory, is therefore a run of its own; the commands
// are in .agents/skills/develop-lithe/references/workbench-performance.md. It is not one of the
// workbench baseline's benchmarks, as it writes a file of the size.
func BenchmarkLargeDocumentOpen(b *testing.B) {
	size := editorperf.Large()
	path := filepath.Join(b.TempDir(), "server.log")
	bytes := writeLargeLog(b, path, size.Bytes)
	b.Run("log/"+size.Name, func(b *testing.B) {
		h := newHarness(b, &testKernel{Client: core.NewClient()})
		h.open(filepath.Dir(path))
		// Every size takes the way of a large document, also one the default budget would not.
		h.app.searchPreferences.MaxFileBytes = largeTestBudget
		p := h.app.project
		var rssPeak, rssOpen, heapOpen, heapBrowse, heapClosed int64
		b.SetBytes(int64(bytes))
		for b.Loop() {
			b.StopTimer()
			debug.FreeOSMemory()
			heap, rss := int64(editorperf.LiveHeap()), residentNow()
			peak := watchResident()
			b.StartTimer()

			h.app.openFile(p, path)
			h.awaitWithin(2*time.Minute, "the large document", func() bool { return p.docs.byPath(path) != nil })

			b.StopTimer()
			most := peak() - rss
			d := p.docs.byPath(path)
			if !d.large || d.view.TextSnapshot().Len() != bytes {
				b.Fatalf("large = %t, %d bytes of %d", d.large, d.view.TextSnapshot().Len(), bytes)
			}
			h.settle()
			debug.FreeOSMemory()
			heapOpen += int64(editorperf.LiveHeap()) - heap
			if !largeOpenResidentRead {
				largeOpenResidentRead = true
				rssPeak, rssOpen = most, residentNow()-rss
			}
			lines := d.view.TextSnapshot().LineCount()
			for page := range largeOpenPages {
				// Not in order, as a search or the scrollbar jumps.
				d.view.GoToLine(1 + (page*7%largeOpenPages)*(lines/largeOpenPages))
				perfPaint(b, h)
			}
			heapBrowse += int64(editorperf.LiveHeap()) - heap
			h.app.closeDocument(p, d.id)
			d = nil
			h.await("the large document to close", func() bool { return p.docs.byPath(path) == nil })
			h.settle()
			perfPaint(b, h)
			heapClosed += int64(editorperf.LiveHeap()) - heap
			b.StartTimer()
		}
		b.StopTimer()
		runtime.KeepAlive(h)
		n := float64(b.N)
		if rssPeak != 0 {
			b.ReportMetric(float64(rssPeak), "rss-peak-B")
			b.ReportMetric(float64(rssOpen), "rss-open-B")
		}
		b.ReportMetric(float64(heapOpen)/n, "heap-open-B")
		b.ReportMetric(float64(heapBrowse)/n, "heap-browse-B")
		b.ReportMetric(float64(heapClosed)/n, "heap-closed-B")
	})
}

// writeLargeLog writes a log of at least size bytes to path and gives its length. It repeats one
// MiB of text, because a generated document stays in memory for the life of the process, and one
// of the file's size would be in every number of the benchmark.
func writeLargeLog(b *testing.B, path string, size int) int {
	b.Helper()
	block := editorperf.Text(editorperf.Log, min(size, 1<<20))
	file, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	defer file.Close()
	out, written := bufio.NewWriterSize(file, 1<<20), 0
	for written < size {
		n, err := out.Write(block)
		if err != nil {
			b.Fatal(err)
		}
		written += n
	}
	if err := out.Flush(); err != nil {
		b.Fatal(err)
	}
	return written
}

func residentNow() int64 { return int64(sysinfo.Current("").ResidentBytes) }

// watchResident samples what the process holds in RAM until the function it returns is called,
// which gives the most it saw.
func watchResident() func() int64 {
	stop := make(chan struct{})
	most := residentNow()
	var done sync.WaitGroup
	done.Go(func() {
		tick := time.NewTicker(2 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				most = max(most, residentNow())
			}
		}
	})
	return func() int64 {
		close(stop)
		done.Wait()
		return max(most, residentNow())
	}
}
